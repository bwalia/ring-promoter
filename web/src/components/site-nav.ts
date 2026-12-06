// The public site's one menu, used by the landing page, the video library,
// the legal pages and (as static HTML) /compare/. Change it here; the compare
// page's copy is in web/public/compare/index.html and must be kept in step.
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
      { label: "How it works", href: "/#protocol", hint: "Rings, health gates and automatic rollback" },
      { label: "Live ops", href: "/#live-ops", hint: "Jobs, history and the Radar view" },
      { label: "Production gate", href: "/#gate", hint: "Password, QA sign-off and change requests" },
      { label: "Deployers", href: "/#deployers", hint: "Kubernetes, Helm, VMs and CI" },
      { label: "Configuration", href: "/#config", hint: "One YAML file per fleet" },
      { label: "iPhone & iPad app", href: "/#ios", hint: "Promote and approve on the go" },
    ],
  },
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
