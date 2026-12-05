import Foundation

/// Demo-mode data for the seven levels, observability and the AI crew.
///
/// Derived from the demo world's rings and history, so it moves when a demo
/// seed or promotion moves a version. Deterministic per app: screenshots and
/// App Store review see the same thing every launch. No model is called in
/// demo mode — the crew's words here are canned.
enum DemoDevOps {
    static let crew: [CrewAgent] = [
        CrewAgent(name: "release-captain", role: "Release captain", provider: "demo", levels: ["git", "cicd", "kubernetes"]),
        CrewAgent(name: "appsec-sentinel", role: "AppSec reviewer", provider: "demo", levels: ["cicd", "docker"]),
        CrewAgent(name: "sre-watch", role: "SRE", provider: "demo", levels: ["metrics", "error-budget"]),
        CrewAgent(name: "code-fixer", role: "AI code fixer", provider: "demo", levels: [], fixer: true),
    ]

    static func devops(app: String, title: String, rings: [RingStatus]) -> DevOpsView {
        let deployed = rings.filter { $0.configured && !$0.isEmpty }
        let allHealthy = !deployed.isEmpty && deployed.allSatisfy(\.healthy)
        let k8s = allHealthy ? "done" : (deployed.isEmpty ? "missing" : "partial")
        let levels = [
            DevOpsLevel(
                n: 1, id: "git", name: "Git", verb: "Save", problem: "Code lives on one laptop",
                status: "done",
                evidence: [DevOpsEvidence(label: "Source repository", ok: true, detail: "versions are git tags")]
            ),
            DevOpsLevel(
                n: 2, id: "cicd", name: "CI/CD", verb: "Test", problem: "Manual builds and deploys",
                status: "done",
                evidence: [DevOpsEvidence(label: "Release pipeline", ok: true, detail: "builds on every tag")],
                checkpoints: [
                    DevOpsCheckpoint(id: "sast", label: "Static analysis", kind: "sast", status: "pass", enforced: true),
                    DevOpsCheckpoint(id: "secrets", label: "Secrets", kind: "secrets", status: "pass", enforced: true),
                ]
            ),
            DevOpsLevel(
                n: 3, id: "docker", name: "Docker", verb: "Pack", problem: "Works on my machine",
                status: "done",
                evidence: [DevOpsEvidence(label: "Container image", ok: true, detail: "multi-arch, signed")],
                checkpoints: [
                    DevOpsCheckpoint(id: "sca", label: "Dependency scan", kind: "sca", status: "pass", enforced: true),
                    DevOpsCheckpoint(id: "container", label: "Image scan", kind: "container", status: "pass", enforced: false),
                ]
            ),
            DevOpsLevel(
                n: 4, id: "terraform", name: "Terraform", verb: "Build", problem: "Click-ops infrastructure",
                status: "partial",
                evidence: [DevOpsEvidence(label: "Infrastructure as code", ok: false, detail: "no iac: block yet")],
                next: "Add an iac: block pointing at the Terraform that builds these rings."
            ),
            DevOpsLevel(
                n: 5, id: "kubernetes", name: "Kubernetes", verb: "Run", problem: "Servers fall over",
                status: k8s,
                evidence: [DevOpsEvidence(
                    label: "Rings deployed", ok: allHealthy,
                    detail: "\(deployed.count) of \(rings.filter(\.configured).count) rings run a version"
                )]
            ),
            DevOpsLevel(
                n: 6, id: "metrics", name: "Metrics", verb: "Watch", problem: "Users find outages first",
                status: "done",
                evidence: [DevOpsEvidence(label: "Ring prober", ok: true, detail: "every ring checked every 30s")]
            ),
            DevOpsLevel(
                n: 7, id: "error-budget", name: "Error budgets", verb: "Budget", problem: "Speed vs stability fights",
                status: "done",
                checkpoints: [DevOpsCheckpoint(
                    id: "error_budget", label: "Error budget", kind: "error_budget", status: "pass",
                    detail: "71% left", enforced: true
                )]
            ),
        ]
        let done = levels.filter { $0.status == "done" }.count
        let reached = levels.prefix { $0.status == "done" }.count
        return DevOpsView(app: app, title: title, score: done * 100 / levels.count, reached: reached, levels: levels)
    }

