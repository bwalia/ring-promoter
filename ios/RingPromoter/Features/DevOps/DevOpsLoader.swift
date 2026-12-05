import SwiftUI

/// Loads the seven levels, observability and the AI crew for one app.
///
/// Separate from `AppDetailStore` like `SecurityLoader`: a server from before
/// these endpoints answers 404, which leaves the views silent rather than
/// failing the rings. Each endpoint is fetched sequentially — no `async let`
/// on an `@Observable` store (see `AppDetailStore.performRefresh`).
@MainActor
@Observable
final class DevOpsLoader {
    private(set) var devops: DevOpsView?
    private(set) var observability: ObservabilityView?
    private(set) var copilot: CopilotView?
    private(set) var isLoading = false
    private(set) var reviewing: String?
    private(set) var actionError: APIError?

    let app: String
    private let session: AppSession

    init(app: String, session: AppSession) {
        self.app = app
        self.session = session
    }

    var prodProtected: Bool { session.prodProtected }
    var crewActive: Bool { (copilot?.crew.isEmpty == false) && copilot?.mode != .pilot }

    func refresh() async {
        isLoading = true
        defer { isLoading = false }
        let api = session.api
        devops = await quiet { () async throws(APIError) in try await api.devops(app: self.app) } ?? devops
        observability = await quiet { () async throws(APIError) in try await api.observability(app: self.app) } ?? observability
        copilot = await quiet { () async throws(APIError) in try await api.copilot(app: self.app) } ?? copilot
    }

    func refreshCopilot() async {
        let api = session.api
        copilot = await quiet { () async throws(APIError) in try await api.copilot(app: self.app) } ?? copilot
    }

    /// Polls while a fixer is running, so its answer appears without a pull.
    func pollWhileFixing() async {
        while !Task.isCancelled {
            let running = copilot?.blockers.contains { $0.fix?.isRunning == true } ?? false
            try? await Task.sleep(for: .seconds(running ? 3 : 30))
            guard !Task.isCancelled else { return }
            await refreshCopilot()
        }
    }

    func setFlightMode(_ mode: FlightMode, password: String?) async throws(APIError) {
        try await session.api.setFlightMode(app: app, mode: mode, password: password)
        await refreshCopilot()
    }

    @discardableResult
    func askCrew(ring: String, version: String) async -> CrewReview? {
        reviewing = "\(ring)@\(version)"
        defer { reviewing = nil }
        do throws(APIError) {
            let review = try await session.api.crewReview(app: app, ring: ring, version: version)
            actionError = nil
            await refreshCopilot()
            return review
        } catch {
            actionError = error
            return nil
        }
    }

    func requestFix(_ blocker: Blocker) async {
        do throws(APIError) {
            try await session.api.requestFix(app: app, blockerID: blocker.id)
            actionError = nil
            Haptics.actionStarted()
        } catch {
            actionError = error
        }
        await refreshCopilot()
    }

    /// A 404 means "this server does not do that": not an error to show.
    private func quiet<T>(_ call: () async throws(APIError) -> T) async -> T? {
        do throws(APIError) {
            return try await call()
        } catch {
            if case .notFound = error { return nil }
            session.note(error)
            return nil
        }
    }
}
