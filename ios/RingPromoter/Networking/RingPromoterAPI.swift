import Foundation

/// The Ring Promoter REST API, as the app uses it.
///
/// Protocol-based so previews, unit tests and demo mode run against
/// `FixtureClient` with no network at all.
///
/// Every mutating call here takes the **async** path (`?async=1`): the server
/// answers 202 with a job id and the app polls for progress. A phone on a flaky
/// network must never hold a long synchronous request open.
protocol RingPromoterAPI: Sendable {
    // MARK: Unauthenticated

    /// `GET /healthz`. Used to tell "wrong URL" apart from "wrong token" during
    /// onboarding.
    func checkHealth() async throws(APIError)

    /// `GET /version` — build metadata for Settings.
    func serverVersion() async throws(APIError) -> ServerVersion

    // MARK: Reads

    func apps() async throws(APIError) -> AppsResponse
    func rings(app: String) async throws(APIError) -> [RingStatus]
    func history(app: String) async throws(APIError) -> [HistoryEntry]
    func versions(app: String) async throws(APIError) -> VersionsResponse
    func job(app: String, id: String) async throws(APIError) -> Job
    /// `GET /api/jobs` — the newest job per app, shared by all operators.
    func recentJobs() async throws(APIError) -> [Job]

    // MARK: Actions (always async on the wire)

    /// `POST /api/apps/{app}/seed?async=1`
    func seed(
        app: String, ring: String, version: String, crCode: String?, password: String?
    ) async throws(APIError) -> String

    /// `POST /api/apps/{app}/promote?async=1`
    func promote(
        app: String, fromRing: String, crCode: String?, password: String?
    ) async throws(APIError) -> String

    /// `POST /api/apps/{app}/rollback?async=1`. Never carries a password —
    /// the server exempts rollback so incident response is not gated.
    func rollback(app: String, ring: String) async throws(APIError) -> String

    /// `PUT /api/apps/{app}/rings/{ring}/auto-promote`
    func setAutoPromote(
        app: String, ring: String, enabled: Bool, password: String?
    ) async throws(APIError)

    // MARK: Gates

    func maintenance(app: String) async throws(APIError) -> MaintenanceStatus
    func openMaintenanceWindow(
        app: String, window: NewMaintenanceWindow
    ) async throws(APIError) -> MaintenanceWindow
    func closeMaintenanceWindow(app: String, id: String) async throws(APIError)

    func signoffs(app: String) async throws(APIError) -> [Signoff]
    func recordSignoff(app: String, signoff: NewSignoff) async throws(APIError) -> Signoff

    // MARK: Groups

    /// `POST /api/promote/batch` — promote several apps from one ring with a
    /// single production password. With `stages` the promotion is ordered:
    /// each step starts only after the one before it deployed healthily.
    func batchPromote(
        apps: [String], stages: [[String]]?, fromRing: String, crCode: String?, password: String?
    ) async throws(APIError) -> BatchPromoteResponse

    /// `POST /api/promote/plan` — the suggested order (dependency map, or AI).
    func promotionPlan(apps: [String], fromRing: String, ai: Bool) async throws(APIError) -> PromotionPlan

    /// `GET /api/promote/rollouts/{id}`
    func rollout(id: String) async throws(APIError) -> Rollout

    func groups() async throws(APIError) -> [AppGroup]
    func createGroup(name: String, apps: [String]) async throws(APIError) -> AppGroup
    func updateGroup(id: String, name: String, apps: [String]) async throws(APIError) -> AppGroup
    func deleteGroup(id: String) async throws(APIError)

    // MARK: AI diagnosis

    /// `POST /api/apps/{app}/jobs/{id}/diagnose`. Returns immediately; the
    /// answer arrives on the polled job.
    func diagnoseJob(app: String, id: String) async throws(APIError) -> DiagnosisResponse
    func diagnoseHistoryEntry(app: String, id: Int64) async throws(APIError) -> DiagnosisResponse
    func historyDiagnosis(app: String, id: Int64) async throws(APIError) -> DiagnosisResponse

    // MARK: Test kits

