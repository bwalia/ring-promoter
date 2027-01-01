// The public site's one menu, used by the landing page, the video library,
// the legal pages, the blog and (as static HTML) /compare/ and /technotes/. Change
// it here; the static pages' copies in web/public/compare/ and web/public/technotes/
// must be kept in step.
//
// Links are written for the public site, where "/" is the landing page, so
// in-page sections are "/#…" and work from every page.

export type NavLink = { label: string; href: string; hint?: string; external?: boolean };
export type NavItem = NavLink | { label: string; id: string; items: NavLink[] };

export const SITE_NAV: NavItem[] = [
  {
    label: "Product",
    id: "product",
    items: [
      { label: "Why rings", href: "/#why", hint: "Earn production, don't bet on it" },
      { label: "How a release travels", href: "/#protocol", hint: "One ring at a time, health-gated" },
      { label: "The gates that decide", href: "/#gates", hint: "Evidence, policy and an AI crew" },
      { label: "Production stays human", href: "/#gate", hint: "Sign-off, password, instant rollback" },
      { label: "Run it day to day", href: "/#live-ops", hint: "Live jobs, history and the Radar view" },
      { label: "Fits your stack", href: "/#deployers", hint: "Kubernetes, VMs through CI, one YAML file" },
      { label: "iPhone & iPad app", href: "/#ios", hint: "Promote and approve on the go" },
    ],
  },
  { label: "Technotes", href: "/technotes/" },
  { label: "Blog", href: "/blog/" },
  { label: "Videos", href: "/videos/" },
  { label: "What's new", href: "/#releases" },
  { label: "Compare", href: "/compare/" },
  {
    label: "Resources",
    id: "resources",
    items: [
      { label: "FAQ", href: "/#faq" },
      { label: "Roadmap", href: "/#roadmap" },
      { label: "Support", href: "/support/" },
      { label: "Privacy", href: "/privacy/" },
      { label: "Terms", href: "/terms/" },
      { label: "GitHub", href: "https://github.com/bwalia/ring-promoter", external: true },
      { label: "YouTube", href: "https://www.youtube.com/@balinderwalia", external: true },
    ],
  },
];

/**
 * Where "Open the console" goes. The console is served by the Go binary, so
 * in the embedded build it is "/"; the public site sets
 * NEXT_PUBLIC_CONSOLE_URL to a running instance (see deploy-pages.yml).
 */
export const CONSOLE_URL = process.env.NEXT_PUBLIC_CONSOLE_URL?.trim() || "/";
