#!/bin/sh
# Copies the diytaxreturn apps' Ring Promoter state from the old instance's
# database (ring-promoter.diytaxreturn.co.uk, namespace ring-system) into this
# instance's database (rp.workstation.co.uk, namespace workstation-ring-promoter).
#
# Runs inside the cluster as a Job started by
# .github/workflows/migrate-diytaxreturn-state.yml. Never run it by hand
# against a live old instance: the workflow scales that instance to 0 first so
# nothing changes under the copy.
#
# Env:
#   SRC_DSN, DST_DSN  postgres DSNs (URL form or key=value). Hosts without a
#                     dot are qualified with SRC_NS / DST_NS, because the Job
#                     runs in ring-system and a short name only resolves there.
#   APPS              space-separated apps whose full state is copied.
#   HISTORY_ONLY_APPS apps whose history and audit trail are copied but whose
#                     ring state etc. are not (wslproxy: the destination's own
#                     definition is the one kept).
#   DRY_RUN           "true" (default): do everything inside one transaction,
#                     print the counts, then ROLLBACK.
#
# Safe to re-run: keyed tables use ON CONFLICT, and history/audit rows are
# skipped when an identical row (same app, ring, action, timestamp) exists.
# ring_state never overwrites a row that already has a version.
set -eu

DRY_RUN="${DRY_RUN:-true}"
: "${SRC_DSN:?}" "${DST_DSN:?}" "${APPS:?}" "${SRC_NS:?}" "${DST_NS:?}"
HISTORY_ONLY_APPS="${HISTORY_ONLY_APPS:-}"

# Qualify a bare service host so it resolves from this Job's namespace.
qualify() { # $1 dsn, $2 namespace
  # URL with user info (host follows the last "@"), URL without, key=value.
  printf '%s' "$1" | sed -E \
    -e "/^postgres(ql)?:\/\/[^\/]*@/ s#^(postgres(ql)?://[^/]*@)([A-Za-z0-9-]+)([:/?]|\$)#\1\3.$2.svc.cluster.local\4#" \
    -e "/^postgres(ql)?:\/\/[^\/@]*([\/?]|\$)/ s#^(postgres(ql)?://)([A-Za-z0-9-]+)([:/?]|\$)#\1\3.$2.svc.cluster.local\4#" \
    -e "s#(^|[[:space:]])host=([A-Za-z0-9-]+)([[:space:]]|\$)#\1host=\2.$2.svc.cluster.local\3#"
}
SRC="$(qualify "$SRC_DSN" "$SRC_NS")"
DST="$(qualify "$DST_DSN" "$DST_NS")"
[ "$SRC" != "$DST" ] || { echo "::error::source and destination DSN are the same database"; exit 1; }

src() { psql "$SRC" -v ON_ERROR_STOP=1 -X -q -A -t "$@"; }
dst() { psql "$DST" -v ON_ERROR_STOP=1 -X -q -A -t "$@"; }

echo ">> source:      $(src -c "select current_database() || ' on ' || coalesce(inet_server_addr()::text,'local')")"
echo ">> destination: $(dst -c "select current_database() || ' on ' || coalesce(inet_server_addr()::text,'local')")"

# SQL array literal of app names, e.g. ARRAY['a','b'].
arr() { out=""; for a in $1; do out="$out${out:+,}'$a'"; done; printf "ARRAY[%s]::text[]" "${out:-NULL}"; }
FULL="$(arr "$APPS")"
ALL="$(arr "$APPS $HISTORY_ONLY_APPS")"

# Refuse to copy while the old instance has an operation in flight: its
# pending_op row would be lost, and the ring it was changing is mid-deploy.
inflight="$(src -c "select count(*) from pending_op where app = any($ALL)")"
if [ "$inflight" != "0" ]; then
  echo "::error::old instance has $inflight in-flight operation(s) for these apps:"
  src -c "select app, ring, action, version, started_at from pending_op where app = any($ALL)"
  exit 1
fi

# The destination schema must exist (the destination instance creates it at
# start-up), or the COPYs below have nowhere to go.
dst -c "select 1 from ring_state limit 0" >/dev/null

W=/tmp/rp-migrate; mkdir -p "$W"
# export <file> <columns> <from-where>
export_rows() {
  src -c "\\copy (select $2 from $3) to '$W/$1.csv' with (format csv)"
  printf '   %-22s %6s rows in source\n' "$1" "$(wc -l < "$W/$1.csv" | tr -d ' ')"
}
echo ">> exporting"
C_RING="app, ring, current_version, previous_version, healthy, auto_promote, updated_at"
C_HIST="app, ring, action, from_version, to_version, result, message, diagnosis, logs, correlation_id, created_at"
C_AUDIT="occurred_at, correlation_id, actor_type, actor, app, ring, category, action, version, detail"
C_MAINT="id, app, ring, starts_at, ends_at, reason, created_by, created_at"
C_SIGN="app, ring, version, decision, engineer, qa_status, note, updated_at"
C_QA="app, ring, workflow_verdict, env_healthy, summary, detail, source, checked_at, updated_at"
C_KIT="app, ring, version, links, log_excerpt, plan, created_at"
C_SCAN="id, app, version, kind, scanner, critical, high, medium, low, findings, summary, url, scanned_at, created_at"
C_WAIV="id, app, finding, ring, reason, created_by, created_at, expires_at"
C_MISS="app, id, spec, created_at"
C_GROUP="id, name, apps, updated_at"
C_EDGE="from_app, to_app"

