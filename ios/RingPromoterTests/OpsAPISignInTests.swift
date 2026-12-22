import Foundation
import Testing

@testable import RingPromoter

@Suite("Login with OpsAPI")
struct OpsAPISignInTests {
    private let base = URL(string: "https://rp.example.com")!

    @Test("The challenge is the PKCE S256 of the verifier (RFC 7636, appendix B)")
    func challenge() {
        let proof = OpsAPISignIn.Proof(verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
        #expect(proof.challenge == "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
    }

    @Test("Every attempt has its own verifier")
    func freshVerifier() {
        let proof = OpsAPISignIn.Proof()
        #expect(proof.verifier.count == 43)
        #expect(proof != OpsAPISignIn.Proof())
    }

    @Test("The sheet opens /auth/start, never carrying the verifier")
    func startURL() {
        let proof = OpsAPISignIn.Proof(verifier: "secret")
        let first = OpsAPISignIn.startURL(for: base, proof: proof, chooseAccount: false)
        #expect(
            first.absoluteString
                == "https://rp.example.com/auth/start?code_challenge=\(proof.challenge)"
        )
        #expect(!first.absoluteString.contains("secret"))
        let retry = OpsAPISignIn.startURL(for: base, proof: proof, chooseAccount: true)
        #expect(retry.query()?.contains("prompt=login") == true)
    }

    @Test("The code is read from the callback")
    func callbackCode() throws {
        let url = try #require(URL(string: "ringpromoter://auth?code=abc.def-_1"))
        #expect(try OpsAPISignIn.code(from: url) == "abc.def-_1")
    }

    @Test("A refused sign-in says why", arguments: ["denied", "rejected", "unreachable", "expired"])
    func callbackError(reason: String) throws {
        let url = try #require(URL(string: "ringpromoter://auth?error=\(reason)"))
        #expect(throws: OpsAPISignIn.Failure.failed(OpsAPISignIn.message(for: reason))) {
            try OpsAPISignIn.code(from: url)
        }
        #expect(OpsAPISignIn.message(for: reason) != OpsAPISignIn.message(for: "unknown"))
    }

    @Test("The sign-in callback is not a deep link")
    @MainActor
    func callbackIsNotADeepLink() throws {
        let router = Router()
        router.open(try #require(URL(string: "ringpromoter://auth?code=abc")))
        #expect(router.overviewPath.isEmpty)
    }
}
