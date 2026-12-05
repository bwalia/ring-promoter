import Foundation

// The seven levels of DevOps, observability and the AI crew — mirrors
// `internal/promoter/devops.go`, `copilot.go` and `internal/observe`.
//
// Every field is decoded with a default. These endpoints are newer than the
// rest of the API, and a server one release behind (or a field added later)
// must leave the screen drawable rather than fail the whole decode.

private extension KeyedDecodingContainer {
    func value<T: Decodable>(_ key: Key, _ fallback: T) -> T {
        (try? decodeIfPresent(T.self, forKey: key)) ?? fallback
    }
}

// MARK: - Seven levels

/// `GET /api/apps/{app}/devops`
struct DevOpsView: Decodable, Hashable, Sendable {
    let app: String
    let title: String
    /// 0...100
    let score: Int
    /// The highest level with every level below it done.
    let reached: Int
    let levels: [DevOpsLevel]

    enum CodingKeys: String, CodingKey { case app, title, score, reached, levels }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        app = c.value(.app, "")
        title = c.value(.title, "")
        score = c.value(.score, 0)
        reached = c.value(.reached, 0)
        levels = c.value(.levels, [])
    }

    init(app: String, title: String, score: Int, reached: Int, levels: [DevOpsLevel]) {
        self.app = app
        self.title = title
        self.score = score
        self.reached = reached
        self.levels = levels
    }

    /// Enforced checkpoints that are not passing — what holds the belt.
    var holds: [DevOpsCheckpoint] {
        levels.flatMap(\.checkpoints).filter { $0.enforced && $0.status != "pass" && $0.status != "off" }
    }

    /// Where the newest version waits: the first level with a failing enforced
    /// checkpoint, else the first level not yet done. `nil` = all clear.
    var parcelStop: Int? {
        if let held = levels.first(where: { $0.isHeld }) { return held.n }
        return levels.first { $0.status != "done" }?.n
    }
}

struct DevOpsLevel: Decodable, Hashable, Sendable, Identifiable {
    let n: Int
    let id: String
    let name: String
    /// Save, Test, Pack, Build, Run, Watch, Budget.
    let verb: String
    let problem: String
    /// done | partial | missing
    let status: String
    let evidence: [DevOpsEvidence]
    let checkpoints: [DevOpsCheckpoint]
    let next: String

    enum CodingKeys: String, CodingKey {
        case n, id, name, verb, problem, status, evidence, checkpoints, next
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        n = c.value(.n, 0)
        id = c.value(.id, "")
        name = c.value(.name, "")
        verb = c.value(.verb, "")
        problem = c.value(.problem, "")
        status = c.value(.status, "missing")
        evidence = c.value(.evidence, [])
        checkpoints = c.value(.checkpoints, [])
        next = c.value(.next, "")
    }

    init(
        n: Int, id: String, name: String, verb: String, problem: String, status: String,
        evidence: [DevOpsEvidence] = [], checkpoints: [DevOpsCheckpoint] = [], next: String = ""
    ) {
        self.n = n
        self.id = id
        self.name = name
        self.verb = verb
        self.problem = problem
        self.status = status
        self.evidence = evidence
        self.checkpoints = checkpoints
        self.next = next
    }

    var isHeld: Bool {
        checkpoints.contains { $0.enforced && ($0.status == "fail" || $0.status == "missing" || $0.status == "stale") }
    }
}

struct DevOpsEvidence: Decodable, Hashable, Sendable {
    let label: String
    let ok: Bool
    let detail: String
    let url: String

    enum CodingKeys: String, CodingKey { case label, ok, detail, url }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        label = c.value(.label, "")
        ok = c.value(.ok, false)
        detail = c.value(.detail, "")
        url = c.value(.url, "")
    }

    init(label: String, ok: Bool, detail: String = "", url: String = "") {
        self.label = label
        self.ok = ok
        self.detail = detail
        self.url = url
    }
}

struct DevOpsCheckpoint: Decodable, Hashable, Sendable, Identifiable {
    let id: String
    let label: String
    /// A scan kind (sast, sca, …) or "error_budget".
    let kind: String
    /// pass | fail | missing | stale | off
    let status: String
    let detail: String
    let enforced: Bool