    /// Where to test a ring's current version, plus its AI test plan.
    /// The readiness scorecard for every promotion this application can make.
    /// See `ControlsView`.
    func controls(app: String) async throws(APIError) -> ControlsView

    /// Scan posture per ring, and the policy it is judged against.
    /// See `AppSecurity`.
    func security(app: String) async throws(APIError) -> AppSecurity

    func testKit(app: String, ring: String) async throws(APIError) -> TestKit
    /// Ask the AI what to test. Runs server-side: a `.running` status means
    /// poll `testKit` until it resolves. `refresh` regenerates a stored plan.
    func planTestKit(app: String, ring: String, refresh: Bool) async throws(APIError) -> TestKit

    // MARK: Seven levels, observability and the AI crew

    /// `GET /api/apps/{app}/devops` — the seven levels and their checkpoints.
    func devops(app: String) async throws(APIError) -> DevOpsView
    /// `GET /api/apps/{app}/observability` — prober stats and error budgets.
    func observability(app: String) async throws(APIError) -> ObservabilityView
    /// `GET /api/apps/{app}/copilot` — flight mode, crew, reviews, blockers.
    func copilot(app: String) async throws(APIError) -> CopilotView
    /// `PUT /api/apps/{app}/flight-mode`. AutoPilot needs the production
    /// password when production is protected.
    func setFlightMode(app: String, mode: FlightMode, password: String?) async throws(APIError)
    /// `POST /api/apps/{app}/copilot/review` — ask the crew about one hop now.
    func crewReview(app: String, ring: String, version: String) async throws(APIError) -> CrewReview
    /// `POST /api/apps/{app}/blockers/{id}/fix` — returns at once; the fix
    /// arrives on the polled `copilot` view.
    func requestFix(app: String, blockerID: String) async throws(APIError)

    /// Seed / promote past the AI crew's no-go (CoPilot only). The reason is
    /// required and lands in the audit log.
    func seed(
        app: String, ring: String, version: String, crCode: String?, password: String?,
        aiOverrideReason: String?
    ) async throws(APIError) -> String
    func promote(
        app: String, fromRing: String, crCode: String?, password: String?,
        aiOverrideReason: String?
    ) async throws(APIError) -> String
}

/// Defaults behave like a server from before these endpoints existed: a 404,
/// which the screens treat as "this control plane does not do that". Real and
/// demo clients override them; test doubles need not.
extension RingPromoterAPI {
    func devops(app: String) async throws(APIError) -> DevOpsView { throw .notFound("not supported") }
    func observability(app: String) async throws(APIError) -> ObservabilityView { throw .notFound("not supported") }
    func copilot(app: String) async throws(APIError) -> CopilotView { throw .notFound("not supported") }
    func setFlightMode(app: String, mode: FlightMode, password: String?) async throws(APIError) {
        throw .notFound("not supported")
    }
    func crewReview(app: String, ring: String, version: String) async throws(APIError) -> CrewReview {
        throw .notFound("not supported")
    }
    func requestFix(app: String, blockerID: String) async throws(APIError) { throw .notFound("not supported") }

    func batchPromote(
        apps: [String], stages: [[String]]?, fromRing: String, crCode: String?, password: String?
    ) async throws(APIError) -> BatchPromoteResponse {
        throw .notFound("This control plane can't promote a group in one go yet.")
    }
    func promotionPlan(apps: [String], fromRing: String, ai: Bool) async throws(APIError) -> PromotionPlan {
        throw .notFound("not supported")
    }
    func rollout(id: String) async throws(APIError) -> Rollout { throw .notFound("not supported") }

    func seed(
        app: String, ring: String, version: String, crCode: String?, password: String?,
        aiOverrideReason: String?
    ) async throws(APIError) -> String {
        try await seed(app: app, ring: ring, version: version, crCode: crCode, password: password)
    }

    func promote(
        app: String, fromRing: String, crCode: String?, password: String?,
        aiOverrideReason: String?
    ) async throws(APIError) -> String {
        try await promote(app: app, fromRing: fromRing, crCode: crCode, password: password)
    }
}
