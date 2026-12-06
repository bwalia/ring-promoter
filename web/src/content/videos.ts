// The video library: every Ring Promoter video on the @balinderwalia YouTube
// channel. /videos and /videos/<slug>/ are generated from this list.
//
// Thumbnails are copies of each video's YouTube thumbnail in
// public/videos/thumbs/<youtubeId>.jpg, so a page makes no request to YouTube
// until someone presses play. Chapters are only listed where the video's own
// YouTube chapters are correct; times are m:ss from the start.

export type TopicId = "ai" | "gates" | "views" | "getting-started" | "case-study";

export type Video = {
  slug: string;
  youtubeId: string;
  title: string;
  /** One line for cards and search results. */
  tagline: string;
  /** A short paragraph for the video's own page. */
  summary: string;
  /** What you'll see, in order. */
  points: string[];
  duration: string;
  uploadDate: string;
  topics: TopicId[];
  /** Lower is first in "Start here"; absent means not featured. */
  featuredRank?: number;
  captions?: boolean;
  chapters?: { t: string; title: string }[];
  note?: string;
  /** Search keywords: tools, CVEs, concepts a viewer might type. Lower case. */
  keywords: string[];
};

export const topics: { id: TopicId; title: string; lead: string }[] = [
  { id: "getting-started", title: "Getting started", lead: "What Ring Promoter is and how a release travels int → test → acc → prod." },
  { id: "ai", title: "AI crew", lead: "The AI crew that reviews each hop, and AI diagnosis when a promotion fails." },
  { id: "gates", title: "Gates & security", lead: "Health gates, QA gates, security checkpoints and the human gate before production." },
  { id: "views", title: "Radar, Orbit & Lanes", lead: "The views that show where every version sits and how far it has earned." },
  { id: "case-study", title: "Case studies", lead: "Real services promoted with Ring Promoter." },
];

