// Plays the conveyor-belt scenarios on /technotes/conveyor-belts/. Without
// JavaScript each belt shows its first scenario's caption and resting state.
(() => {
  const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const C = { go: "var(--go)", nogo: "var(--nogo)", warn: "var(--warn)", off: "var(--off)" };
  const sleep = (ms) => new Promise((r) => setTimeout(r, reduce ? 0 : ms));

  const belts = {
    ring: {
      parcel: "ring-parcel", gates: ["g1", "g2", "g3"], bays: ["hb-int", "hb-test", "hb-acc", "hb-prod"],
      // parcel x offsets: at a bay, and just before the gate that follows it
      bay: [0, 260, 520, 780], before: [80, 340, 600],
      scenarios: {
        healthy: [
          { cap: "Version 2.4 lands in int and passes its health check.", bay: [0, "go"], wait: 900 },
          { cap: "int → test: source healthy, scans within policy, Grafana reads GO. The gate opens.", to: "before", i: 0, gate: [0, "go"], wait: 1300 },
          { cap: "Deployed to test, then verified: the health check passes and the version answering is 2.4.", to: "bay", i: 1, bay: [1, "go"], wait: 1300 },
          { cap: "test → acc: every check is green again, so it moves on.", to: "before", i: 1, gate: [1, "go"], wait: 1200 },
          { cap: "Running in acc, healthy.", to: "bay", i: 2, bay: [2, "go"], wait: 1200 },
          { cap: "acc → prod: the belt stops. Production waits for a QA sign-off for this exact version and the production password. That last step stays a human decision.", to: "before", i: 2, gate: [2, "warn"], wait: 0 },
        ],
        held: [
          { cap: "Version 2.5 lands in int and is healthy.", bay: [0, "go"], wait: 900 },
          { cap: "int → test: Grafana's \"Image CVEs (Grype)\" check reads 0, which is NO-GO. The image has critical CVEs.", to: "before", i: 0, gate: [0, "nogo"], hold: true, wait: 0 },
        ],
        rollback: [
          { cap: "Version 2.6 passes int and every gate into test.", bay: [0, "go"], wait: 700 },
          { cap: "The int → test gate reads go.", to: "before", i: 0, gate: [0, "go"], wait: 1100 },
          { cap: "Deployed to test… but the health check keeps failing after its retries.", to: "bay", i: 1, bay: [1, "nogo"], wait: 1700 },
          { cap: "Ring Promoter rolls test back to the previous version on its own and writes the failure to history, where it becomes a learned blocker.", to: "bay", i: 0, bay: [1, "go"], hold: true, wait: 0 },
        ],
      },
    },
    levels: {
      parcel: "lv-parcel", gates: ["lv1", "lv2", "lv3", "lv4", "lv5", "lv6", "lv7"],
      before: [12, 152, 292, 432, 572, 712, 852], end: 960,
      scenarios: {
        clear: [
          ...[0, 1, 2, 3, 4, 5, 6].map((i) => ({ cap: ["Save: no secrets in the repository.", "Test: static analysis is clean.", "Pack: image, dependency and licence scans are within policy.", "Build: no IaC misconfigurations.", "Run: the dynamic scan passes.", "Watch: the dashboard gate reads GO.", "Budget: there is error budget left."][i], to: "before", i, gate: [i, "go"], wait: 700 })),
          { cap: "Every checkpoint passes, so the parcel rides the whole belt, from Save to Budget.", to: "end", wait: 0 },
        ],
        docker: [
          { cap: "Save: the secrets scan is clean.", to: "before", i: 0, gate: [0, "go"], wait: 700 },
          { cap: "Test: static analysis is clean.", to: "before", i: 1, gate: [1, "go"], wait: 700 },
          { cap: "Pack: the image scan finds critical CVEs, and that checkpoint is enforced. The parcel is held here; nothing after it runs.", to: "before", i: 2, gate: [2, "nogo"], hold: true, wait: 0 },
        ],
        unbuilt: [
          { cap: "Save, Test and Pack all pass…", to: "before", i: 0, gate: [0, "go"], wait: 600 },
          { cap: "", to: "before", i: 1, gate: [1, "go"], wait: 600 },
          { cap: "", to: "before", i: 2, gate: [2, "go"], wait: 600 },
          { cap: "…but this app declares no infrastructure as code, so Build has no checkpoint. The parcel waits at the first level not yet built: that is the next thing to improve.", to: "before", i: 3, gate: [3, "off"], wait: 0 },
        ],
      },
    },
  };

  for (const stage of document.querySelectorAll(".belt-stage[data-belt]")) {
    const b = belts[stage.dataset.belt]; if (!b) continue;
    const parcel = document.getElementById(b.parcel), cap = stage.querySelector(".belt-caption");
    let run = 0, current = Object.keys(b.scenarios)[0];
    const setArch = (id, tone) => { const a = document.getElementById(id), l = document.getElementById(id + "-lamp"); if (a) a.style.stroke = C[tone]; if (l) l.style.fill = C[tone]; };
    const reset = () => { b.gates.forEach((g) => setArch(g, "off")); (b.bays || []).forEach((h) => (document.getElementById(h).style.fill = C.off));
      stage.classList.remove("held"); parcel.style.transition = "none"; parcel.style.transform = "translateX(0px)"; parcel.getBoundingClientRect(); parcel.style.transition = ""; };
    async function play(name) {
      const me = ++run; current = name; reset();
      for (const btn of stage.querySelectorAll("[data-scenario]")) btn.setAttribute("aria-pressed", String(btn.dataset.scenario === name));
      await sleep(350);
      for (const st of b.scenarios[name]) {
        if (me !== run) return;
        if (st.to) parcel.style.transform = `translateX(${st.to === "end" ? b.end : b[st.to][st.i]}px)`;
        await sleep(st.to ? 900 : 0); if (me !== run) return;
        if (st.gate) setArch(b.gates[st.gate[0]], st.gate[1]);
        if (st.bay) document.getElementById(b.bays[st.bay[0]]).style.fill = C[st.bay[1]];
        if (st.cap) cap.textContent = st.cap;
        if (st.hold) { stage.classList.remove("held"); void stage.offsetWidth; stage.classList.add("held"); }
        await sleep(st.wait);
      }
    }
    stage.addEventListener("click", (e) => { const t = e.target.closest("button"); if (!t) return; if (t.dataset.scenario) play(t.dataset.scenario); if (t.hasAttribute("data-replay")) play(current); });
    // Start when the belt scrolls into view, once.
    new IntersectionObserver((es, io) => { if (es.some((x) => x.isIntersecting)) { io.disconnect(); play(current); } }, { threshold: 0.35 }).observe(stage);
  }
})();
