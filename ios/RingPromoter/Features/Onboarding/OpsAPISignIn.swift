import AuthenticationServices
import CryptoKit
import Foundation
import SwiftUI

/// "Login with OpsAPI": signs a person in on the system's sign-in sheet and
/// ends with a session the app sends as an ordinary bearer token.
///
/// 1. The sheet opens the server's `/auth/start`, which goes to OpsAPI's own
///    sign-in page. The app never sees a password.
/// 2. The server checks who signed in and returns a one-minute code on
///    `ringpromoter://auth`.
/// 3. The app swaps the code for a session at `POST /auth/token`.
///
/// The code is useless without the random verifier made in step 1 (PKCE), so
/// another app that managed to see the callback could do nothing with it.
enum OpsAPISignIn {
    static let callbackScheme = "ringpromoter"

    enum Failure: Error, Equatable {
        /// The operator closed the sheet. Not worth an error message.
        case cancelled
        case failed(String)
    }

    /// One attempt's PKCE pair.
    struct Proof: Equatable, Sendable {
        let verifier: String

        init(verifier: String) { self.verifier = verifier }

        /// 256 random bits from the system generator.
        init() {
            let key = SymmetricKey(size: .bits256)
            verifier = key.withUnsafeBytes { OpsAPISignIn.base64URL(Data($0)) }
        }

        var challenge: String {
            OpsAPISignIn.base64URL(Data(SHA256.hash(data: Data(verifier.utf8))))
        }
    }

    // MARK: - Flow

    /// Whether this server offers the login. False for a server that predates
    /// it, has it switched off, or cannot be reached: the token field is the
    /// answer to all three.
    static func isOffered(by baseURL: URL) async -> Bool {
        struct Answer: Decodable {
            let loginEnabled: Bool
            enum CodingKeys: String, CodingKey { case loginEnabled = "login_enabled" }
        }
        let session = RingPromoterClient.makeSession(timeout: 8)
        guard let (data, response) = try? await session.data(
            from: baseURL.appending(path: "auth/session")
        ),
            (response as? HTTPURLResponse)?.statusCode == 200,
            let answer = try? JSONDecoder().decode(Answer.self, from: data)
        else { return false }
        return answer.loginEnabled
    }

    /// Runs the whole sign-in and returns the session token.
    ///
    /// `chooseAccount` makes OpsAPI ask again instead of reusing whoever is
    /// signed in, which is the only way out after "not allowed".
    @MainActor
    static func signIn(
        to baseURL: URL, chooseAccount: Bool, using browser: WebAuthenticationSession
    ) async throws(Failure) -> String {
        let proof = Proof()
        let callback: URL
        do {
            callback = try await browser.authenticate(
                using: startURL(for: baseURL, proof: proof, chooseAccount: chooseAccount),
                callbackURLScheme: callbackScheme
            )
        } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
            throw .cancelled
        } catch {
            throw .failed("The sign-in page could not be opened. \(error.localizedDescription)")
        }
        return try await redeem(code: code(from: callback), proof: proof, at: baseURL)
    }

    private static func redeem(
        code: String, proof: Proof, at baseURL: URL
    ) async throws(Failure) -> String {
        struct Answer: Decodable { let token: String }
        var request = URLRequest(url: baseURL.appending(path: "auth/token"))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try? JSONEncoder().encode(
            ["code": code, "code_verifier": proof.verifier]
        )
        do {
            let (data, response) = try await RingPromoterClient.makeSession(timeout: 12)
                .data(for: request)
            if (response as? HTTPURLResponse)?.statusCode == 200,
               let answer = try? JSONDecoder().decode(Answer.self, from: data) {
                return answer.token
            }
        } catch {
            throw .failed("Signed in, but the server stopped answering. Try again.")
        }
        throw .failed(message(for: "expired"))
    }

    // MARK: - Pieces, separate so they can be tested

    static func startURL(for baseURL: URL, proof: Proof, chooseAccount: Bool) -> URL {
        var items = [URLQueryItem(name: "code_challenge", value: proof.challenge)]
        if chooseAccount { items.append(URLQueryItem(name: "prompt", value: "login")) }
        return baseURL.appending(path: "auth/start").appending(queryItems: items)
    }

    /// The code in `ringpromoter://auth?code=…`, or the reason there is none.
    static func code(from callback: URL) throws(Failure) -> String {
        let items = URLComponents(url: callback, resolvingAgainstBaseURL: false)?.queryItems ?? []
        if let code = items.first(where: { $0.name == "code" })?.value, !code.isEmpty {
            return code
        }
        throw .failed(message(for: items.first { $0.name == "error" }?.value ?? ""))
    }

    /// Wording for the reasons in the server's `internal/opsauth`.
    static func message(for reason: String) -> String {
        switch reason {
        case "expired":
            "That sign-in expired. Please sign in again."
        case "rejected":
            "OpsAPI did not accept that sign-in. Please sign in again."
        case "unreachable":
            "The server could not reach OpsAPI to confirm your sign-in. Please try again."
        case "denied":
            "That OpsAPI account is not allowed to use this Ring Promoter. "
                + "Sign in with another account, or ask for access."
        default:
            "Sign-in failed. Please try again."
        }
    }

    fileprivate static func base64URL(_ data: Data) -> String {
        data.base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }
}

/// The login button, with its own progress. Reports a session token, or a
/// message to show; closing the sheet reports nothing.
struct OpsAPILoginButton: View {
    let baseURL: URL
    let onToken: @MainActor (String) async -> Void
    let onFailure: @MainActor (String) -> Void

    @Environment(\.webAuthenticationSession) private var browser
    @State private var isSigningIn = false
    @State private var hasFailed = false

    var body: some View {
        Button {
            Task { await signIn() }
        } label: {
            HStack {
                Label("Login with OpsAPI", systemImage: "person.badge.key")
                if isSigningIn {
                    Spacer()
                    ProgressView()
                }
            }
        }
        .disabled(isSigningIn)
    }

    private func signIn() async {
        isSigningIn = true
        defer { isSigningIn = false }
        do {
            let token = try await OpsAPISignIn.signIn(
                to: baseURL, chooseAccount: hasFailed, using: browser
            )
            hasFailed = false
            await onToken(token)
        } catch OpsAPISignIn.Failure.failed(let message) {
            hasFailed = true
            onFailure(message)
        } catch {
            // Cancelled: the operator knows.
        }
    }
}
