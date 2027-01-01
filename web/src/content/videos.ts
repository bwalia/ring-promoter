// The video library: every Ring Promoter video on the @balinderwalia YouTube
// channel. /videos and /videos/<slug>/ are generated from this list.
//
// Thumbnails are copies of each video's YouTube thumbnail in
// public/videos/thumbs/<youtubeId>.jpg, so a page makes no request to YouTube
// until someone presses play. Chapters are only listed where the video's own
// YouTube chapters are correct; times are m:ss from the start.

export type TopicId = "use-cases" | "ai" | "gates" | "views" | "getting-started" | "case-study";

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
  { id: "use-cases", title: "Use cases", lead: "Everyday jobs, start to finish: a leaked secret, a rollback, a regulated release, a failed deploy and the morning fleet check." },
  { id: "getting-started", title: "Getting started", lead: "What Ring Promoter is and how a release travels int → test → acc → prod." },
  { id: "ai", title: "AI crew", lead: "The AI crew that reviews each hop, and AI diagnosis when a promotion fails." },
  { id: "gates", title: "Gates & security", lead: "Health gates, QA gates, security checkpoints and the human gate before production." },
  { id: "views", title: "Radar, Orbit & Lanes", lead: "The views that show where every version sits and how far it has earned." },
  { id: "case-study", title: "Case studies", lead: "Real services promoted with Ring Promoter." },
];

