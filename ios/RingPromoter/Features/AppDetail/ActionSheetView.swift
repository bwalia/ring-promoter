import SwiftUI

/// What the operator asked to do. Carried into the sheet so one screen handles
/// every action with the same confirmation rules.
struct ActionSheetRequest: Identifiable, Hashable {
    enum Kind: Hashable {
        case promote(from: RingStatus)
        case seed(ring: RingStatus)
        case rollback(ring: RingStatus)
        case autoPromote(ring: RingStatus, enabled: Bool)
    }

    let kind: Kind
    let id = UUID()

    var action: PromotionAction {
        switch kind {
        case .promote: .promote
        case .seed: .seed
        case .rollback: .rollback
        case .autoPromote: .promote
        }
    }
}

/// Collects whatever the action needs, confirms it, and starts it.
///
/// The submit button stays disabled until every requirement is met, so the app
/// never sends a request it knows the server will refuse. What the requirements
/// *are* comes from `PromotionRules`, not from this view.
struct ActionSheetView: View {
    let store: AppDetailStore
    let request: ActionSheetRequest
    /// Called with the new job's id once the server accepts the action.
    let onStarted: (String) -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss

    @State private var crCode = ""
    @State private var password = ""
    /// A production password for this instance is remembered in the
    /// Keychain. It is only read out after a fresh Face ID / passcode check.
    @State private var hasSavedPassword = false
    /// Remember the typed password in the Keychain once the server accepts it.
    @State private var rememberPassword = false
    @State private var seedVersion = ""
    @State private var typedAppName = ""
    @State private var isSubmitting = false
    @State private var error: APIError?
    @State private var showingSignoffSheet = false
    @State private var showingWindowSheet = false
    /// The AI crew, when this server has one and the app is not in Pilot.
    @State private var copilot: CopilotView?
    @State private var askingCrew = false
    @State private var aiOverride = false
    @State private var aiReason = ""

    // MARK: - Derived

    private var legality: PromotionLegality {
        switch request.kind {
        case .promote(let ring): store.rules.promote(from: ring, rings: store.rings)
        case .seed(let ring): store.rules.seed(into: ring)
        case .rollback(let ring): store.rules.rollback(ring)
        case .autoPromote(let ring, let enabled):
            store.rules.toggleAutoPromote(ring, enabled: enabled)
        }
    }

    private var requirements: PromotionLegality.Requirements { legality.requirements }

    private var sourceRing: RingStatus? {
        if case .promote(let ring) = request.kind { return ring }
        return nil
    }

    private var targetRing: RingStatus? {
        legality.targetRing.flatMap { store.ring(named: $0) }
    }

    /// The version this action would put into the target ring — the exact
    /// string the QA sign-off gate matches on.
    private var versionInFlight: String {
        switch request.kind {
        case .promote(let ring): ring.currentVersion
        case .seed: seedVersion.trimmingCharacters(in: .whitespacesAndNewlines)
        case .rollback(let ring): ring.previousVersion
        case .autoPromote: ""
        }
    }

    private var targetsProduction: Bool {
        guard let target = legality.targetRing else { return false }
        return store.pipeline.isProduction(target)
    }

    /// Typing the app's name is the deliberate, un-fat-fingerable confirmation
    /// for a production deploy. Rollback is deliberately exempt.
    private var requiresTypedConfirmation: Bool {
        targetsProduction && request.action != .rollback
    }

    private var existingSignoff: Signoff? {
        guard requirements.qaSignoff, let target = legality.targetRing,
              !versionInFlight.isEmpty
        else { return nil }
        return store.signoff(ring: target, version: versionInFlight)
    }

    private var signoffSatisfied: Bool {
        guard requirements.qaSignoff else { return true }
        return existingSignoff?.isGo == true
    }

    private var windowSatisfied: Bool {
        guard requirements.maintenanceWindow else { return true }
        return requirements.maintenanceWindowOpen
    }