    enum CodingKeys: String, CodingKey { case id, label, kind, status, detail, enforced }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        label = c.value(.label, "")
        kind = c.value(.kind, "")
        status = c.value(.status, "off")
        detail = c.value(.detail, "")
        enforced = c.value(.enforced, false)
    }

    init(id: String, label: String, kind: String, status: String, detail: String = "", enforced: Bool) {
        self.id = id
        self.label = label
        self.kind = kind
        self.status = status
        self.detail = detail
        self.enforced = enforced
    }
}

// MARK: - Observability

/// `GET /api/apps/{app}/observability`
struct ObservabilityView: Decodable, Hashable, Sendable {
    let app: String
    let enabled: Bool
    let intervalSeconds: Int
    let slo: SLOSummary?
    let rings: [RingObservability]

    enum CodingKeys: String, CodingKey {
        case app, enabled, slo, rings
        case intervalSeconds = "interval_seconds"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        app = c.value(.app, "")
        enabled = c.value(.enabled, false)
        intervalSeconds = c.value(.intervalSeconds, 0)
        slo = try? c.decodeIfPresent(SLOSummary.self, forKey: .slo)
        rings = c.value(.rings, [])
    }

    init(app: String, enabled: Bool, intervalSeconds: Int, slo: SLOSummary?, rings: [RingObservability]) {
        self.app = app
        self.enabled = enabled
        self.intervalSeconds = intervalSeconds
        self.slo = slo
        self.rings = rings
    }

    static let empty = ObservabilityView(app: "", enabled: false, intervalSeconds: 0, slo: nil, rings: [])
}

struct SLOSummary: Decodable, Hashable, Sendable {
    /// e.g. 99.9
    let target: Double
    let windowSeconds: Int
    let rings: [String]
    let enforce: Bool

    enum CodingKeys: String, CodingKey {
        case target, rings, enforce
        case windowSeconds = "window_seconds"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        target = c.value(.target, 0)
        windowSeconds = c.value(.windowSeconds, 0)
        rings = c.value(.rings, [])
        enforce = c.value(.enforce, false)
    }

    init(target: Double, windowSeconds: Int, rings: [String], enforce: Bool) {
        self.target = target
        self.windowSeconds = windowSeconds
        self.rings = rings
        self.enforce = enforce
    }
}

struct RingObservability: Decodable, Hashable, Sendable, Identifiable {
    let ring: Ring
    let configured: Bool
    /// Has a health URL the prober checks.
    let watched: Bool
    let stats: ProbeStats
    let series: [ProbeSample]
    let budget: ErrorBudget?

    var id: String { ring.name }

    enum CodingKeys: String, CodingKey { case ring, configured, watched, stats, series, budget }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ring = try c.decode(Ring.self, forKey: .ring)
        configured = c.value(.configured, false)
        watched = c.value(.watched, false)
        stats = c.value(.stats, ProbeStats.empty)
        series = c.value(.series, [])
        budget = try? c.decodeIfPresent(ErrorBudget.self, forKey: .budget)
    }

    init(ring: Ring, configured: Bool, watched: Bool, stats: ProbeStats, series: [ProbeSample], budget: ErrorBudget?) {
        self.ring = ring
        self.configured = configured
        self.watched = watched
        self.stats = stats
        self.series = series
        self.budget = budget
    }
}

struct ProbeSample: Decodable, Hashable, Sendable {
    let at: Date
    let up: Bool
    let latencyMs: Int

    enum CodingKeys: String, CodingKey {
        case at, up
        case latencyMs = "latency_ms"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        at = c.value(.at, Date.distantPast)
        up = c.value(.up, false)
        latencyMs = c.value(.latencyMs, 0)
    }

    init(at: Date, up: Bool, latencyMs: Int) {
        self.at = at
        self.up = up
        self.latencyMs = latencyMs
    }
}

struct ProbeStats: Decodable, Hashable, Sendable {
    let samples: Int
    /// 0...100, or -1 with no samples.
    let uptime: Double
    let up: Bool
    let lastError: String
    let p50Ms: Int
    let p95Ms: Int
    let lastMs: Int
    let baselineMs: Double
    let spike: Bool
    let incidents: Int