export const videos: Video[] = [
  {
    slug: "group-promotion-one-password",
    youtubeId: "tO8T4ETlsI8",
    title: "Promote a group of services with one password, in order, with AI-suggested steps",
    tagline: "Six services go from acc to prod in three steps, migration first, with one password and one final confirmation, on the web and on iPhone.",
    summary:
      "The Shop platform group has six services: a database migration, a Redis cache, the API, the web storefront, an order worker and a docs site. Promote group moves them all from acc to prod in one dialog. Promote in order splits the rollout into steps that wait for each other, starting from the dependency map; the AI refines the order so the migration goes first, and its answer is checked against the map. The production password is typed once for the whole group, and the browser's password manager can save it. A final confirmation lists every app, version and step. On iPhone, the password can be remembered in the Keychain and released by Face ID, so the next group promotion needs only the final confirmation.",
    points: [
      "One dialog for the whole group: every ready app, with the version it will move",
      "Promote in order: steps that wait for the one before to deploy and pass health checks",
      "The AI suggests the order, migration first, checked against the dependency map",
      "One password for the group, saveable by the browser's password manager",
      "The final confirmation, then three steps running one after another",
      "On iPhone: remember the password in the Keychain, then confirm with Face ID",
    ],
    duration: "2:33",
    uploadDate: "2027-01-01",
    topics: ["use-cases", "gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Promote a whole group to production" },
      { t: "0:04", title: "The Shop platform group" },
      { t: "0:19", title: "One dialog for the whole group" },
      { t: "0:28", title: "Promote in order" },
      { t: "0:39", title: "AI suggests the order" },
      { t: "0:55", title: "One password, saved by your browser" },
      { t: "1:07", title: "The final confirmation" },
      { t: "1:18", title: "Steps run one after another" },
      { t: "1:35", title: "On iPhone: remember the password" },
      { t: "1:59", title: "Next time: saved password + Face ID" },
      { t: "2:24", title: "Wrap-up" },
    ],
    keywords: ["use case", "group promotion", "batch promote", "promote many services", "rollout order", "database migration", "dependency map", "ai order", "one password", "password manager", "keychain", "face id", "iphone", "final confirmation", "progressive delivery"],
  },
  {
    slug: "leaked-secret-stops-the-release",
    youtubeId: "g37cQ3_njZM",
    title: "A leaked secret stops the release: secrets scanning as a promotion gate",
    tagline: "Gitleaks finds a committed secret in API Gateway 5.2.0, and the hop into test is blocked before anything ships.",
    summary:
      "A password is committed to the repository. The build is green and the image is pushed, so GitOps would ship it anyway. On the live training instance, API Gateway 5.2.0 passes its code and dependency scans, but gitleaks finds one critical secret. The app's security policy needs secret scans with zero critical findings into test, so Deployment Controls blocks the hop at 58/100 and the promote dialog reads NO-GO. Asked in CoPilot, the AI crew says NO-GO too, with the right fix: rotate the credential, remove it from the code and the git history, rebuild and re-scan.",
    points: [
      "The scans CI posted for 5.2.0: Semgrep and Trivy pass, gitleaks finds one critical",
      "The app's security policy: required scans, zero critical and high, scans under 30 days old",
      "Deployment Controls: int → test blocked at 58/100, with the reason",
      "The promote dialog: the security checkpoint reads NO-GO before anything is deployed",
      "The AI crew's verdict: rotate the credential first, then clean the history and re-scan",
    ],
    duration: "2:41",
    uploadDate: "2026-12-19",
    topics: ["use-cases", "gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "A leaked secret, caught before test" },
      { t: "0:18", title: "API Gateway's pipeline" },
      { t: "0:33", title: "The scans for this exact version" },
      { t: "0:52", title: "The app's security policy" },
      { t: "1:11", title: "Deployment Controls: blocked" },
      { t: "1:30", title: "The promote dialog says no-go too" },
      { t: "1:46", title: "Ask the AI crew" },
      { t: "2:03", title: "The crew's verdict" },
      { t: "2:24", title: "Wrap-up" },
    ],
    keywords: ["use case", "secrets", "secret scanning", "leaked secret", "gitleaks", "semgrep", "trivy", "sarif", "devsecops", "security policy", "credential rotation", "git history", "no-go", "copilot", "gitops"],
  },
  {
    slug: "undo-a-bad-release",
    youtubeId: "AOUoupWIbiw",
    title: "Undo a bad release in one click: rollbacks in Ring Promoter",
    tagline: "Every ring remembers its previous version, and rollbacks are never blocked by gates.",
    summary:
      "A release reaches test, then the numbers look wrong. On the live training instance, Data Pipeline 1.24.0 is promoted into test and health-checked. Then the test ring is rolled back to 1.23.0 from its details sheet, with no rebuild and no tag hunting. The rollback is deployed and health-checked like any change. It is never blocked by a security policy, a missing sign-off or a spent error budget, and history records both steps. A promotion that stays unhealthy is rolled back automatically.",
    points: [
      "Promote 1.24.0 into test, with source and target health checks",
      "The ring details sheet: previous version and Roll back to 1.23.0",
      "Rollbacks are deployed and health-checked, and never blocked by gates",
      "History records the promotion and the rollback",
      "Automatic rollback when a promotion stays unhealthy",
    ],
    duration: "2:18",
    uploadDate: "2026-12-19",
    topics: ["use-cases", "getting-started"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Undo a bad release" },
      { t: "0:18", title: "Data Pipeline's rings" },
      { t: "0:33", title: "Promote 1.24 into test" },
      { t: "0:51", title: "Something is wrong" },
      { t: "1:05", title: "The previous version is one click away" },
      { t: "1:19", title: "Roll back" },
      { t: "1:40", title: "Recorded in history" },
      { t: "1:52", title: "Automatic rollback" },
      { t: "2:06", title: "Wrap-up" },
    ],
    keywords: ["use case", "rollback", "roll back", "undo", "incident", "previous version", "health check", "automatic rollback", "history", "audit", "data pipeline"],
  },
  {
    slug: "regulated-releases",
    youtubeId: "3KL_bzr-PoE",
    title: "Regulated releases: change requests, maintenance windows and sign-off as gates",
    tagline: "Bank API needs a Jira ticket, an open window and a named sign-off before production, enforced and audited.",
    summary:
      "In a bank, production needs a change ticket, an agreed window and an accountable sign-off. On the live training instance, Bank API shows each one as a gate. Into acceptance, a valid Jira change request is checked at promote time, and Ring Promoter refuses the hop without one, even from a pipeline. Into production, the hop is blocked at 57/100 until a QA or release-engineer sign-off for that exact version and an open maintenance window are in place. The promote dialog collects the window, the sign-off, the change request and the production password, and audits each one. An AI briefing tells the release engineer what to do today.",
    points: [
      "Into acceptance: a Jira change request, checked at promote time",
      "Into production: sign-off for this exact version, an open window and the change request",
      "Maintenance windows as a freeze for people and pipelines alike",
      "The promote dialog: window, sign-off, change request and production password, all audited",
      "An AI briefing for the release engineer",
    ],
    duration: "2:10",
    uploadDate: "2026-12-19",
    topics: ["use-cases", "gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Releases an auditor can follow" },
      { t: "0:18", title: "Bank API" },
      { t: "0:30", title: "Into acceptance: a change request" },
      { t: "0:48", title: "Into production: three gates" },
      { t: "1:04", title: "Windows and freezes" },
      { t: "1:16", title: "Everything in one dialog" },
      { t: "1:36", title: "An AI briefing for the release engineer" },
      { t: "1:54", title: "Wrap-up" },
    ],
    keywords: ["use case", "regulated", "compliance", "audit", "change request", "jira", "change management", "maintenance window", "change freeze", "sign-off", "release engineer", "production approval", "fintech", "bank", "ai briefing"],
  },
  {
    slug: "morning-fleet-check",
    youtubeId: "SxKMzkyvXYc",
    title: "The morning fleet check: Radar, Lanes and groups in Ring Promoter",
    tagline: "Nineteen apps, four rings each: what is where, what is stuck and what is unhealthy, on one screen.",
    summary:
      "A Monday-morning check of the whole fleet on the live training instance. The Radar view puts every app on a spoke, with rings from integration to production, Earth (live users) at the centre, and a line showing how far each newest version got. Live health is listed for every app, sorted by time to first byte and probed every 30 seconds, with degraded apps in amber. Filter by keyword or wildcard, switch to Lanes for one row per app, and open a group such as Core Platform to see five services that release together.",
    points: [
      "The Radar view: one spoke per app, rings out to in, Earth at the centre",
      "Reading a spoke: newest version, older version, closed gate",
      "Live health sorted by time to first byte, with degraded apps in amber",
      "Filter the fleet by keyword or wildcard",
      "Lanes, and groups that release together",
    ],
    duration: "2:08",
    uploadDate: "2026-12-19",
    topics: ["use-cases", "views"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Your whole fleet at a glance" },
      { t: "0:15", title: "The Radar view" },
      { t: "0:32", title: "Reading a spoke" },
      { t: "0:52", title: "Live health, sorted by speed" },
      { t: "1:08", title: "Filter the fleet" },
      { t: "1:28", title: "Groups that release together" },
      { t: "1:42", title: "One click to the app" },
      { t: "1:55", title: "Wrap-up" },
    ],
    keywords: ["use case", "fleet", "radar", "orbit", "lanes", "groups", "on-call", "overview", "health", "ttfb", "filter", "wildcard", "microservices", "core platform"],
  },
  {
    slug: "when-a-deploy-fails",
    youtubeId: "rSA6saWScYI",
    title: "When a deploy fails: AI diagnosis and learned blockers",
    tagline: "A kubectl error becomes a plain-words cause and fix, and the crew remembers it for next time.",
    summary:
      "A deploy fails with a wall of kubectl output. On the live training instance, Shopping Cart's first seed into integration failed because the deployment did not exist yet. The AI diagnosis, stored with the run, explains that seeding updates an existing deployment and does not create one. It then lists the fix: apply the manifests first, then check the deployment name, the cluster and namespace, and the container name. Every failed run also becomes a learned blocker that the AI crew checks on the next promotion of that hop. For recurring blockers, the code-fixer agent drafts a permanent fix for a person to review.",
    points: [
      "The failed seed in history: deployment not found",
      "AI diagnosis: why it failed, and how to fix it, in plain words",
      "Learned blockers: failed runs the crew checks on the next promotion",
      "The code-fixer agent for recurring blockers",
    ],
    duration: "1:44",
    uploadDate: "2026-12-19",
    topics: ["use-cases", "ai"],
    captions: true,
    chapters: [
      { t: "0:00", title: "When a deploy fails" },
      { t: "0:17", title: "The failed run" },
      { t: "0:29", title: "AI diagnosis" },
      { t: "0:42", title: "Why it failed, and how to fix it" },
      { t: "1:06", title: "Learned blockers" },
      { t: "1:24", title: "Fix it permanently" },
    ],
    keywords: ["use case", "failed deploy", "deploy failure", "ai diagnosis", "root cause", "kubectl", "not found", "learned blockers", "code fixer", "troubleshooting", "shopping cart", "kubernetes"],
  },
  {
    slug: "ai-crew-safe-to-ship",
    youtubeId: "Wdwm3Z0CVCw",
    title: "Is it safe to ship? How Ring Promoter's AI crew judges every promotion",
    tagline: "AI agents weigh safety and reliability evidence before each hop, and learn from the runs that failed.",
    summary:
      "Ring Promoter's AI crew on Hello Java, live on the training instance. Before each hop, AppSec sentinel, SRE watch and the release captain read evidence for the exact version: scans, uptime and latency against normal, error budgets, recent runs and learned blockers. For 1.7.2 into acceptance they say CHECK, not GO: the scans are clean, but an earlier attempt at the same hop had failed. For 1.6.0 they say NO-GO over 26 critical CVEs, and point out that the green scans belong to another version. An AI diagnosis traces the failure to a rollout slower than the deployer's fixed two minutes. After the fix (a per-app rollout_timeout), the release is promoted in CoPilot and lands healthy. Production still needs a person.",
    points: [
      "The crew: AppSec sentinel, SRE watch, release captain and code fixer",
      "Flight modes: Pilot, CoPilot and AutoPilot, and what a no-go blocks",
      "What the crew reads: per-version scans, live probes, error budgets, run history",
      "CHECK, learned from a failed run; NO-GO for 26 critical CVEs on the right version",
      "The AI briefing and the Grafana CVE dashboard it points to",
      "AI diagnosis of a real failure, the fix, and a healthy promotion in CoPilot",
    ],
    duration: "6:22",
    uploadDate: "2026-12-09",
    topics: ["ai", "gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Is this release safe to ship?" },
      { t: "0:22", title: "Meet the crew" },
      { t: "0:50", title: "Flight modes: Pilot, CoPilot, AutoPilot" },
      { t: "1:17", title: "What the crew reads" },
      { t: "1:43", title: "Ask the crew: 1.7.2 into acceptance" },
      { t: "1:56", title: "CHECK: a person should look first" },
      { t: "2:20", title: "Ask about 1.6.0: NO-GO" },
      { t: "2:46", title: "Safety: the right version's evidence" },
      { t: "3:14", title: "The AI briefing for the hop" },
      { t: "3:48", title: "Following the briefing: the CVE dashboard" },
      { t: "4:17", title: "This hop failed once: AI diagnosis" },
      { t: "5:01", title: "Fixed: promote, in CoPilot" },
      { t: "5:29", title: "Landed, healthy" },
      { t: "5:43", title: "Production stays human" },
      { t: "6:01", title: "Wrap-up" },
    ],
    keywords: ["ai crew","ai agents","copilot","autopilot","pilot","flight modes","release safety","reliability","sre","appsec","ai diagnosis","learned blockers","error budget","rollout timeout","cve","grype","grafana","claude","java","hello java"],
  },
  {
    slug: "seven-levels-of-devops",
    youtubeId: "65Z9YAJT2MQ",
    title: "The seven levels of DevOps, with a DevSecOps checkpoint at each",
    tagline: "Save, Test, Pack, Build, Run, Watch, Budget: what each level solves, and the security check that guards it.",
    summary:
      "A tour of the seven levels of DevOps on Hello Java, live on the training instance. Each level starts from the problem it solves: Git, CI/CD, containers, infrastructure as code, Kubernetes, metrics and error budgets. Ring Promoter scores the app against each level and puts a DevSecOps checkpoint at it (secrets, SAST, image, dependency and licence scans, IaC and DAST), judged on the exact release on the belt. Green is evidence, amber is the next step, and red stops the release. Level seven ends with an enforced 99.5% SLO: a spent error budget blocks promotion, while rollbacks are never blocked.",
    points: [
      "The conveyor belt: the release rides through seven stations",
      "Save and Test: Git, deploy history, ring pipeline; secrets and SAST checkpoints",
      "Pack: container images and the image scan, on the exact release",
      "Build and Run: Helm in Git, Kubernetes; IaC and DAST as next steps",
      "Watch: every ring probed every 30 seconds, Grafana dashboards as gates",
      "Budget: an enforced 99.5% SLO, and why a spent budget blocks the hop",
    ],
    duration: "4:45",
    uploadDate: "2026-12-08",
    topics: ["getting-started", "gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "Seven levels of DevOps, and DevSecOps at each" },
      { t: "0:26", title: "The conveyor belt" },
      { t: "0:46", title: "1 · Save: Git" },
      { t: "1:11", title: "2 · Test: CI/CD" },
      { t: "1:38", title: "3 · Pack: Docker" },
      { t: "2:00", title: "4 · Build: infrastructure as code" },
      { t: "2:26", title: "5 · Run: Kubernetes" },
      { t: "2:48", title: "6 · Watch: metrics" },
      { t: "3:12", title: "7 · Budget: error budgets" },
      { t: "3:37", title: "Probed every 30 seconds" },
      { t: "4:01", title: "A spent budget blocks the hop" },
      { t: "4:26", title: "Wrap-up" },
    ],
    keywords: ["seven levels of devops","devops maturity","devsecops","git","ci/cd","docker","terraform","infrastructure as code","helm","kubernetes","metrics","observability","error budget","slo","gitleaks","semgrep","grype","sast","dast","sca","licence scan","java","hello java"],
  },
  {
    slug: "devsecops-26-critical-cves-to-zero",
    youtubeId: "GWVLM1PJXAQ",
    title: "DevSecOps for real: 26 critical CVEs to zero, gated by Ring Promoter",
    tagline: "Hello Java is held at level three by its image CVEs, fixed for real, and promoted with no waivers or overrides.",
    summary:
      "DevSecOps on a real Java service with real scans. Hello Java 1.6.0 is healthy in integration but held at level three of the seven levels of DevOps: Grype finds 26 critical and 112 high CVEs, so the security gate and the Grafana CVE gate both say no. One pull request fixes it (Spring Boot 4.2, Tomcat 11.0.30, patched Alpine packages, GnuPG and SQLite gone), 1.7.0 scans clean, and it is promoted to test after the AI crew is asked about the hop. No waivers and no overrides.",
    points: [
      "Grype evidence in Grafana against a written policy: no critical, no high, at most 20 minor",
      "The release held at level three, Pack, by the image-scan checkpoint",
      "The findings by package: Tomcat, Jackson and Spring, then OpenSSL and BusyBox",
      "Two independent gates block the hop: the security gate and the Grafana gate",
      "The fix: Spring Boot 4.2, Tomcat pinned, Alpine patched, GnuPG and SQLite removed",
      "0 critical, 0 high: GO, then promote to test with the AI crew in CoPilot",
    ],
    duration: "5:06",
    uploadDate: "2026-12-08",
    topics: ["gates", "case-study"],
    captions: true,
    chapters: [
      { t: "0:00", title: "DevSecOps: 26 critical CVEs to zero" },
      { t: "0:24", title: "The evidence: Grype in Grafana" },
      { t: "0:49", title: "Held at level three: Pack" },
      { t: "1:19", title: "Security & compliance: the findings" },
      { t: "1:45", title: "Promotion blocked, with reasons" },
      { t: "2:08", title: "The fix: one pull request" },
      { t: "2:42", title: "Grype: GO" },
      { t: "3:01", title: "QA: 26 of 26 tests pass" },
      { t: "3:18", title: "Past level three" },
      { t: "3:33", title: "Promote to test, with the AI crew" },
      { t: "4:46", title: "Wrap-up" },
    ],
    keywords: ["devsecops","cve","grype","spectoncr","container image scan","spring boot 4","spring boot 3.5","tomcat","jackson","openssl","alpine","sqlite","security gate","security policy","grafana","seven levels","copilot","ai crew","java","hello java"],
  },
  {
    slug: "qa-gate-unit-tests-fail",
    youtubeId: "MgNDgkuWYyI",
    title: "When unit tests fail, nothing ships: a QA gate with Grafana and Ring Promoter",
    tagline: "One broken unit test reaches integration. Ring Promoter refuses to move it until the code is fixed.",
    summary:
      "A QA gate that can't be skipped. A small API change in Hello Java (a field renamed from message to greeting) compiles and deploys to integration, because the image build skips the tests. CI's evidence run catches it: 25 passed, 1 failed. Grafana turns NO-GO, and Ring Promoter holds the release with the reason on the button. Version 1.7.2 restores the contract, the gate opens by itself and the release goes to test. The hop into acceptance is then refused for a different reason, an exhausted error budget.",
    points: [
      "26 unit tests and 89% coverage, from Maven and JaCoCo into Grafana",
      "The gate's checks: unit tests, pass rate, coverage, SAST, secrets and image scans",
      "A breaking API change that compiles and deploys anyway",
      "CI publishes the red run before it fails, so Grafana sees it",
      "Ring Promoter holds the release, names the failing check, and audits any override",
      "The fix goes green and is promoted; acceptance's error budget says no",
    ],
    duration: "6:02",
    uploadDate: "2026-12-08",
    topics: ["gates"],
    captions: true,
    chapters: [
      { t: "0:00", title: "QA gates: when unit tests fail, nothing moves" },
      { t: "0:25", title: "Green: 26 tests, 89% coverage" },
      { t: "0:46", title: "The QA gate reads every check" },
      { t: "1:14", title: "A small change" },
      { t: "1:42", title: "CI: one test fails" },
      { t: "2:10", title: "Grafana: NO-GO" },
      { t: "2:30", title: "Ring Promoter holds it" },
      { t: "3:04", title: "The whole belt stops" },
      { t: "3:29", title: "The fix: 1.7.2" },
      { t: "3:47", title: "Green again" },
      { t: "4:08", title: "Every check: GO" },
      { t: "4:28", title: "Promote to test" },
      { t: "5:05", title: "Acceptance: the error budget says no" },
      { t: "5:40", title: "Wrap-up" },
    ],
    keywords: ["qa gates","unit tests","failing test","junit","maven","jacoco","coverage","pass rate","grafana","pushgateway","prometheus","no-go","override","audit","api contract","error budget","slo","java","hello java"],
  },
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

// Videos shown on a blog post's page, by post slug (blog/posts/<slug>.json).
// The first one is the post's video version and gets a player; the rest are
// listed as related videos. Every slug must be in `videos` above.
export const postVideos: Record<string, string[]> = {
  "seven-levels-of-devops": [
    "seven-levels-of-devops", // the same seven levels, on a live app
    "undo-a-bad-release", // level 3: rollback
    "leaked-secret-stops-the-release", // level 5: secret scanning as a gate
    "devsecops-26-critical-cves-to-zero", // level 5: image CVEs
    "grafana-go-no-go-gates", // level 6: reliability data decides the release
    "ai-crew-safe-to-ship", // level 7: AI inside the controls
  ],
};