    private var canSubmit: Bool {
        guard legality.isAllowed, !isSubmitting else { return false }
        if requirements.changeRequestCode, crCode.trimmingCharacters(in: .whitespaces).isEmpty {
            return false
        }
        if requirements.productionPassword, password.isEmpty, !hasSavedPassword { return false }
        if case .seed = request.kind, versionInFlight.isEmpty { return false }
        if requiresTypedConfirmation, typedAppName.trimmingCharacters(in: .whitespaces) != store.app {
            return false
        }
        if aiOverride, aiReason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return false }
        return signoffSatisfied && windowSatisfied
    }

    // MARK: - Body

    var body: some View {
        NavigationStack {
            Form {
                summarySection
                if case .seed = request.kind { versionSection }
                if requirements.maintenanceWindow { maintenanceSection }
                if requirements.qaSignoff { signoffSection }
                if requirements.changeRequestCode { changeRequestSection }
                if showsAICheckpoint { aiCheckpointSection }
                if requirements.productionPassword { passwordSection }
                if requiresTypedConfirmation { typedConfirmationSection }
                if let error { errorSection(error) }
            }
            .rpSheetForm(width: 560, height: 600)
            .navigationTitle(navigationTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                        .accessibilityIdentifier("action-cancel")
                }
                ToolbarItem(placement: .confirmationAction) {
                    if isSubmitting {
                        ProgressView()
                    } else {
                        Button(submitTitle) { Task { await submit() } }
                            .disabled(!canSubmit)
                            .fontWeight(.semibold)
                            .accessibilityIdentifier("action-submit")
                    }
                }
            }
            .sheet(isPresented: $showingSignoffSheet) {
                if let target = legality.targetRing {
                    RecordSignoffView(
                        store: store, ring: target, version: versionInFlight
                    )
                }
            }
            .sheet(isPresented: $showingWindowSheet) {
                if let target = legality.targetRing {
                    OpenWindowView(store: store, ring: target)
                }
            }
            .onAppear(perform: prefill)
            .task { await loadCrew() }
        }
        .presentationDetents([.large])
    }

    // MARK: - Sections

    private var summarySection: some View {
        Section {
            switch request.kind {
            case .promote(let ring):
                SummaryLine(label: "From", value: "\(ring.ring.label) · \(ring.currentVersion)")
                if let target = targetRing {
                    SummaryLine(
                        label: "To", value: target.ring.label,
                        isProduction: store.pipeline.isProduction(target.ring.name)
                    )
                }
            case .seed(let ring):
                SummaryLine(
                    label: "Ring", value: ring.ring.label,
                    isProduction: store.pipeline.isProduction(ring.ring.name)
                )
                if !ring.isEmpty {
                    SummaryLine(label: "Replaces", value: ring.currentVersion)
                }
            case .rollback(let ring):
                SummaryLine(label: "Ring", value: ring.ring.label)
                SummaryLine(label: "From", value: ring.currentVersion)
                SummaryLine(label: "Back to", value: ring.previousVersion)
            case .autoPromote(let ring, let enabled):
                SummaryLine(label: "Ring", value: ring.ring.label)
                SummaryLine(label: "Auto-promote", value: enabled ? "On" : "Off")
            }
        } header: {
            Text(store.title)
        } footer: {
            if case .rollback = request.kind {
                Text(
                    "Rollbacks are never gated: no window, no sign-off and no production "
                        + "password is required."
                )
            } else if targetsProduction {
                Label(
                    "This deploys to production.", systemImage: "exclamationmark.shield.fill"
                )
                .foregroundStyle(Color.rpProduction)
                .font(.footnote.weight(.medium))
            }
        }
    }

    private var versionSection: some View {
        Section {
            if store.versions.offersPicker {
                // A searchable list rather than a Picker: repositories can
                // have hundreds of tags, and a Picker cannot take a commit SHA
                // or show a prefilled version that is not in its list.
                NavigationLink {
                    VersionPickerView(versions: store.versions, selection: $seedVersion)
                } label: {
                    LabeledContent("Version") {
                        if versionInFlight.isEmpty {
                            Text("Choose…")
                        } else {
                            Text(versionInFlight)
                                .font(.body.monospaced())
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                    }
                }
                .accessibilityIdentifier("seed-version-picker")
            } else {
                TextField("Version, branch or tag", text: $seedVersion)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .font(.body.monospaced())
            }
        } header: {
            Text("Version")
        } footer: {
            Text(
                store.versions.offersPicker
                    ? "Search the repository's branches and tags, or paste a commit SHA. The "
                        + "server checks it exists before deploying."
                    : "This application's deployer cannot list versions, so the value is not "
                        + "checked until the server tries it."
            )
        }
    }

    private var maintenanceSection: some View {
        Section {
            HStack {
                Label(
                    requirements.maintenanceWindowOpen ? "A window is open" : "No window is open",
                    systemImage: requirements.maintenanceWindowOpen ? "lock.open.fill" : "lock.fill"
                )
                .foregroundStyle(
                    requirements.maintenanceWindowOpen ? Color.rpHealthy : Color.rpGate
                )
                .font(.subheadline)
                Spacer()
                if !requirements.maintenanceWindowOpen {
                    Button("Open one") { showingWindowSheet = true }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                }
            }
            ForEach(store.maintenance.recurring) { window in
                Label(window.summary, systemImage: "calendar")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        } header: {
            Text("Maintenance window")
        } footer: {
            if !requirements.maintenanceWindowOpen {
                Text(
                    "The server will refuse this promotion until a window is open — either a "
                        + "scheduled one, or an ad-hoc one you open here."
                )
            }
        }
    }

    private var signoffSection: some View {
        Section {
            if let signoff = existingSignoff {
                HStack {
                    Label(
                        signoff.isGo ? "GO recorded" : "NO-GO recorded",
                        systemImage: signoff.isGo ? "checkmark.seal.fill" : "xmark.seal.fill"
                    )
                    .foregroundStyle(signoff.isGo ? Color.rpHealthy : Color.rpUnhealthy)
                    .font(.subheadline.weight(.medium))
                    Spacer()
                    Button("Change") { showingSignoffSheet = true }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text("\(signoff.engineer) · \(signoff.qaStatus)")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    if let note = signoff.note, !note.isEmpty {
                        Text(note).font(.caption).foregroundStyle(.secondary)
                    }
                }
            } else {
                HStack {
                    Label("No sign-off for this version", systemImage: "seal")
                        .foregroundStyle(Color.rpGate)
                        .font(.subheadline)
                    Spacer()
                    Button("Record") { showingSignoffSheet = true }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                        .disabled(versionInFlight.isEmpty)
                }
            }
        } header: {
            Text("QA sign-off")
        } footer: {
            Text(
                versionInFlight.isEmpty
                    ? "Choose a version first — sign-offs are recorded against one exact version."
                    : "Sign-offs are version-specific. This one covers \(versionInFlight) only."
            )
        }
    }

    private var changeRequestSection: some View {
        Section {
            TextField("Change-request code", text: $crCode)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.characters)
                .font(.body.monospaced())
        } header: {
            Text("Change request")
        } footer: {
            if let provider = requirements.changeRequestProvider, !provider.isEmpty {
                Text("Validated against \(provider).")
            } else {
                Text("The server validates this code before anything is deployed.")
            }
        }
    }

    /// The Keychain account for the connected instance; nil in demo mode,
    /// where nothing is ever remembered.
    private var passwordAccount: String? { session.activeInstance?.keychainAccount }

    private var passwordSection: some View {
        Section {
            if hasSavedPassword {
                HStack {
                    Label("Saved on this device", systemImage: "key.fill")
                    Spacer()
                    Button("Forget", role: .destructive) { forgetSavedPassword() }
                        .accessibilityIdentifier("action-forget-password")
                }
            } else {
                SecureField("Production password", text: $password)
                    .textContentType(.password)
                    .autocorrectionDisabled()
                if passwordAccount != nil {
                    Toggle("Remember on this device", isOn: $rememberPassword)
                        .accessibilityIdentifier("action-remember-password")
                }
            }
        } header: {
            Text("Production password")
        } footer: {
            if hasSavedPassword {
                Text(
                    "The saved password is unlocked with Face ID or your passcode when you "
                        + "confirm, then sent only with this request."
                )
            } else {
                Text(
                    "This server was started with a production password. It is sent only with "
                        + "this request. If you choose to remember it, it is kept in this "
                        + "device's Keychain (never backed up) and each later use asks for Face ID "
                        + "or your passcode."
                )
            }
        }
    }

    private func forgetSavedPassword() {
        if let account = passwordAccount { try? Keychain.deleteProductionPassword(for: account) }
        hasSavedPassword = false
    }

    private var typedConfirmationSection: some View {
        Section {
            TextField("Type \(store.app) to confirm", text: $typedAppName)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .font(.body.monospaced())
        } header: {
            Text("Confirm")
        } footer: {
            Text("Type the application's name exactly to enable \(submitTitle).")
        }
    }

    private func errorSection(_ error: APIError) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 6) {
                Label(error.title, systemImage: "exclamationmark.triangle.fill")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color.rpUnhealthy)
                Text(error.userMessage)
                    .font(.subheadline)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    // MARK: - Behaviour

    private var navigationTitle: String {
        switch request.kind {
        case .promote: "Promote"
        case .seed: "Seed a version"
        case .rollback: "Roll back"
        case .autoPromote(_, let enabled): enabled ? "Enable auto-promote" : "Disable auto-promote"
        }
    }

    private var submitTitle: String {
        switch request.kind {
        case .promote: "Promote"
        case .seed: "Seed"
        case .rollback: "Roll back"
        case .autoPromote: "Save"
        }
    }

    private func prefill() {
        // The demo code the backend always accepts; pre-filling it in demo mode
        // keeps the gated path walkable during a review without a JIRA server.
        if session.isDemo, requirements.changeRequestCode {
            crCode = DemoClient.demoChangeRequestCode
        }
        if case .seed(let ring) = request.kind, !ring.currentVersion.isEmpty {
            seedVersion = ring.currentVersion
        }
        if requirements.productionPassword, let account = passwordAccount {
            hasSavedPassword = ((try? Keychain.productionPassword(for: account)) ?? nil) != nil
        }
    }

    // MARK: - AI checkpoint

    private var isDeploy: Bool {
        switch request.kind {
        case .promote, .seed: true
        default: false
        }
    }

    private var showsAICheckpoint: Bool {
        guard isDeploy, legality.targetRing != nil, let copilot else { return false }
        return copilot.mode != .pilot && !copilot.crew.isEmpty
    }

    private var crewReview: CrewReview? {
        guard let target = legality.targetRing, !versionInFlight.isEmpty else { return nil }
        return copilot?.review(ring: target, version: versionInFlight).flatMap { $0.isFresh() ? $0 : nil }
    }

    private var aiOverrideReasonToSend: String? {
        guard aiOverride, copilot?.mode == .copilot else { return nil }
        let reason = aiReason.trimmingCharacters(in: .whitespacesAndNewlines)
        return reason.isEmpty ? nil : reason
    }

    private func loadCrew() async {
        guard isDeploy else { return }
        copilot = try? await session.api.copilot(app: store.app)
    }

    private func askCrew() async {
        guard let target = legality.targetRing, !versionInFlight.isEmpty else { return }
        askingCrew = true
        defer { askingCrew = false }
        do throws(APIError) {
            _ = try await session.api.crewReview(app: store.app, ring: target, version: versionInFlight)
            copilot = try? await session.api.copilot(app: store.app)
        } catch {
            self.error = error
        }
    }

    private var aiCheckpointSection: some View {
        Section {
            HStack {
                if let review = crewReview {
                    VerdictTag(verdict: review.verdict)
                    Text(review.summary).font(.caption).foregroundStyle(.secondary).lineLimit(3)
                } else {
                    Text(versionInFlight.isEmpty
                         ? "Choose a version to let the crew review it."
                         : "The crew reviews this hop when it runs. Ask now to see the verdict first.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer(minLength: 4)
                if askingCrew {
                    ProgressView()
                } else {
                    Button(crewReview == nil ? "Ask" : "Ask again") { Task { await askCrew() } }
                        .font(.caption.weight(.semibold))
                        .disabled(versionInFlight.isEmpty)
                        .buttonStyle(.borderless)
                }
            }
            if crewReview?.verdict == .noGo {
                if copilot?.mode == .copilot {
                    Toggle("Override the AI crew's no-go", isOn: $aiOverride)
                    if aiOverride {
                        TextField("Reason (recorded in the audit log)", text: $aiReason, axis: .vertical)
                            .lineLimit(2...4)
                    }
                } else {
                    Text("AutoPilot has no override: fix what the crew found, or switch the app to CoPilot.")
                        .font(.caption)
                        .foregroundStyle(Color.rpUnhealthy)
                }
            }
        } header: {
            Text("AI checkpoint · \(copilot?.mode.title ?? "")")
        }
    }

    private func submit() async {
        guard canSubmit else { return }
        error = nil

        // Biometrics are the last gate before a production deploy, and are
        // asked for fresh every time — a successful unlock earlier in the
        // session must not authorise this.
        // A remembered password is only released after the same check, even
        // when this instance doesn't otherwise ask for biometrics.
        let usingSavedPassword = requirements.productionPassword && password.isEmpty
            && hasSavedPassword
        if targetsProduction, request.action != .rollback,
           session.requiresBiometricsForProduction || usingSavedPassword {
            let reason = "Confirm deploying \(store.app) to production"
            guard await session.biometrics.authenticate(reason: reason) else {
                error = .productionPasswordRequired(
                    "Biometric confirmation was not completed, so nothing was sent."
                )
                return
            }
        }

        isSubmitting = true
        defer { isSubmitting = false }

        let code = crCode.trimmingCharacters(in: .whitespacesAndNewlines)
        var secret = password.isEmpty ? nil : password
        if usingSavedPassword, let account = passwordAccount {
            secret = (try? Keychain.productionPassword(for: account)) ?? nil
        }

        do {
            let jobID: String
            switch request.kind {
            case .promote(let ring):
                jobID = try await store.promote(
                    from: ring.ring.name, crCode: code.isEmpty ? nil : code, password: secret,
                    aiOverrideReason: aiOverrideReasonToSend
                )
            case .seed(let ring):
                jobID = try await store.seed(
                    ring: ring.ring.name, version: versionInFlight,
                    crCode: code.isEmpty ? nil : code, password: secret,
                    aiOverrideReason: aiOverrideReasonToSend
                )
            case .rollback(let ring):
                jobID = try await store.rollback(ring: ring.ring.name)
            case .autoPromote(let ring, let enabled):
                try await store.setAutoPromote(
                    ring: ring.ring.name, enabled: enabled, password: secret
                )
                rememberIfAsked()
                Haptics.success()
                dismiss()
                return
            }
            rememberIfAsked()
            Haptics.actionStarted()
            dismiss()
            onStarted(jobID)
        } catch {
            // A remembered password the server now refuses (it was changed)
            // is forgotten, so the field comes back instead of failing again.
            if usingSavedPassword, case .productionPasswordRequired = error {
                forgetSavedPassword()
            }
            self.error = error
            session.note(error)
            Haptics.failure()
        }
    }
}

extension ActionSheetView {
    /// Save the typed password once the server has accepted it — never a
    /// password that might be wrong.
    fileprivate func rememberIfAsked() {
        guard rememberPassword, !password.isEmpty, let account = passwordAccount else { return }
        try? Keychain.saveProductionPassword(password, for: account)
    }
}

/// A label/value line in the sheet's summary.
private struct SummaryLine: View {
    let label: String
    let value: String
    var isProduction: Bool = false

    var body: some View {
        HStack {
            Text(label)
                .foregroundStyle(.secondary)
            Spacer()
            HStack(spacing: 5) {
                if isProduction {
                    Image(systemName: "lock.fill")
                        .font(.caption)
                        .foregroundStyle(Color.rpProduction)
                }
                Text(value)
                    .fontWeight(.medium)
                    .multilineTextAlignment(.trailing)
            }
        }
        .accessibilityElement(children: .combine)
    }
}