    enum CodingKeys: String, CodingKey {
        case samples, uptime, up, spike, incidents
        case lastError = "last_error"
        case p50Ms = "p50_ms"
        case p95Ms = "p95_ms"
        case lastMs = "last_ms"
        case baselineMs = "baseline_ms"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        samples = c.value(.samples, 0)
        uptime = c.value(.uptime, -1)
        up = c.value(.up, false)
        lastError = c.value(.lastError, "")
        p50Ms = c.value(.p50Ms, 0)
        p95Ms = c.value(.p95Ms, 0)
        lastMs = c.value(.lastMs, 0)
        baselineMs = c.value(.baselineMs, 0)
        spike = c.value(.spike, false)
        incidents = c.value(.incidents, 0)
    }

    init(
        samples: Int, uptime: Double, up: Bool, lastError: String = "", p50Ms: Int, p95Ms: Int,
        lastMs: Int, baselineMs: Double, spike: Bool = false, incidents: Int = 0
    ) {
        self.samples = samples
        self.uptime = uptime
        self.up = up
        self.lastError = lastError
        self.p50Ms = p50Ms
        self.p95Ms = p95Ms
        self.lastMs = lastMs
        self.baselineMs = baselineMs
        self.spike = spike
        self.incidents = incidents
    }

    static let empty = ProbeStats(samples: 0, uptime: -1, up: false, p50Ms: 0, p95Ms: 0, lastMs: 0, baselineMs: 0)
}

struct ErrorBudget: Decodable, Hashable, Sendable {
    let target: Double
    /// 1 − consumed/allowed, in [-1, 1]; ≤ 0 is exhausted.
    let remainingRatio: Double
    /// 0...100, or -1 with no samples.
    let availability: Double
    let burnRate: Double
    let exhausted: Bool
    /// healthy | warning | exhausted
    let status: String

    enum CodingKeys: String, CodingKey {
        case target, availability, exhausted, status
        case remainingRatio = "remaining_ratio"
        case burnRate = "burn_rate"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        target = c.value(.target, 0)
        remainingRatio = c.value(.remainingRatio, 1)
        availability = c.value(.availability, -1)
        burnRate = c.value(.burnRate, 0)
        exhausted = c.value(.exhausted, false)
        status = c.value(.status, "healthy")
    }

    init(target: Double, remainingRatio: Double, availability: Double, burnRate: Double, exhausted: Bool, status: String) {
        self.target = target
        self.remainingRatio = remainingRatio
        self.availability = availability
        self.burnRate = burnRate
        self.exhausted = exhausted
        self.status = status
    }
}

// MARK: - AI crew

enum FlightMode: String, Codable, Hashable, Sendable, CaseIterable, Identifiable {
    case pilot, copilot, autopilot

    var id: String { rawValue }

    var title: String {
        switch self {
        case .pilot: "Pilot"
        case .copilot: "CoPilot"
        case .autopilot: "AutoPilot"
        }
    }

    var summary: String {
        switch self {
        case .pilot: "The crew advises. You decide every hop."
        case .copilot: "A crew no-go blocks unless you override it with a reason."
        case .autopilot: "Healthy landings carry on by themselves, up to the ring before production. A no-go has no override."
        }
    }

    var systemImage: String {
        switch self {
        case .pilot: "person"
        case .copilot: "person.2"
        case .autopilot: "airplane"
        }
    }
}

/// `GET /api/apps/{app}/copilot`
struct CopilotView: Decodable, Hashable, Sendable {
    let app: String
    let mode: FlightMode
    /// config | runtime | default
    let modeSource: String
    let crew: [CrewAgent]
    let learning: Bool
    let blockers: [Blocker]
    let delivery: DeliveryMetrics?
    let reviews: [CrewReview]

    enum CodingKeys: String, CodingKey {
        case app, mode, crew, learning, blockers, delivery, reviews
        case modeSource = "mode_source"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        app = c.value(.app, "")
        mode = FlightMode(rawValue: c.value(.mode, "pilot")) ?? .pilot
        modeSource = c.value(.modeSource, "")
        crew = c.value(.crew, [])
        learning = c.value(.learning, false)
        blockers = c.value(.blockers, [])
        delivery = try? c.decodeIfPresent(DeliveryMetrics.self, forKey: .delivery)
        reviews = c.value(.reviews, [])
    }

