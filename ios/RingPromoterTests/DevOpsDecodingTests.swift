import Foundation
import Testing

@testable import RingPromoter

/// The seven levels, observability and the AI crew, decoded from responses
/// captured from a real server (copilot mode, a local model as the crew).
@Suite("Seven levels, observability and AI crew decoding")
struct DevOpsDecodingTests {

    @Test("devops: seven levels with their checkpoints")
    func devops() throws {
        let view = try FixtureLoader.decode(DevOpsView.self, from: FixtureLoader.Name.devops)
        #expect(view.app == "checkout")
        #expect(view.levels.map(\.n) == [1, 2, 3, 4, 5, 6, 7])
        #expect(view.levels.map(\.id) == ["git", "cicd", "docker", "terraform", "kubernetes", "metrics", "error-budget"])
        #expect(view.score == 57)
        #expect(view.reached == 1)
        let budget = try #require(view.levels.last?.checkpoints.first)
        #expect(budget.kind == "error_budget" && budget.status == "pass" && budget.enforced)
        // An enforced checkpoint with no scan holds the belt at level 1.
        #expect(view.levels[0].isHeld)
        #expect(view.parcelStop == 1)
        #expect(view.holds.contains { $0.id == "secrets" })
        // Advisory checkpoints never hold.
        #expect(!view.holds.contains { $0.id == "container" })
    }

    @Test("observability: probe stats per ring and the prod error budget")
    func observability() throws {
        let obs = try FixtureLoader.decode(ObservabilityView.self, from: FixtureLoader.Name.observability)
        #expect(obs.enabled)
        #expect(obs.intervalSeconds == 3)
        let slo = try #require(obs.slo)
        #expect(slo.target == 99.9 && slo.windowSeconds == 30 * 86_400 && slo.enforce)
        #expect(obs.rings.map(\.ring.name) == ["int", "test", "acc", "prod"])
        #expect(obs.rings.allSatisfy { $0.watched && $0.stats.samples > 0 && !$0.series.isEmpty })
        let acc = try #require(obs.rings.first { $0.ring.name == "acc" })
        #expect(!acc.stats.up)
        #expect(acc.budget == nil)
        let prod = try #require(obs.rings.last?.budget)
        #expect(prod.target == 99.9)
        #expect(["healthy", "warning", "exhausted"].contains(prod.status))
    }

    @Test("copilot: mode, crew, reviews, learned blockers and the fixer's answer")
    func copilot() throws {
        let view = try FixtureLoader.decode(CopilotView.self, from: FixtureLoader.Name.copilot)
        #expect(view.mode == .copilot)
        #expect(view.modeSource == "config")
        #expect(view.crew.map(\.name) == ["release-captain", "appsec-sentinel", "sre-watch", "code-fixer"])
        #expect(view.crew.last?.fixer == true)
        #expect(view.learning)

        let review = try #require(view.review(ring: "test", version: "v1.4.0"))
        #expect(review.verdict == .check)
        #expect(review.verdicts.count == 3)
        #expect(review.verdicts.allSatisfy { !$0.reasoning.isEmpty && $0.durationMs > 0 })
        #expect(view.review(ring: "prod", version: "v1.4.0") == nil)

        let blocker = try #require(view.blockers.first)
        #expect(blocker.category == "security")
        let fix = try #require(blocker.fix)
        #expect(fix.status == "done")
        #expect(!fix.rootCause.isEmpty && !fix.fix.isEmpty)

        let delivery = try #require(view.delivery)
        #expect(delivery.ring == "prod")
        #expect(delivery.leadTimeHours == -1)
        #expect(delivery.tier == "low")
    }

    @Test("an empty object decodes with safe defaults (older or partial server)")
    func tolerant() throws {
        let decoder = JSONCoding.makeDecoder()
        let empty = Data("{}".utf8)
        let copilot = try decoder.decode(CopilotView.self, from: empty)
        #expect(copilot.mode == .pilot && copilot.crew.isEmpty)
        let devops = try decoder.decode(DevOpsView.self, from: empty)
        #expect(devops.levels.isEmpty && devops.parcelStop == nil)
        let obs = try decoder.decode(ObservabilityView.self, from: empty)
        #expect(!obs.enabled && obs.slo == nil)
        let unknown = try decoder.decode(CrewReview.self, from: Data(#"{"verdict":"maybe"}"#.utf8))
        #expect(unknown.verdict == .unknown)
    }

    @Test("demo mode serves the whole DevOps surface")
    func demo() async throws {
        let demo = DemoClient()
        let app = try await demo.apps().apps[0]
        let devops = try await demo.devops(app: app)
        #expect(devops.levels.count == 7)
        let obs = try await demo.observability(app: app)
        #expect(obs.enabled && !obs.rings.isEmpty)
        var copilot = try await demo.copilot(app: app)
        #expect(copilot.mode == .copilot && !copilot.crew.isEmpty)

        let review = try await demo.crewReview(app: app, ring: "test", version: "1.0")
        #expect(review.verdicts.count == 3)
        copilot = try await demo.copilot(app: app)
        #expect(copilot.review(ring: "test", version: "1.0") != nil)

        await #expect(throws: APIError.self) {
            try await demo.setFlightMode(app: app, mode: .autopilot, password: "wrong")
        }
        try await demo.setFlightMode(app: app, mode: .autopilot, password: DemoClient.productionPassword)
        #expect(try await demo.copilot(app: app).mode == .autopilot)
    }
}