export_rows ring_state           "$C_RING"  "ring_state where app = any($FULL)"
export_rows history              "$C_HIST"  "history where app = any($ALL)"
export_rows audit_event          "$C_AUDIT" "audit_event where app = any($ALL)"
export_rows maintenance_window   "$C_MAINT" "maintenance_window where app = any($FULL)"
export_rows signoff              "$C_SIGN"  "signoff where app = any($FULL)"
export_rows qa_report            "$C_QA"    "qa_report where app = any($FULL)"
export_rows test_kit             "$C_KIT"   "test_kit where app = any($FULL)"
export_rows security_scan        "$C_SCAN"  "security_scan where app = any($FULL)"
export_rows security_waiver      "$C_WAIV"  "security_waiver where app = any($FULL)"
export_rows mission              "$C_MISS"  "mission where app = any($FULL)"
export_rows topology_edge        "$C_EDGE"  "topology_edge where from_app = any($FULL) or to_app = any($FULL)"
export_rows topology_suppression "$C_EDGE"  "topology_suppression where from_app = any($FULL) or to_app = any($FULL)"
# Groups are not per-app; copy the old instance's groups that name one of the
# moved apps. An id already present in the destination is left alone.
export_rows app_group            "$C_GROUP" "app_group where exists (select 1 from unnest($FULL) a where app_group.apps like '%\"' || a || '\"%')"

# load <table> <columns> <insert-tail>: stage the CSV in a temp table shaped
# like the target, then insert from it.
load() {
  cat <<SQL
create temp table s_$1 (like $1 including defaults) on commit drop;
\\copy s_$1 ($2) from '$W/$1.csv' with (format csv)
with ins as (insert into $1 ($2) select $2 from s_$1 s $3 returning 1)
select '   $1' as tbl, count(*) as inserted from ins;
SQL
}

{
  echo "begin;"
  echo "\\pset tuples_only on"
  echo "\\pset format aligned"
  load ring_state           "$C_RING"  "on conflict (app, ring) do update set
      current_version = excluded.current_version, previous_version = excluded.previous_version,
      healthy = excluded.healthy, auto_promote = excluded.auto_promote, updated_at = excluded.updated_at
      where ring_state.current_version = ''"
  load history              "$C_HIST"  "where not exists (select 1 from history h where h.app = s.app and h.ring = s.ring
      and h.action = s.action and h.created_at = s.created_at) order by s.created_at"
  load audit_event          "$C_AUDIT" "where not exists (select 1 from audit_event e where e.app = s.app and e.ring = s.ring
      and e.category = s.category and e.action = s.action and e.occurred_at = s.occurred_at) order by s.occurred_at"
  load maintenance_window   "$C_MAINT" "on conflict (id) do nothing"
  load signoff              "$C_SIGN"  "on conflict (app, ring, version) do nothing"
  load qa_report            "$C_QA"    "on conflict (app, ring) do nothing"
  load test_kit             "$C_KIT"   "on conflict (app, ring, version) do nothing"
  load security_scan        "$C_SCAN"  "on conflict (app, version, kind, scanner) do nothing"
  load security_waiver      "$C_WAIV"  "on conflict (id) do nothing"
  load mission              "$C_MISS"  "on conflict (app, id) do nothing"
  load topology_edge        "$C_EDGE"  "on conflict (from_app, to_app) do nothing"
  load topology_suppression "$C_EDGE"  "on conflict (from_app, to_app) do nothing"
  load app_group            "$C_GROUP" "on conflict (id) do nothing"
  if [ "$DRY_RUN" = "false" ]; then echo "commit;"; else echo "rollback;"; fi
} > "$W/load.sql"

echo ">> loading into destination (dry_run=$DRY_RUN)"
psql "$DST" -v ON_ERROR_STOP=1 -X -q -f "$W/load.sql"

echo ">> destination ring state for the moved apps after this run:"
dst -F ' | ' -c "select app, ring, current_version, healthy from ring_state where app = any($FULL) order by app, ring"

if [ "$DRY_RUN" = "false" ]; then
  echo ">> committed"
else
  echo ">> DRY RUN: rolled back, nothing written (the table above is unchanged)"
fi
