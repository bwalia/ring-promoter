<!-- BEGIN:nextjs-agent-rules -->
# This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` before writing any code. Heed deprecation notices.

# THE THEME IS LOCKED — do not change it

When improving the UI, do NOT change the theme. There are two looks, both the repo owner's deliberate choice:

- **Console**: neutral near-black tokens in `src/app/globals.css`. A blue-violet redesign was explicitly reverted in ring-promoter PR #31.
- **Public site** (landing, videos, legal, technotes, /compare/): the KeyNudge family the owner chose in Dec 2026. Bricolage Grotesque display, Inter body, JetBrains Mono; dark teal `#0b1416` + mint `#3ee6b8`, light paper `#f4f1ea` + deep green `#0b7a5e`; light/dark toggle in the header. Tokens live in the `.mk` block of `globals.css` (mirrored in `public/technotes/technotes.css` and `public/compare/index.html`). Marketing components use only the `mk-*` utilities, never raw neutral/emerald/white.
- **Blog** (`/blog/`): posts live in the OpsAPI CMS, workspace `ring-promoter` (same CMS as the wslvault.org blog), and are read at build time by `src/lib/blog.ts` (public endpoints, no credential; `OPSAPI_URL`/`OPSAPI_NAMESPACE` override). Post sources are in `../blog/posts/`; `python3 blog/publish.py` creates or updates them. Videos for a post's page are listed in `postVideos` in `src/content/videos.ts`. The Pages build runs every 3 hours to pick up new posts. The console image leaves the blog out.

Layout, components, UX and motion may be improved freely, but colour tokens and the overall look stay as they are unless the repo owner explicitly asks for a theme change.
<!-- END:nextjs-agent-rules -->
