import Foundation
import Testing

@testable import RingPromoter

/// The group-promotion payloads, exactly as the Go server writes them
/// (`internal/api/batch_promote.go`, `rollout.go`).
@Suite("Group promotion decoding")
struct GroupPromotionDecodingTests {
    private let decoder = JSONCoding.makeDecoder()

    @Test func orderedBatchResponseCarriesTheRollout() throws {
        let json = #"""
        {"from_ring":"acc","to_ring":"prod","started":2,"rollout_id":"ro_1",
         "results":[{"app":"db"},{"app":"docs"},{"app":"api"}],
         "rollout":{"id":"ro_1","from_ring":"acc","to_ring":"prod","status":"running",
           "started_at":"2027-01-01T12:00:00Z",
           "stages":[{"status":"running","apps":[{"app":"db","status":"running","job_id":"j1"},
                                                  {"app":"docs","status":"running","job_id":"j2"}]},
                     {"status":"waiting","apps":[{"app":"api","status":"waiting"}]}]}}
        """#
        let res = try decoder.decode(BatchPromoteResponse.self, from: Data(json.utf8))
        #expect(res.rolloutID == "ro_1")
        #expect(res.rollout?.stages.count == 2)
        #expect(res.rollout?.stages[0].apps[1].jobID == "j2")
        #expect(res.rollout?.isRunning == true)
    }

    @Test func unorderedBatchReportsPerAppErrors() throws {
        let json = #"""
        {"from_ring":"acc","to_ring":"prod","started":1,
         "results":[{"app":"web","job_id":"j9"},{"app":"ghost","error":"application not found","status":404}]}
        """#
        let res = try decoder.decode(BatchPromoteResponse.self, from: Data(json.utf8))
        #expect(res.rolloutID == nil)
        #expect(res.results[0].jobID == "j9")
        #expect(res.results[1].error == "application not found")
    }

    @Test func planFromTheAIWithAFallbackNote() throws {
        let json = #"""
        {"ai_available":true,"ai_error":"The AI's order was not used: invalid promotion order",
         "order":{"stages":[["db"],["api"],["web"]],"source":"topology",
                  "summary":"3 steps from the dependency map","reasons":{"api":"after db (depends on)"}}}
        """#
        let plan = try decoder.decode(PromotionPlan.self, from: Data(json.utf8))
        #expect(plan.aiAvailable)
        #expect(plan.aiError != nil)
        #expect(plan.order.stages == [["db"], ["api"], ["web"]])
        #expect(plan.order.reasons?["api"] == "after db (depends on)")
    }
}
