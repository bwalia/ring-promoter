#!/usr/bin/env python3
"""Publish blog/posts/* to the OpsAPI CMS, which serves ringpromoter.com/blog/.

    python3 blog/publish.py            # create the workspace if needed, then create or update every post
    python3 blog/publish.py --dry-run  # show what would happen, change nothing

Each post is two files: <slug>.html (the body) and <slug>.json (title, excerpt,
author, tags, SEO). Posts are matched by slug, so running it again updates
them in place.

Auth: an OpsAPI sign-in token (JWT) for an account that may create
workspaces. It is read from $OPSAPI_TOKEN or asked for without echoing; it is
never printed or written anywhere. Host and workspace come from $OPSAPI_URL
(default https://opsapi.workstation.co.uk) and $OPSAPI_NAMESPACE (default
ring-promoter), the same variables the site build reads (web/src/lib/blog.ts).

The site is a static export, so a new or changed post appears after the next
"Deploy landing page (GitHub Pages)" run (it also runs on a schedule).
"""
import getpass
import json
import os
import pathlib
import sys
import urllib.error
import urllib.parse
import urllib.request

BASE = os.environ.get("OPSAPI_URL", "https://opsapi.workstation.co.uk").rstrip("/")
NS = os.environ.get("OPSAPI_NAMESPACE", "ring-promoter").strip()
NS_NAME = "Ring Promoter"
NS_DESCRIPTION = "Ring Promoter website content (ringpromoter.com blog)."
POSTS = pathlib.Path(__file__).resolve().parent / "posts"
DRY = "--dry-run" in sys.argv


def call(method, path, token, body=None, ns=None):
    headers = {"Accept": "application/json", "Authorization": f"Bearer {token}"}
    if ns:
        headers["X-Namespace-Slug"] = ns
    data = None
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE + path, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        try:
            return e.code, json.loads(e.read() or b"null")
        except ValueError:
            return e.code, None


def fail(msg):
    print(f"error: {msg}", file=sys.stderr)
    sys.exit(1)


def err_text(body):
    return (body or {}).get("error") or (body or {}).get("message") or "no details"


def namespace_is_public():
    """True if the workspace already exists. Needs no token, so it also works
    with an API key that is only scoped for the CMS."""
    req = urllib.request.Request(f"{BASE}/api/v2/public/cms/{urllib.parse.quote(NS)}/posts?perPage=1",
                                 headers={"Accept": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return r.status == 200
    except urllib.error.HTTPError:
        return False
    except urllib.error.URLError as e:
        fail(f"could not reach {BASE}: {e.reason}")


def ensure_namespace(token):
    if namespace_is_public():
        print(f"workspace '{NS}': exists")
        return
    status, body = call("GET", "/api/v2/user/namespaces", token)
    if status == 403:
        fail(f"workspace '{NS}' was not found, and this API key can't list or create workspaces. "
             "Create it in OpsAPI, or set OPSAPI_NAMESPACE to its slug.")
    if status == 401:
        fail("OpsAPI refused the token (401). Sign in again and use a fresh token.")
    if status != 200:
        fail(f"could not list workspaces ({status}): {err_text(body)}")
    items = body.get("data") or []
    if isinstance(items, dict):
        items = items.get("namespaces") or items.get("items") or []
    if any(n.get("slug") == NS for n in items):
        print(f"workspace '{NS}': exists")
        return
    if DRY:
        print(f"workspace '{NS}': would create ({NS_NAME})")
        return
    status, body = call("POST", "/api/v2/user/namespaces", token,
                        {"name": NS_NAME, "slug": NS, "description": NS_DESCRIPTION})
    if status not in (200, 201):
        fail(f"could not create workspace '{NS}' ({status}): {err_text(body)}")
    print(f"workspace '{NS}': created")


def find_post(token, slug):
    q = urllib.parse.urlencode({"search": slug, "perPage": 100})
    status, body = call("GET", f"/api/v2/cms/posts?{q}", token, ns=NS)
    if status == 404 and DRY:
        return None  # the workspace doesn't exist yet
    if status != 200:
        fail(f"could not list posts in '{NS}' ({status}): {err_text(body)}")
    for p in body.get("data") or []:
        if p.get("slug") == slug:
            return p
    return None


def publish(token, meta_path):
    meta = json.loads(meta_path.read_text())
    slug = meta["slug"]
    html_path = meta_path.with_suffix(".html")
    if not html_path.exists():
        fail(f"{html_path.name} is missing")
    post = {**meta, "content_html": html_path.read_text(), "status": "published", "visibility": "public"}
    existing = find_post(token, slug)
    if DRY:
        print(f"post '{slug}': would {'update' if existing else 'create'}")
        return
    if existing:
        status, body = call("PUT", f"/api/v2/cms/posts/{existing['uuid']}", token, post, ns=NS)
        verb = "updated"
    else:
        status, body = call("POST", "/api/v2/cms/posts", token, post, ns=NS)
        verb = "created"
    if status not in (200, 201):
        fail(f"could not save post '{slug}' ({status}): {err_text(body)}")
    print(f"post '{slug}': {verb}, published")


def main():
    metas = sorted(POSTS.glob("*.json"))
    if not metas:
        fail(f"no posts in {POSTS}")
    token = os.environ.get("OPSAPI_TOKEN") or getpass.getpass("OpsAPI token (hidden): ")
    token = token.strip()
    if not token:
        fail("no token given")
    print(f"OpsAPI {BASE}, workspace '{NS}'{' (dry run)' if DRY else ''}")
    ensure_namespace(token)
    for m in metas:
        publish(token, m)
    if not DRY:
        print(f"check: {BASE}/api/v2/public/cms/{NS}/posts")
        print("then run 'Deploy landing page (GitHub Pages)' (or wait for its schedule) to show it on ringpromoter.com/blog/")


if __name__ == "__main__":
    main()
