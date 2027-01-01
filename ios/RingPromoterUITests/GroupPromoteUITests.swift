import XCTest

/// Group promotion against a REAL Ring Promoter server (not demo mode).
///
/// Skipped unless the runner is given a local server:
///
///     TEST_RUNNER_RP_LIVE_URL=http://127.0.0.1:8384 \
///     TEST_RUNNER_RP_LIVE_TOKEN=<local token> \
///     TEST_RUNNER_RP_LIVE_PROD=<local prod password> \
///     xcodebuild test -only-testing:RingPromoterUITests/GroupPromoteUITests …
///
/// The server must hold a group "Shop platform" whose apps sit in acc (see
/// the PR description for the fixture). The test promotes it to prod once
/// with a typed password it asks the app to remember, re-seeds acc over the
/// API, then promotes again using only the saved password + confirmation.
@MainActor
final class GroupPromoteUITests: XCTestCase {
    private var app: XCUIApplication!
    private var env: [String: String] { ProcessInfo.processInfo.environment }

    override func setUpWithError() throws {
        continueAfterFailure = false
        guard env["RP_LIVE_URL"] != nil, env["RP_LIVE_TOKEN"] != nil, env["RP_LIVE_PROD"] != nil
        else { throw XCTSkip("no live server configured") }
        app = XCUIApplication()
        app.launchArguments = ["-rp.demoMode", "NO", "-rp.lockOnOpen", "NO"]
    }

    func testPromoteAGroupInOrderWithOnePasswordThenWithTheSavedOne() throws {
        app.launch()
        connect()
        openGroup("Shop platform")

        // First run: type the password once for the whole group, remember it.
        app.buttons["group-promote"].firstMatch.tap()
        XCTAssertTrue(app.navigationBars["Promote Shop platform"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.switches["group-promote-ordered"].exists)
        let pw = app.secureTextFields["Production password"]
        scrollTo(pw)
        pw.tap()
        app.typeText(env["RP_LIVE_PROD"]!)
        let remember = app.switches["Remember on this device"]
        scrollTo(remember)
        // Tap the knob itself: a tap on the row's label does not flip it.
        // On iOS 17+ the Form row wraps the real UISwitch as a child element.
        let knob = remember.switches.firstMatch
        (knob.exists ? knob : remember).tap()
        if remember.value as? String != "1" {
            remember.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
        }
        XCTAssertEqual(remember.value as? String, "1", "remember must be on")
        shot("10-group-promote-pick")
        app.buttons["group-promote-continue"].tap()

        XCTAssertTrue(app.navigationBars["Confirm"].waitForExistence(timeout: 5))
        shot("11-group-promote-confirm")
        app.buttons["group-promote-submit"].tap()
        allowFaceIDOnce()
        XCTAssertTrue(app.staticTexts["All 3 steps are on prod."].waitForExistence(timeout: 60))
        shot("12-group-promote-done")
        app.navigationBars.buttons["Done"].firstMatch.tap()

        // New version into acc for every app, so prod can be promoted again.
        try reseed(version: "v2.5.0")
        sleep(7) // the group page refreshes every 5 s

        // Second run: no password to type — the saved one is used after the
        // device check, leaving only the final confirmation.
        app.buttons["group-promote"].firstMatch.tap()
        XCTAssertTrue(app.navigationBars["Promote Shop platform"].waitForExistence(timeout: 10))
        let saved = app.staticTexts["Saved on this device"]
        scrollTo(saved)
        XCTAssertTrue(saved.exists, "the password from the first run is remembered")
        XCTAssertFalse(app.secureTextFields["Production password"].exists)
        shot("13-group-promote-saved-password")
        app.buttons["group-promote-continue"].tap()
        XCTAssertTrue(app.navigationBars["Confirm"].waitForExistence(timeout: 5))
        app.buttons["group-promote-submit"].tap()
        XCTAssertTrue(app.staticTexts["All 3 steps are on prod."].waitForExistence(timeout: 60))
        shot("14-group-promote-done-again")
        app.navigationBars.buttons["Done"].firstMatch.tap()
    }

    // MARK: - Helpers

    /// The simulator asks once whether the app may use Face ID; the match
    /// itself comes from the runner (`notifyutil … pearl.match`).
    private func allowFaceIDOnce() {
        let springboard = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        let allow = springboard.alerts.buttons["Allow"]
        if allow.waitForExistence(timeout: 5) { allow.tap() }
    }

    private func connect() {
        let connect = app.buttons.matching(identifier: "Connect to a cluster")
        XCTAssertTrue(connect.firstMatch.waitForExistence(timeout: 10))
        // The onboarding screen renders the button twice (one copy is off
        // screen); tap the one that can actually be hit.
        let hittable = (0..<connect.count).map { connect.element(boundBy: $0) }.first { $0.isHittable }
        (hittable ?? connect.firstMatch).tap()
        let url = app.textFields.matching(NSPredicate(format: "placeholderValue BEGINSWITH 'https://'")).firstMatch
        XCTAssertTrue(url.waitForExistence(timeout: 5))
        url.tap()
        app.typeText(env["RP_LIVE_URL"]!)
        let token = app.secureTextFields.matching(NSPredicate(format: "placeholderValue CONTAINS 'token'")).firstMatch
        if !token.waitForExistence(timeout: 3) { app.buttons["Use an API token instead"].firstMatch.tap() }
        token.tap()
        app.typeText(env["RP_LIVE_TOKEN"]!)
        app.navigationBars.buttons["Connect"].firstMatch.tap()
    }

    private func openGroup(_ name: String) {
        let header = app.buttons[name].firstMatch
        for _ in 0..<6 where !(header.exists && header.isHittable) { app.swipeUp() }
        XCTAssertTrue(header.waitForExistence(timeout: 15))
        header.tap()
        XCTAssertTrue(app.buttons["group-promote"].waitForExistence(timeout: 15))
    }

    private func scrollTo(_ element: XCUIElement) {
        for _ in 0..<8 where !(element.exists && element.isHittable) { app.swipeUp() }
    }

    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
        if let dir = env["SCREENSHOT_DIR"] {
            try? XCUIScreen.main.screenshot().pngRepresentation
                .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }

    /// Puts `version` into acc for every app of the group, over the API.
    private func reseed(version: String) throws {
        let base = env["RP_LIVE_URL"]!
        let apps = ["shop-db-migrate", "shop-cache", "shop-api", "shop-web", "shop-worker", "shop-docs"]
        for app in apps {
            for (path, body) in [
                ("seed", #"{"ring":"int","version":"\#(version)"}"#),
                ("promote", #"{"from_ring":"int"}"#),
                ("promote", #"{"from_ring":"test"}"#),
            ] {
                var req = URLRequest(url: URL(string: "\(base)/api/apps/\(app)/\(path)")!)
                req.httpMethod = "POST"
                req.setValue("Bearer \(env["RP_LIVE_TOKEN"]!)", forHTTPHeaderField: "Authorization")
                req.httpBody = Data(body.utf8)
                let done = expectation(description: "\(app) \(path)")
                var status = 0
                URLSession.shared.dataTask(with: req) { _, res, _ in
                    status = (res as? HTTPURLResponse)?.statusCode ?? 0
                    done.fulfill()
                }.resume()
                wait(for: [done], timeout: 30)
                XCTAssertEqual(status, 200, "\(app) \(path)")
            }
        }
    }
}