    init(
        app: String, mode: FlightMode, modeSource: String, crew: [CrewAgent], learning: Bool,
        blockers: [Blocker], delivery: DeliveryMetrics?, reviews: [CrewReview]
    ) {
        self.app = app
        self.mode = mode
        self.modeSource = modeSource
        self.crew = crew
        self.learning = learning
        self.blockers = blockers
        self.delivery = delivery
        self.reviews = reviews
    }

    static let empty = CopilotView(
        app: "", mode: .pilot, modeSource: "", crew: [], learning: false,
        blockers: [], delivery: nil, reviews: []
    )

    /// The crew's review of one exact hop, if it has one.
    func review(ring: String, version: String) -> CrewReview? {
        reviews.first { $0.ring == ring && $0.version == version }
    }
}

struct CrewAgent: Decodable, Hashable, Sendable, Identifiable {
    let name: String
    let role: String
    let provider: String
    let model: String
    let levels: [String]
    let fixer: Bool
    let advisory: Bool

    var id: String { name }

    enum CodingKeys: String, CodingKey { case name, role, provider, model, levels, fixer, advisory }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.value(.name, "")
        role = c.value(.role, "")
        provider = c.value(.provider, "")
        model = c.value(.model, "")
        levels = c.value(.levels, [])
        fixer = c.value(.fixer, false)
        advisory = c.value(.advisory, false)
    }

    init(name: String, role: String, provider: String, model: String = "", levels: [String], fixer: Bool = false, advisory: Bool = false) {
        self.name = name
        self.role = role
        self.provider = provider
        self.model = model
        self.levels = levels
        self.fixer = fixer
        self.advisory = advisory
    }
}

/// go | check | no_go | unknown
enum CrewVerdict: String, Hashable, Sendable {
    case go, check, noGo = "no_go", unknown

    init(raw: String) { self = CrewVerdict(rawValue: raw) ?? .unknown }

    var label: String {
        switch self {
        case .go: "GO"
        case .check: "CHECK"
        case .noGo: "NO-GO"
        case .unknown: "UNKNOWN"
        }
    }
}

struct CrewReview: Decodable, Hashable, Sendable, Identifiable {
    let ring: String
    let version: String
    let mode: String
    let verdict: CrewVerdict
    let summary: String
    let verdicts: [AgentVerdict]
    let at: Date

    var id: String { "\(ring)@\(version)" }

    enum CodingKeys: String, CodingKey { case ring, version, mode, verdict, summary, verdicts, at }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ring = c.value(.ring, "")
        version = c.value(.version, "")
        mode = c.value(.mode, "")
        verdict = CrewVerdict(raw: c.value(.verdict, "unknown"))
        summary = c.value(.summary, "")
        verdicts = c.value(.verdicts, [])
        at = c.value(.at, Date.distantPast)
    }

    init(ring: String, version: String, mode: String, verdict: CrewVerdict, summary: String, verdicts: [AgentVerdict], at: Date) {
        self.ring = ring
        self.version = version
        self.mode = mode
        self.verdict = verdict
        self.summary = summary
        self.verdicts = verdicts
        self.at = at
    }

    /// The server trusts a review for ten minutes before asking again.
    func isFresh(now: Date = .now) -> Bool { now.timeIntervalSince(at) < 600 }
}

struct AgentVerdict: Decodable, Hashable, Sendable, Identifiable {
    let agent: String
    let role: String
    let provider: String
    let verdict: CrewVerdict
    let confidence: Double
    let reasoning: String
    let blockers: [String]
    let fixes: [String]
    let error: String
    let durationMs: Int

    var id: String { agent }

    enum CodingKeys: String, CodingKey {
        case agent, role, provider, verdict, confidence, reasoning, blockers, fixes, error
        case durationMs = "duration_ms"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agent = c.value(.agent, "")
        role = c.value(.role, "")
        provider = c.value(.provider, "")
        verdict = CrewVerdict(raw: c.value(.verdict, "unknown"))
        confidence = c.value(.confidence, 0)
        reasoning = c.value(.reasoning, "")
        blockers = c.value(.blockers, [])
        fixes = c.value(.fixes, [])
        error = c.value(.error, "")
        durationMs = c.value(.durationMs, 0)
    }