export const videos: Video[] = [
  {
    slug: "grafana-go-no-go-gates",
    youtubeId: "xsZ7QX6wKZ8",
    title: "Grafana go / no-go gates: how QA and security evidence decides every promotion",
    tagline: "CI pushes the evidence, Grafana shows it, and every hop reads GO, CHECK, NO-GO or UNKNOWN.",
    summary:
      "A live walkthrough of the Grafana gate on the training instance. CI pushes unit-test and security-scan results as metrics; Ring Promoter reads them through Grafana with a read-only token and judges each check against its thresholds. A real govulncheck no-go is fixed with Go 1.26.11, Hello World is promoted from int to test, Hello Java is held by 25 critical image CVEs, and production still waits for a QA sign-off for the exact version.",
    points: [
      "How CI evidence becomes Grafana metrics, and how Ring Promoter reads them",
      "Thresholds per check: GO, CHECK, NO-GO, and UNKNOWN when there is no data",
      "A real no-go fixed: GO-2026-6859 in net/http, cleared by Go 1.26.11",
      "A GO promotion from int to test, with automatic rollback behind it",
      "A NO-GO held with its reason: Hello Java's image CVEs",
      "Overrides need a reason and are audited; production needs QA sign-off",
    ],
    duration: "3:59",
    uploadDate: "2026-12-06",
    topics: ["gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Grafana go / no-go gates" },
      { t: "0:27", title: "Evidence from CI, in Grafana" },
      { t: "0:51", title: "Thresholds: go, check, no-go, unknown" },
      { t: "1:24", title: "A real no-go, fixed" },
      { t: "1:53", title: "GO: promote Hello World to test" },
      { t: "2:32", title: "NO-GO: Hello Java's image" },
      { t: "2:53", title: "Held, with the reason" },
      { t: "3:22", title: "Production stays human" },
      { t: "3:39", title: "Wrap-up" },
    ],
    keywords: ["grafana","qa gates","go no-go","evidence gate","unit tests","coverage","govulncheck","grype","cve","security scans","override","qa sign-off","prometheus","pushgateway"],
  },
  {
    slug: "release-day-ai-crew",
    youtubeId: "Bn-wLqOAeMY",
    title: "Release day: the AI crew decides what ships",
    tagline: "Five services, every gate and security scan, and an AI crew deciding which version moves on and which needs scrutiny.",
    summary:
      "Release day on a live Ring Promoter instance. Five services have new versions waiting. You watch the Seven levels of DevOps checkpoints, the security scans and an AI crew on Claude decide each one: one moves on by itself on AutoPilot, one passes with caveats, two are stopped with a reason and a proposed fix, and one real service waits for a human.",
    points: [
      "The Radar view: every app and every ring at a glance",
      "Seven levels of DevOps: the conveyor belt of security checkpoints, with departure boards",
      "The AI crew (release captain, AppSec sentinel, SRE watch and code fixer) in Pilot, CoPilot and AutoPilot flight modes",
      "Grafana evidence gates, learned blockers, and the AI fixer's root cause and fix",
      "The built-in secrets scanner, or GitHub or GitLab secret scanning, your choice",
      "Text4Shell (CVE-2022-42889) stopping Billing Engine, and a leaked AWS key blocking API Gateway",
      "Observability and enforced error budgets; production stays a human call",
    ],
    duration: "5:56",
    uploadDate: "2026-12-06",
    topics: ["ai", "gates", "views"],
    featuredRank: 1,
    captions: true,
    chapters: [
      { t: "0:00", title: "Release day with the AI crew" },
      { t: "0:21", title: "The Radar view" },
      { t: "0:47", title: "Seven levels of DevOps: Hello Java" },
      { t: "1:25", title: "The AI crew and flight modes" },
      { t: "2:05", title: "Evidence gates and learned blockers" },
      { t: "2:33", title: "Security checkpoints and the secrets scanner" },
      { t: "3:12", title: "Moves on: Identity Service on AutoPilot" },
      { t: "3:42", title: "Passes with caveats: Notification Service" },
      { t: "4:03", title: "Needs scrutiny: Billing Engine and Text4Shell" },
      { t: "4:44", title: "Blocked: API Gateway and a leaked AWS key" },
      { t: "5:09", title: "Observability and error budgets" },
      { t: "5:32", title: "Wrap-up" },
    ],
    note: "Filmed on the ring-promoter.fictionally.org training instance. Hello Java uses its real CI scan results; the other four services use demo scenario data, labelled as such in the app, with real CVE identifiers. Synthetic voice.",
    keywords: ["ai crew","claude","copilot","autopilot","pilot","radar","seven levels","devops","grafana","learned blockers","code fixer","secrets scanner","gitleaks","github secret scanning","gitlab secret detection","text4shell","cve-2022-42889","aws key","leaked credential","grype","trivy","semgrep","sast","sca","error budget","slo","observability","spring boot","java","qa sign-off"],
  },
  {
    slug: "quick-introduction",
    youtubeId: "SjXwaTVuYhM",
    title: "A quick introduction to Ring Promoter",
    tagline: "Every release earns production: rings, health gates, automatic rollback and a full audit history.",
    summary:
      "The short introduction. Ring Promoter is a small, AI-assisted promotion control plane that routes application versions through deployment rings, with a health gate at each step, automatic rollback when checks fail and a complete audit history. It runs as a single Go binary, for Kubernetes and VM-based apps.",
    points: [
      "Deployment rings: int → test → acc → prod",
      "Health gates at every step, and automatic rollback when checks fail",
      "A complete audit history of every promotion",
      "One Go binary, for Kubernetes and VM-based apps",
    ],
    duration: "7:22",
    uploadDate: "2026-09-01",
    topics: ["getting-started"],
    featuredRank: 2,
    keywords: ["introduction","overview","rings","health gates","rollback","audit","go binary","kubernetes","vm"],
  },
  {
    slug: "qa-gates-before-production",
    youtubeId: "Vs2Em0HPvoY",
    title: "Don't auto-promote to prod: QA gates before production",
    tagline: "Auto-promote the early rings, and put health checks and a human in front of production.",
    summary:
      "Auto-promote everything, or put a human and a health gate in front of production? This walkthrough shows where QA gates sit in the ring pipeline, auto-promote hops against gated hops (especially acc → prod), and why AI-assisted teams still need hard gates before production, with automatic rollback behind them.",
    points: [
      "Where QA and quality gates sit in the ring pipeline",
      "Auto-promote hops against gated hops, especially acc → prod",
      "Human gates at acceptance and production",
      "Health and version checks as first-class quality gates",
      "Why AI-assisted teams still need hard gates, and how automatic rollback fits in",
    ],
    duration: "3:29",
    uploadDate: "2026-09-10",
    topics: ["gates"],
    featuredRank: 3,
    keywords: ["qa gates","quality gates","human gate","auto-promote","approval","production password","health check","version check","rollback","acc to prod"],
  },
  {
    slug: "full-demo-int-to-prod",
    youtubeId: "O4-yqHdeq8Q",
    title: "Ship it to prod safely: one app, int → test → acc → prod",
    tagline: "The full demo: one application promoted all the way from integration to production.",
    summary:
      "The full walkthrough. One application goes from int to test to acc to prod, one ring at a time, with a health check before and after every promotion, automatic rollback if the target ring stays unhealthy, and a history record for every seed, promotion and rollback.",
    points: [
      "How Ring Promoter works, and the int → test → acc → prod pipeline",
      "Promoting one real application all the way to production",
      "The health check that runs before and after every promotion, with retries and version checks",
      "Automatic rollback, optional auto-promote per ring, and production behind a human decision",
      "The history record that every promotion leaves behind",
    ],
    duration: "29:22",
    uploadDate: "2026-09-10",
    topics: ["getting-started", "gates"],
    featuredRank: 4,
    keywords: ["demo","walkthrough","int to prod","health check","rollback","history","audit","auto-promote","postgresql","yaml","k3s","kubernetes","vm","ai diagnosis"],
  },
  {
    slug: "workstation-ai-shop-int-to-prod",
    youtubeId: "J_aNJ5UvCmM",
    title: "Workstation AI Shop on Ring Promoter",
    tagline: "A GPU storefront with an autonomous AI sales agent, promoted int → test → acc → prod.",
    summary:
      "How Workstation AI Shop, a GPU storefront with a fully autonomous AI sales agent, is promoted through Ring Promoter's rings. Why an AI storefront needs the same promotion discipline as a payments API: health-gated hops, automatic rollback, and a human gate before production while the early rings move fast.",
    points: [
      "The Orbit board: Workstation AI Shop live on int, test, acc and prod",
      "Why an AI sales storefront needs the same discipline as a payments API",
      "Health-gated hops and automatic rollback",
      "A human gate before production, while early rings move fast",
      "What release engineers and stakeholders share on one screen",
    ],
    duration: "5:26",
    uploadDate: "2026-10-06",
    topics: ["case-study", "views"],
    chapters: [
      { t: "0:00", title: "Why the AI Shop needs ring discipline" },
      { t: "0:40", title: "Orbit: Workstation AI Shop on INT" },
      { t: "1:40", title: "int → test → acc" },
      { t: "2:40", title: "Human gate before PROD" },
      { t: "3:40", title: "What stakeholders should look for" },
      { t: "4:20", title: "Links & next steps" },
    ],
    keywords: ["case study","workstation","ai shop","ai sales agent","gpu","storefront","orbit","human gate","rollback","stakeholders"],
  },
  {
    slug: "orbit-and-lanes",
    youtubeId: "hNU4sWxrDFk",
    title: "Rings, Orbit and Lanes side by side (v1.0.2)",
    tagline: "Two views of the same promotion truth: where versions sit, and how far the newest build has earned.",
    summary:
      "Ring Promoter v1.0.2 puts the Orbit and Lanes views side by side across int → test → acc → prod. Orbit shows where every version sits, with production closest to the centre; Lanes shows how far the newest build has earned its way towards production.",
    points: [
      "The Orbit board: production closest in, acc, test and int as outer rings",
      "The Lanes view of the same promotion state",
      "Where each version sits, and how far the newest build has earned",
    ],
    duration: "4:43",
    uploadDate: "2026-09-25",
    topics: ["views"],
    keywords: ["orbit","lanes","rings","v1.0.2","release","views","dashboard","deployer board"],
  },
  {
    slug: "safe-kubernetes-releases-with-ai",
    youtubeId: "4V8TRAjPJaA",
    title: "Safe Kubernetes releases with AI",
    tagline: "AI-assisted diagnosis and ring-based release control instead of a single big-bang deploy.",
    summary:
      "How AI-assisted diagnosis and ring-based release control help you ship to production without gambling on a single big-bang deploy: one Go binary, health-gated promotions, production password gates when you need them, and a clear trail of what ran, when and why.",
    points: [
      "Health-gated promotions through int → test → acc → prod",
      "AI-assisted diagnosis when a promotion fails",
      "Automatic rollback, and production password gates",
      "A full audit trail of every promotion",
    ],
    duration: "7:22",
    uploadDate: "2026-09-07",
    topics: ["ai", "gates"],
    keywords: ["kubernetes","ai diagnosis","rollback","production password","audit","go binary","big bang deploy","gitops"],
  },
  {
    slug: "every-release-earns-production",
    youtubeId: "IzhvmrwEebE",
    title: "Every release earns production: the product overview",
    tagline: "The longer tour of the operational features: rings, health gates, rollback and audit history.",
    summary:
      "The product overview, for after the quick introduction. A closer look at the operational side of Ring Promoter: routing versions through deployment rings, the health gate at each step, automatic rollback when checks fail, and the audit history, for Kubernetes and VM apps from one Go binary.",
    points: [
      "Routing versions through deployment rings",
      "Health gates at each step, and automatic rollback",
      "The complete audit history",
      "Kubernetes and VM apps from one Go binary",
    ],
    duration: "19:19",
    uploadDate: "2026-09-01",
    topics: ["getting-started"],
    keywords: ["overview","product tour","rings","health gates","rollback","audit","kubernetes","vm","go binary"],
  },
];
