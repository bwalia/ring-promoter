import XCTest

/// The paths an operator actually walks:
/// connect → view an app → promote through the gates → watch the job → roll back.
///
/// Every test runs against demo mode, so nothing is deployed and no server is
/// needed. Demo mode enforces the same rules the backend does, which is what
/// makes these assertions meaningful rather than decorative.
///
/// Rings and their action buttons carry accessibility identifiers
/// (`ring-prod`, `promote-int`, `rollback-test`…), so the tests target one
/// specific ring rather than whichever button happened to come first.
final class CriticalPathUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() {
        continueAfterFailure = false
        app = XCUIApplication()
        app.launchArguments = [
            "-rp.demoMode", "YES",
            // Keep the biometric lock out of the way; it is covered separately.
            "-rp.lockOnOpen", "NO",
        ]
    }

    // MARK: - Connect

    func testDemoModeShowsTheOverviewWithTroubleFirst() {
        app.launch()

        XCTAssertTrue(
            app.staticTexts["Applications"].waitForExistence(timeout: 10),
            "the Overview should appear"
        )
        // The demo world has one genuinely unhealthy application, and it must be
        // pinned above the healthy ones.
        //
        // Matched case-insensitively on purpose. The header is
        // Label("Needs attention", …) and the list style uppercases it for
        // display only, so the accessibility label keeps the original case —
        // and which of the two XCUITest reports has changed between iOS
        // releases. Asserting either spelling literally passes on one runtime
        // and fails on the other; with continueAfterFailure = false that also
        // aborted the test before it could take the 01-overview screenshot the
        // App Store listing leads with.
        XCTAssertTrue(
            app.staticTexts
                .matching(NSPredicate(format: "label ==[c] %@", "Needs attention"))
                .firstMatch
                .exists,
            "the unhealthy application should sit under a Needs attention header"
        )
        XCTAssertTrue(app.staticTexts["Payments API"].exists)
        attachScreenshot(named: "01-overview")
    }

    func testOnboardingIsShownWhenNotConnected() {
        app.launchArguments = ["-rp.demoMode", "NO"]
        app.launch()

        XCTAssertTrue(
            app.buttons["Connect to a cluster"].waitForExistence(timeout: 10),
            "a fresh install should offer to connect"
        )
        XCTAssertTrue(app.buttons["Explore in demo mode"].exists)
        attachScreenshot(named: "00-onboarding")
    }

    // MARK: - App detail

    func testAppDetailShowsEveryRingAndItsGates() throws {
        app.launch()
        openApp(named: "Payments API")

        // Every ring in the pipeline is present, configured or not. The list is
        // lazy, so the later rings need scrolling into existence.
        for ring in ["int", "test", "acc", "prod"] {
            let row = app.buttons["ring-\(ring)"]
            if !row.exists { app.swipeUp() }
            XCTAssertTrue(
                row.waitForExistence(timeout: 5), "the \(ring) ring should be on screen"
            )
        }
        attachScreenshot(named: "02-app-detail")

        // The gates a ring carries are named on the ring's own screen.
        XCTAssertTrue(openRing("acc"))
        XCTAssertTrue(app.staticTexts["QA sign-off"].firstMatch.waitForExistence(timeout: 5))
        attachScreenshot(named: "02b-ring-detail")
    }

    func testTestKitOffersLinksAndAnAITestPlan() throws {
        app.launch()
        openApp(named: "Payments API")

        let test = app.buttons["test-kit-int"]
        XCTAssertTrue(test.waitForExistence(timeout: 10), "a deployed ring should offer Test")
        XCTAssertTrue(app.buttons["Open"].firstMatch.exists, "the web UI link should be one tap away")
        attachScreenshot(named: "14-ring-test-links")

        test.tap()
        XCTAssertTrue(app.staticTexts["Web UI"].waitForExistence(timeout: 10))
        let suggest = app.buttons["Suggest what to test"]
        XCTAssertTrue(suggest.waitForExistence(timeout: 5))
        suggest.tap()
        XCTAssertTrue(
            app.buttons["Install the TestFlight build and launch the app"].waitForExistence(timeout: 10),
            "the plan's checklist should appear"
        )
        attachScreenshot(named: "15-test-kit-plan")
    }

    func testUnhealthyRingIsCalledOutAtTheTop() {
        app.launch()
        openApp(named: "Payments API")

        XCTAssertTrue(
            app.staticTexts["unhealthy: status 503"].waitForExistence(timeout: 5),
            "an unhealthy ring should be called out above the pipeline"
        )
    }

    func testAnEmptyRingOffersNoPromotion() {
        app.launch()
        openApp(named: "Payments API")

        // `prod` holds nothing, so there is nothing to promote out of it — and
        // it is the last ring besides.
        XCTAssertTrue(openRing("prod"))
        let promoteFromProd = button("promote-prod")
        XCTAssertTrue(promoteFromProd.waitForExistence(timeout: 5))
        XCTAssertFalse(promoteFromProd.isEnabled, "an empty last ring must not offer Promote")
    }

    // MARK: - Promote through the gates

    func testPromoteSheetCollectsTheChangeRequestCode() throws {
        app.launch()
        openApp(named: "Payments API")

        // int → test is the one legal promotion on this app: int is healthy and
        // holds a version, while test is unhealthy.
        XCTAssertTrue(openRing("int"))
        let promote = button("promote-int")
        XCTAssertTrue(promote.waitForExistence(timeout: 5))
        XCTAssertTrue(promote.isEnabled)
        promote.tap()

        XCTAssertTrue(app.navigationBars["Promote"].waitForExistence(timeout: 5))
        attachScreenshot(named: "03-promote-sheet")
        app.buttons["action-cancel"].tap()
    }

    func testProductionPromotionRequiresPasswordAndTypedConfirmation() throws {
        app.launch()
        openApp(named: "Web Frontend")

        // acc → prod is the promotion that enters the protected last ring.
        XCTAssertTrue(openRing("acc"))
        let promote = button("promote-acc")
        XCTAssertTrue(promote.waitForExistence(timeout: 5))
        XCTAssertTrue(promote.isEnabled, "acc holds a healthy version in the demo world")
        promote.tap()

        XCTAssertTrue(app.navigationBars["Promote"].waitForExistence(timeout: 5))
        // The sheet must demand the production password AND a typed
        // confirmation before it will let anything through.
        XCTAssertTrue(app.secureTextFields["Production password"].exists)
        XCTAssertTrue(app.textFields["Type web-frontend to confirm"].exists)

        let submit = app.buttons["action-submit"]
        XCTAssertFalse(submit.isEnabled, "submit must stay disabled until both are supplied")

        // Supplying only the password is still not enough.
        app.secureTextFields["Production password"].tap()
        app.typeText("demo")
        XCTAssertFalse(submit.isEnabled, "the typed confirmation is required as well")

        attachScreenshot(named: "04-production-guard")
        app.buttons["action-cancel"].tap()
    }

    // MARK: - Watch a job

    func testSeedStartsAJobAndTheLiveViewFollowsItToATerminalState() throws {
        app.launch()
        openApp(named: "Web Frontend")

        XCTAssertTrue(openRing("int"))
        let seed = button("seed-int")
        XCTAssertTrue(seed.waitForExistence(timeout: 5))
        seed.tap()

        XCTAssertTrue(app.navigationBars["Seed a version"].waitForExistence(timeout: 5))
        let submit = app.buttons["action-submit"]
        XCTAssertTrue(submit.waitForExistence(timeout: 2))
        XCTAssertTrue(submit.isEnabled, "the sheet prefills the ring's current version")
        submit.tap()

        // The app should push the live job view without being asked.
        let outcome = app.descendants(matching: .any)["job-outcome"]
        XCTAssertTrue(
            outcome.waitForExistence(timeout: 15),
            "starting an action should open the live job view"
        )
        attachScreenshot(named: "05-job-running")

        // And it should reach a terminal state on its own, stated explicitly.
        XCTAssertTrue(
            waitFor(timeout: 40) {
                (outcome.value as? String)?.localizedCaseInsensitiveContains("Succeeded") == true
            },
            "the job should finish and say so explicitly"
        )
        attachScreenshot(named: "06-job-succeeded")
    }

    // MARK: - Roll back

    func testRollbackIsOfferedWithoutAnyGate() throws {
        app.launch()
        openApp(named: "Payments API")

        // The demo world's `test` ring was rolled back once already, so it has a
        // previous version to return to.
        XCTAssertTrue(openRing("test"))
        let rollback = button("rollback-test")
        XCTAssertTrue(rollback.waitForExistence(timeout: 5))
        XCTAssertTrue(rollback.isEnabled, "a ring with a previous version can roll back")
        rollback.tap()

        XCTAssertTrue(app.navigationBars["Roll back"].waitForExistence(timeout: 5))
        // Incident response is never gated: no password, no CR code, no typed
        // confirmation, and the button is live immediately.
        XCTAssertFalse(app.secureTextFields["Production password"].exists)
        XCTAssertFalse(app.textFields["Change-request code"].exists)
        XCTAssertTrue(app.buttons["action-submit"].isEnabled)
        attachScreenshot(named: "07-rollback-sheet")
        app.buttons["action-cancel"].tap()
    }

    // MARK: - The rest of the app

    func testActivityAndSettingsTabsLoad() {
        app.launch()
        XCTAssertTrue(app.staticTexts["Applications"].waitForExistence(timeout: 10))

        tapTab("Activity")
        XCTAssertTrue(app.navigationBars["Activity"].waitForExistence(timeout: 5))
        attachScreenshot(named: "08-activity")

        tapTab("Settings")
        XCTAssertTrue(app.navigationBars["Settings"].waitForExistence(timeout: 5))
        // Section headers were uppercased before iOS 26 and are not since, so
        // match either.
        let header = app.staticTexts
            .matching(NSPredicate(format: "label ==[c] %@", "Clusters")).firstMatch
        XCTAssertTrue(header.waitForExistence(timeout: 5))
        attachScreenshot(named: "09-settings")
    }

    func testRingsUniverseShowsTheFleetAndOpensAService() {
        app.launch()
        XCTAssertTrue(app.staticTexts["Applications"].waitForExistence(timeout: 10))

        tapTab("Radar")
        XCTAssertTrue(
            app.navigationBars["The Radar view"].waitForExistence(timeout: 5)
        )

        // Every demo application owns a tappable spoke (orbit) or lane (portrait).
        let planet = app.buttons["spoke-payments-api"]
        XCTAssertTrue(planet.waitForExistence(timeout: 10))
        planet.tap()

        // The detail card pins open with the way into the service.
        let open = app.buttons["Open service"]
        XCTAssertTrue(open.waitForExistence(timeout: 5))
        attachScreenshot(named: "11-rings-universe")

        open.tap()
        XCTAssertTrue(
            app.navigationBars["Payments API"].waitForExistence(timeout: 10),
            "opening a body should land on that service's pipeline"
        )
    }

    func testHistoryIsReachableFromAnApp() {
        app.launch()
        openApp(named: "Web Frontend")

        app.buttons["More"].tap()
        app.buttons["History"].tap()
        XCTAssertTrue(app.navigationBars["History"].waitForExistence(timeout: 5))
        attachScreenshot(named: "10-history")
    }

    func testDevOpsScreenShowsTheBeltBoardsAndCrew() {
        app.launch()
        openApp(named: "Payments API")
        XCTAssertTrue(
            app.staticTexts["L3 reached · 71% mature"].waitForExistence(timeout: 10),
            "the app screen should lead with the seven-levels belt"
        )
        attachScreenshot(named: "13-app-belt")

        app.buttons["More"].tap()
        app.buttons["DevOps & SRE"].tap()
        XCTAssertTrue(app.navigationBars["DevOps & SRE"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["board-departures"].firstMatch.waitForExistence(timeout: 5))
        attachScreenshot(named: "14-devops")

        app.swipeUp()
        XCTAssertTrue(app.segmentedControls["flight-mode"].waitForExistence(timeout: 5))
        attachScreenshot(named: "15-crew")
        app.swipeUp()
        attachScreenshot(named: "16-observability")
    }

    func testMaintenanceScreenShowsWindowState() {
        app.launch()
        openApp(named: "Payments API")

        app.buttons["More"].tap()
        app.buttons["Maintenance windows"].tap()
        XCTAssertTrue(app.navigationBars["Maintenance"].waitForExistence(timeout: 5))
        XCTAssertTrue(
            app.staticTexts["guarded-rings-header"].waitForExistence(timeout: 5),
            "the guarded rings and their window state should be listed"
        )
        attachScreenshot(named: "11-maintenance")
    }

    func testSearchFiltersTheOverview() {
        app.launch()
        XCTAssertTrue(app.staticTexts["Applications"].waitForExistence(timeout: 10))

        let field = app.searchFields["Search applications"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText("batch")

        XCTAssertTrue(app.staticTexts["batch-worker"].waitForExistence(timeout: 5))
        XCTAssertFalse(app.staticTexts["Payments API"].exists)
    }

    // MARK: - Helpers

    /// Find a button by identifier, scrolling the (lazy) list until it exists
    /// and is on screen.
    private func button(_ identifier: String, scrolls: Int = 6) -> XCUIElement {
        let element = app.buttons[identifier]
        for _ in 0..<scrolls {
            if element.exists, element.isHittable { return element }
            app.swipeUp()
        }
        return element
    }

    /// Open one ring's screen, where its actions live.
    @discardableResult
    private func openRing(_ name: String) -> Bool {
        let row = button("ring-\(name)")
        guard row.waitForExistence(timeout: 5) else { return false }
        row.tap()
        return true
    }

    /// Poll a condition until it holds or the timeout elapses.
    ///
    /// Used instead of `XCTNSPredicateExpectation`, which is not usable from a
    /// non-`Sendable` test case under Swift 6 strict concurrency.
    private func waitFor(timeout: TimeInterval, condition: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return true }
            _ = XCUIApplication().wait(for: .runningForeground, timeout: 0.4)
        }
        return condition()
    }

    private func openApp(named title: String) {
        let cell = app.buttons[title].firstMatch
        if cell.waitForExistence(timeout: 10) {
            cell.tap()
        } else {
            app.staticTexts[title].tap()
        }
        XCTAssertTrue(
            app.navigationBars[title].waitForExistence(timeout: 10),
            "the \(title) detail screen should open"
        )
    }

    /// Tap a tab by name, whichever way the platform presents the TabView.
    ///
    /// iPhone exposes a tab bar, so `app.tabBars.buttons[name]` works there.
    /// iPadOS 26 exposes no tab bar at all — `app.tabBars.count` is 0 — and
    /// surfaces the tabs as ordinary buttons instead. Querying only
    /// `app.tabBars` therefore passes on iPhone and fails on iPad, which is
    /// what stopped the iPad App Store screenshots being captured.
    private func tapTab(_ name: String) {
        let inTabBar = app.tabBars.buttons[name]
        let button = inTabBar.exists ? inTabBar : app.buttons[name].firstMatch
        XCTAssertTrue(
            button.waitForExistence(timeout: 10),
            "no \(name) tab in either presentation"
        )
        button.tap()
    }

    /// Attach for the test report, and — when `SCREENSHOT_DIR` is set — write a
    /// PNG there so the documented screenshot set can be regenerated.
    private func attachScreenshot(named name: String) {
        let screenshot = XCUIScreen.main.screenshot()
        let attachment = XCTAttachment(screenshot: screenshot)
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)

        guard let directory = ProcessInfo.processInfo.environment["SCREENSHOT_DIR"] else { return }
        let suffix = app.launchArguments.contains("dark") ? "-dark" : ""
        try? FileManager.default.createDirectory(
            at: URL(fileURLWithPath: directory), withIntermediateDirectories: true
        )
        let url = URL(fileURLWithPath: directory).appendingPathComponent("\(name)\(suffix).png")
        try? screenshot.pngRepresentation.write(to: url)
    }
}