    init(
        agent: String, role: String, provider: String, verdict: CrewVerdict, confidence: Double,
        reasoning: String, blockers: [String] = [], fixes: [String] = [], error: String = "", durationMs: Int = 0
    ) {
        self.agent = agent
        self.role = role
        self.provider = provider
        self.verdict = verdict
        self.confidence = confidence
        self.reasoning = reasoning
        self.blockers = blockers
        self.fixes = fixes
        self.error = error
        self.durationMs = durationMs
    }
}

/// A recurring problem the crew learned from history and checkpoint refusals.
struct Blocker: Decodable, Hashable, Sendable, Identifiable {
    let id: String
    let category: String
    let signature: String
    let example: String
    let count: Int
    let rings: [String]
    let lastSeen: Date
    let resolved: Bool
    let fix: BlockerFix?

    enum CodingKeys: String, CodingKey {
        case id, category, signature, example, count, rings, resolved, fix
        case lastSeen = "last_seen"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        category = c.value(.category, "")
        signature = c.value(.signature, "")
        example = c.value(.example, "")
        count = c.value(.count, 0)
        rings = c.value(.rings, [])
        lastSeen = c.value(.lastSeen, Date.distantPast)
        resolved = c.value(.resolved, false)
        fix = try? c.decodeIfPresent(BlockerFix.self, forKey: .fix)
    }

    init(
        id: String, category: String, signature: String, example: String, count: Int,
        rings: [String], lastSeen: Date, resolved: Bool, fix: BlockerFix?
    ) {
        self.id = id
        self.category = category
        self.signature = signature
        self.example = example
        self.count = count
        self.rings = rings
        self.lastSeen = lastSeen
        self.resolved = resolved
        self.fix = fix
    }
}

struct BlockerFix: Decodable, Hashable, Sendable {
    /// running | done | failed
    let status: String
    let agent: String
    let rootCause: String
    let fix: String
    let patch: String
    let prevention: String
    let checkpoint: String
    let error: String

    enum CodingKeys: String, CodingKey {
        case status, agent, fix, patch, prevention, checkpoint, error
        case rootCause = "root_cause"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        status = c.value(.status, "")
        agent = c.value(.agent, "")
        rootCause = c.value(.rootCause, "")
        fix = c.value(.fix, "")
        patch = c.value(.patch, "")
        prevention = c.value(.prevention, "")
        checkpoint = c.value(.checkpoint, "")
        error = c.value(.error, "")
    }

    init(
        status: String, agent: String = "", rootCause: String = "", fix: String = "", patch: String = "",
        prevention: String = "", checkpoint: String = "", error: String = ""
    ) {
        self.status = status
        self.agent = agent
        self.rootCause = rootCause
        self.fix = fix
        self.patch = patch
        self.prevention = prevention
        self.checkpoint = checkpoint
        self.error = error
    }

    var isRunning: Bool { status == "running" }
}

/// DORA-style delivery metrics for the production ring.
struct DeliveryMetrics: Decodable, Hashable, Sendable {
    let ring: String
    let deploysPerWeek: Double
    /// -1 = unknown
    let leadTimeHours: Double
    /// 0...1
    let changeFailureRate: Double
    /// -1 = no failures to recover from
    let mttrMinutes: Double
    /// elite | high | medium | low
    let tier: String

    enum CodingKeys: String, CodingKey {
        case ring, tier
        case deploysPerWeek = "deploys_per_week"
        case leadTimeHours = "lead_time_hours"
        case changeFailureRate = "change_failure_rate"
        case mttrMinutes = "mttr_minutes"
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ring = c.value(.ring, "")
        deploysPerWeek = c.value(.deploysPerWeek, 0)
        leadTimeHours = c.value(.leadTimeHours, -1)
        changeFailureRate = c.value(.changeFailureRate, 0)
        mttrMinutes = c.value(.mttrMinutes, -1)
        tier = c.value(.tier, "")
    }

    init(ring: String, deploysPerWeek: Double, leadTimeHours: Double, changeFailureRate: Double, mttrMinutes: Double, tier: String) {
        self.ring = ring
        self.deploysPerWeek = deploysPerWeek
        self.leadTimeHours = leadTimeHours
        self.changeFailureRate = changeFailureRate
        self.mttrMinutes = mttrMinutes
        self.tier = tier
    }
}
