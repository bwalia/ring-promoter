import Foundation

/// One app's outcome in `POST /api/promote/batch`.
struct BatchPromoteResult: Codable, Hashable, Sendable, Identifiable {
    let app: String
    let jobID: String?
    let error: String?

    var id: String { app }

    enum CodingKeys: String, CodingKey {
        case app, error
        case jobID = "job_id"
    }
}

/// `POST /api/promote/batch` — a group promotion the server has accepted.
struct BatchPromoteResponse: Codable, Hashable, Sendable {
    let fromRing: String
    let toRing: String
    let started: Int
    let results: [BatchPromoteResult]
    /// Set for an ordered promotion; follow it with `rollout(id:)`.
    let rolloutID: String?
    let rollout: Rollout?

    enum CodingKeys: String, CodingKey {
        case started, results, rollout
        case fromRing = "from_ring"
        case toRing = "to_ring"
        case rolloutID = "rollout_id"
    }
}

/// A suggested order: each step waits for the one before it.
struct PromotionOrder: Codable, Hashable, Sendable {
    let stages: [[String]]
    /// "topology" (dependency map) or "ai" (model, checked against the map).
    let source: String
    let summary: String?
    let reasons: [String: String]?
}

/// `POST /api/promote/plan`
struct PromotionPlan: Codable, Hashable, Sendable {
    let order: PromotionOrder
    let aiAvailable: Bool
    let aiError: String?

    enum CodingKeys: String, CodingKey {
        case order
        case aiAvailable = "ai_available"
        case aiError = "ai_error"
    }
}

/// `GET /api/promote/rollouts/{id}` — an ordered group promotion's progress.
struct Rollout: Codable, Hashable, Sendable, Identifiable {
    struct AppStep: Codable, Hashable, Sendable, Identifiable {
        let app: String
        let status: String
        let jobID: String?
        let error: String?
        var id: String { app }

        enum CodingKeys: String, CodingKey {
            case app, status, error
            case jobID = "job_id"
        }
    }

    struct Stage: Codable, Hashable, Sendable {
        let status: String
        let apps: [AppStep]
    }

    let id: String
    let fromRing: String
    let toRing: String
    /// running | success | failed
    let status: String
    let stages: [Stage]

    var isRunning: Bool { status == "running" }

    enum CodingKeys: String, CodingKey {
        case id, status, stages
        case fromRing = "from_ring"
        case toRing = "to_ring"
    }
}