    static func observability(app: String, rings: [RingStatus], now: Date) -> ObservabilityView {
        let seed = app.unicodeScalars.reduce(0) { $0 &+ Int($1.value) }
        let views = rings.filter(\.configured).enumerated().map { index, ring in
            let base = 40 + (seed + index * 17) % 60
            let series = (0..<60).map { i in
                let wobble = ((seed &* 31 &+ i &* 7 &+ index) % 23) - 11
                return ProbeSample(
                    at: now.addingTimeInterval(Double(i - 60) * 30),
                    up: ring.healthy || i < 52,
                    latencyMs: max(5, base + wobble)
                )
            }
            let latencies = series.map(\.latencyMs).sorted()
            let ups = series.filter(\.up).count
            let isLast = index == rings.filter(\.configured).count - 1
            if ring.isEmpty {
                // Nothing deployed, nothing to probe.
                return RingObservability(
                    ring: ring.ring, configured: true, watched: false,
                    stats: .empty, series: [], budget: nil
                )
            }
            return RingObservability(
                ring: ring.ring, configured: true, watched: true,
                stats: ProbeStats(
                    samples: series.count, uptime: Double(ups) * 100 / Double(series.count),
                    up: ring.healthy, lastError: ring.healthy ? "" : "health check: 503",
                    p50Ms: latencies[latencies.count / 2], p95Ms: latencies[latencies.count * 95 / 100],
                    lastMs: series.last?.latencyMs ?? 0, baselineMs: Double(base),
                    incidents: ring.healthy ? 0 : 1
                ),
                series: series,
                budget: isLast
                    ? ErrorBudget(
                        target: 99.9, remainingRatio: 0.71, availability: 99.97, burnRate: 0.4,
                        exhausted: false, status: "healthy"
                    )
                    : nil
            )
        }
        let prod = rings.filter(\.configured).last?.ring.name
        return ObservabilityView(
            app: app, enabled: true, intervalSeconds: 30,
            slo: SLOSummary(target: 99.9, windowSeconds: 30 * 86_400, rings: prod.map { [$0] } ?? [], enforce: true),
            rings: views
        )
    }

    static func review(ring: String, version: String, mode: FlightMode, guarded: Bool, now: Date) -> CrewReview {
        let verdicts = [
            AgentVerdict(
                agent: "release-captain", role: "Release captain", provider: "demo", verdict: .go, confidence: 0.86,
                reasoning: "\(version) is healthy in the ring before \(ring), with no failed deploys of it in the last day. The change is small.",
                durationMs: 2_100
            ),
            AgentVerdict(
                agent: "appsec-sentinel", role: "AppSec reviewer", provider: "demo",
                verdict: guarded ? .check : .go, confidence: 0.74,
                reasoning: guarded
                    ? "Every required scan passed, but one medium dependency finding is older than 30 days. Fine to ship; schedule the upgrade."
                    : "All scans pass for \(version).",
                fixes: guarded ? ["Upgrade the flagged dependency in the next release"] : [],
                durationMs: 3_400
            ),
            AgentVerdict(
                agent: "sre-watch", role: "SRE", provider: "demo", verdict: .go, confidence: 0.9,
                reasoning: "Latency is at baseline, no spikes, and 71% of the error budget is left.",
                durationMs: 1_800
            ),
        ]
        let verdict: CrewVerdict = verdicts.contains { $0.verdict == .check } ? .check : .go
        return CrewReview(
            ring: ring, version: version, mode: mode.rawValue, verdict: verdict,
            summary: verdict == .go ? "go from the whole crew" : "a human should look: appsec-sentinel",
            verdicts: verdicts, at: now
        )
    }

    static let fixedBlocker = BlockerFix(
        status: "done", agent: "code-fixer",
        rootCause: "The rollout reports ready before the app has loaded its config, so the first health check after a deploy fails.",
        fix: "1. Add a readinessProbe on /healthz\n2. Have /healthz return 503 until config is loaded\n3. Keep minReadySeconds at 10",
        patch: """
        +        readinessProbe:
        +          httpGet: { path: /healthz, port: 8080 }
        +          periodSeconds: 5
        +        minReadySeconds: 10
        """,
        prevention: "Treat a missing readinessProbe as a lint failure in CI.",
        checkpoint: "Add a manifest lint step that fails when a Deployment has no readinessProbe."
    )

    static func blockers(app: String, history: [HistoryEntry], fixes: [String: BlockerFix]) -> [Blocker] {
        let failures = history.filter { $0.app == app && $0.result != "success" }
        guard let latest = failures.first else {
            return [Blocker(
                id: "demo-\(app)-health", category: "health",
                signature: "health check failed after rollout", example: "promote failed health check",
                count: 2, rings: ["test"], lastSeen: .now.addingTimeInterval(-86_400), resolved: true,
                fix: fixes["demo-\(app)-health"]
            )]
        }
        let id = "demo-\(app)-\(latest.id)"
        return [Blocker(
            id: id, category: "health", signature: "health check failed after rollout",
            example: latest.message, count: failures.count, rings: Array(Set(failures.map(\.ring))).sorted(),
            lastSeen: latest.createdAt, resolved: false, fix: fixes[id]
        )]
    }

    static let delivery = DeliveryMetrics(
        ring: "prod", deploysPerWeek: 6.5, leadTimeHours: 20, changeFailureRate: 0.08, mttrMinutes: 14, tier: "high"
    )
}
