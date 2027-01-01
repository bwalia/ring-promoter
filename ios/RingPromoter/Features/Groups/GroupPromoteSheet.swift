import SwiftUI

/// Promote a whole group from one ring to the next with ONE production
/// password. Mirrors the web console's group promote dialog:
///
/// - tick the apps to move (apps that can't move say why);
/// - optionally promote in order — each step waits until the one before it
///   deployed healthily (migrations first), with an AI suggestion the server
///   checks against the dependency map;
/// - a password saved on this device (Keychain) is released only after Face ID
///   or the passcode, so a saved password leaves just the final confirmation.
struct GroupPromoteSheet: View {
    let group: AppGroup
    let members: [AppSummary]

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss

    private enum Phase: Equatable {
        case pick
        case confirm
        case started(BatchPromoteResponse)
    }

    @State private var fromRing = ""
    @State private var excluded: Set<String> = []
    @State private var ordered = true
    @State private var plan: PromotionPlan?
    /// The apps and hop `plan` was computed for. A plan is only used while it
    /// matches what is ticked now: the member list refreshes every few
    /// seconds, and an order planned for a different set of apps could put a
    /// migration after the apps that need it.
    @State private var planKey = ""
    /// The key a plan request failed for (no planning on this server).
    @State private var planFailed = ""
    @State private var manualStages: [[String]]?
    @State private var aiBusy = false
    @State private var aiNote: String?
    @State private var crCode = ""
    @State private var password = ""
    @State private var hasSavedPassword = false
    @State private var rememberPassword = false
    @State private var phase: Phase = .pick
    @State private var isSubmitting = false
    @State private var error: APIError?
    @State private var rollout: Rollout?

    // MARK: - Derived

    private var pipeline: RingPipeline { session.pipeline }
    private var sources: [Ring] { Array(pipeline.rings.dropLast()) }
    private var target: Ring? { pipeline.next(after: fromRing) }
    private var toProduction: Bool { target.map { pipeline.isProduction($0.name) } ?? false }
    private var needsPassword: Bool { toProduction && session.prodProtected }
    private var passwordAccount: String? { session.activeInstance?.keychainAccount }

    private struct Row: Identifiable {
        let app: String
        let title: String
        let version: String
        let current: String
        let blocked: String?
        var id: String { app }
    }

    private func rows(from: String) -> [Row] {
        guard let to = pipeline.next(after: from) else { return [] }
        return members.map { m in
            let source = m.rings.first { $0.ring.name == from }
            let dest = m.rings.first { $0.ring.name == to.name }
            var blocked: String?
            if m.busyRing != nil { blocked = "a deploy is already running" }
            else if source?.configured != true { blocked = "no \(from) ring" }
            else if dest?.configured != true { blocked = "no \(to.name) ring" }
            else if source?.currentVersion.isEmpty ?? true { blocked = "nothing in \(from)" }
            else if source?.currentVersion == dest?.currentVersion {
                blocked = "\(to.name) already runs it"
            }
            return Row(
                app: m.name, title: m.title, version: source?.currentVersion ?? "",
                current: dest?.currentVersion ?? "", blocked: blocked
            )
        }
    }

    private var currentRows: [Row] { rows(from: fromRing) }
    private var chosen: [String] {
        currentRows.filter { $0.blocked == nil && !excluded.contains($0.app) }.map(\.app)
    }
    private var useOrder: Bool { ordered && chosen.count > 1 }
    private var currentPlanKey: String { fromRing + "|" + chosen.sorted().joined(separator: ",") }
    /// The plan, only when it was made for exactly the apps ticked now.
    private var currentPlan: PromotionPlan? { planKey == currentPlanKey ? plan : nil }
    /// Waiting for the order of the ticked apps: submitting is held until it
    /// arrives so nothing is promoted in a stale order.
    private var planPending: Bool { useOrder && currentPlan == nil && planFailed != currentPlanKey }

    /// The order to send: the plan (or the operator's edits) fitted to the
    /// apps actually ticked.
    private var stages: [[String]] {
        let want = Set(chosen)
        var seen = Set<String>()
        var out: [[String]] = (manualStages ?? currentPlan?.order.stages ?? [chosen]).compactMap { st in
            let keep = st.filter { want.contains($0) && seen.insert($0).inserted }
            return keep.isEmpty ? nil : keep
        }
        let extra = chosen.filter { !seen.contains($0) }
        if !extra.isEmpty { out.append(extra) }
        return out
    }

    private func title(_ app: String) -> String {
        members.first { $0.name == app }?.title ?? app
    }

    private var canContinue: Bool {
        guard !chosen.isEmpty, !isSubmitting else { return false }
        if needsPassword, password.isEmpty, !hasSavedPassword { return false }
        return !planPending
    }

    // MARK: - Body

    var body: some View {
        NavigationStack {
            Form {
                switch phase {
                case .pick: pickSections
                case .confirm: confirmSections
                case .started(let res): startedSections(res)
                }
                if let error {
                    Section {
                        Label(error.userMessage, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.red)
                    }
                }
            }
            .rpSheetForm(width: 600, height: 700)
            .navigationTitle(navigationTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .onAppear(perform: prefill)
            .task(id: currentPlanKey) { await loadPlan() }
            .task(id: rolloutID) { await followRollout() }
        }
        .presentationDetents([.large])
    }

    private var navigationTitle: String {
        switch phase {
        case .pick: "Promote \(group.name)"
        case .confirm: "Confirm"
        case .started: "Promoting"
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            switch phase {
            case .confirm: Button("Back") { phase = .pick }
            case .started: EmptyView()
            case .pick: Button("Cancel") { dismiss() }
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            if isSubmitting {
                ProgressView()
            } else {
                switch phase {
                case .pick:
                    Button(toProduction ? "Review" : "Promote \(chosen.count)") {
                        if toProduction { phase = .confirm } else { Task { await submit() } }
                    }
                    .disabled(!canContinue)
                    .fontWeight(.semibold)
                    .accessibilityIdentifier("group-promote-continue")
                case .confirm:
                    Button("Promote \(chosen.count)") { Task { await submit() } }
                        .fontWeight(.semibold)
                        .tint(.red)
                        .accessibilityIdentifier("group-promote-submit")
                case .started:
                    Button("Done") { dismiss() }
                }
            }
        }
    }

    // MARK: - Pick

    @ViewBuilder
    private var pickSections: some View {
        Section("Promote from") {
            Picker("From", selection: $fromRing) {
                ForEach(sources) { ring in
                    let n = rows(from: ring.name).filter { $0.blocked == nil }.count
                    Text("\(ring.name) → \(pipeline.next(after: ring.name)?.name ?? "") (\(n))")
                        .tag(ring.name)
                }
            }
            .pickerStyle(.menu)
        }

        Section {
            ForEach(currentRows) { row in
                if let blocked = row.blocked {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(row.title).foregroundStyle(.secondary)
                        Text(blocked).font(.caption).foregroundStyle(.tertiary)
                    }
                } else {
                    Toggle(isOn: Binding(
                        get: { !excluded.contains(row.app) },
                        set: { on in
                            if on { excluded.remove(row.app) } else { excluded.insert(row.app) }
                        }
                    )) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(row.title)
                            Text("\(row.current.isEmpty ? "empty" : row.current) → \(row.version)")
                                .font(.caption.monospaced())
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            }
        } header: {
            Text("Applications · \(chosen.count) ready")
        }

        if chosen.count > 1 { orderSection }

        if currentRowsNeedCR {
            Section("Change request") {
                TextField("Change-request code", text: $crCode)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
            }
        }

        if needsPassword { passwordSection }
    }

    private var currentRowsNeedCR: Bool {
        members.contains { m in
            chosen.contains(m.name)
                && m.rings.first { $0.ring.name == target?.name }?.gates.changeRequest == true
        }
    }

    private var orderSection: some View {
        Section {
            Toggle("Promote in order", isOn: $ordered)
                .accessibilityIdentifier("group-promote-ordered")
            if ordered {
                if let summary = currentPlan?.order.summary {
                    Label(summary, systemImage: currentPlan?.order.source == "ai" ? "sparkles" : "point.3.connected.trianglepath.dotted")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                if let aiNote {
                    Text(aiNote).font(.caption).foregroundStyle(.orange)
                }
                ForEach(Array(stages.enumerated()), id: \.offset) { index, step in
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Step \(index + 1)\(step.count > 1 ? " · in parallel" : "")")
                            .font(.caption2.monospaced())
                            .foregroundStyle(.secondary)
                        ForEach(step, id: \.self) { app in
                            HStack {
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(title(app)).font(.subheadline.weight(.medium))
                                    if let why = currentPlan?.order.reasons?[app] {
                                        Text(why).font(.caption2).foregroundStyle(.secondary)
                                            .lineLimit(2)
                                    }
                                }
                                Spacer()
                                Menu {
                                    Button("Earlier", systemImage: "arrow.up") { move(app, by: -1) }
                                    Button("Later", systemImage: "arrow.down") { move(app, by: 1) }
                                } label: {
                                    Image(systemName: "arrow.up.arrow.down")
                                        .accessibilityLabel("Move \(title(app))")
                                }
                            }
                        }
                    }
                    .padding(.vertical, 2)
                }
                if plan?.aiAvailable == true {
                    Button {
                        Task { await askAI() }
                    } label: {
                        if aiBusy {
                            HStack { ProgressView(); Text("Asking the AI…") }
                        } else {
                            Label("Suggest order with AI", systemImage: "sparkles")
                        }
                    }
                    .disabled(aiBusy)
                }
            }
        } header: {
            Text("Order")
        } footer: {
            Text("Each step waits until every app in the step before it has deployed and passed its health checks. A failure is rolled back and stops the steps after it.")
        }
    }

    private var passwordSection: some View {
        Section {
            if hasSavedPassword {
                HStack {
                    Label("Saved on this device", systemImage: "key.fill")
                    Spacer()
                    Button("Forget", role: .destructive) { forgetSavedPassword() }
                }
            } else {
                SecureField("Production password", text: $password)
                    .textContentType(.password)
                    .autocorrectionDisabled()
                if passwordAccount != nil {
                    Toggle("Remember on this device", isOn: $rememberPassword)
                }
            }
        } header: {
            Text("Production password · once for the whole group")
        } footer: {
            Text(
                hasSavedPassword
                    ? "Unlocked with Face ID or your passcode when you confirm."
                    : "If you remember it, it's kept in this device's Keychain (never backed up) and each later use asks for Face ID or your passcode."
            )
        }
    }

    // MARK: - Confirm

    @ViewBuilder
    private var confirmSections: some View {
        Section {
            Label(
                "This deploys \(chosen.count) app\(chosen.count == 1 ? "" : "s") to Production.",
                systemImage: "exclamationmark.triangle.fill"
            )
            .foregroundStyle(.red)
            if useOrder, stages.count > 1 {
                Text("In \(stages.count) steps. If any app fails it is rolled back and the steps after it don't run.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        ForEach(Array((useOrder ? stages : [chosen]).enumerated()), id: \.offset) { index, step in
            Section(useOrder && stages.count > 1 ? "Step \(index + 1)" : "Applications") {
                ForEach(step, id: \.self) { app in
                    HStack {
                        Text(title(app))
                        Spacer()
                        Text(currentRows.first { $0.app == app }?.version ?? "")
                            .font(.caption.monospaced())
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
    }

    // MARK: - Started

    private var rolloutID: String? {
        if case .started(let res) = phase { return res.rolloutID }
        return nil
    }

    @ViewBuilder
    private func startedSections(_ res: BatchPromoteResponse) -> some View {
        if let ro = rollout ?? res.rollout {
            Section {
                Text(
                    ro.status == "running" ? "Promoting to \(ro.toRing) in \(ro.stages.count) steps…"
                        : ro.status == "success" ? "All \(ro.stages.count) steps are on \(ro.toRing)."
                        : "Stopped: a step did not succeed. The failed app was rolled back."
                )
                .font(.headline)
            }
            ForEach(Array(ro.stages.enumerated()), id: \.offset) { index, stage in
                Section("Step \(index + 1) · \(stage.status)") {
                    ForEach(stage.apps) { step in
                        stepRow(app: step.app, status: step.status, error: step.error)
                    }
                }
            }
        } else {
            Section("\(res.started) of \(res.results.count) promoting to \(res.toRing)") {
                ForEach(res.results) { r in
                    stepRow(app: r.app, status: r.jobID != nil ? "running" : "failed", error: r.error)
                }
            }
        }
    }

    private func stepRow(app: String, status: String, error: String?) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Group {
                switch status {
                case "success": Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
                case "failed": Image(systemName: "xmark.circle.fill").foregroundStyle(.red)
                case "skipped": Image(systemName: "minus.circle").foregroundStyle(.secondary)
                case "running": ProgressView()
                default: Image(systemName: "circle.dashed").foregroundStyle(.secondary)
                }
            }
            .frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(title(app))
                if let error, !error.isEmpty {
                    Text(error).font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    // MARK: - Actions

    private func prefill() {
        guard fromRing.isEmpty else { return }
        // Start on the hop with the most apps ready (later hop on a tie).
        var best = sources.first?.name ?? ""
        var most = 0
        for ring in sources {
            let n = rows(from: ring.name).filter { $0.blocked == nil }.count
            if n >= most, n > 0 { best = ring.name; most = n }
        }
        fromRing = best
        if let account = passwordAccount {
            hasSavedPassword = ((try? Keychain.productionPassword(for: account)) ?? nil) != nil
        }
    }

    private func loadPlan() async {
        guard chosen.count > 1, !fromRing.isEmpty else { return }
        let key = currentPlanKey
        do {
            let res = try await session.api.promotionPlan(apps: chosen, fromRing: fromRing, ai: false)
            guard key == currentPlanKey else { return }
            plan = res
            planKey = key
            manualStages = nil
        } catch {
            // Cancelled because the ticked set changed: the next task plans it.
            if Task.isCancelled { return }
            // A server without planning: promote in one step, like demo mode.
            planFailed = key
        }
    }

    private func askAI() async {
        aiBusy = true
        aiNote = nil
        defer { aiBusy = false }
        let key = currentPlanKey
        do {
            let res = try await session.api.promotionPlan(apps: chosen, fromRing: fromRing, ai: true)
            guard key == currentPlanKey else { return } // ticked set changed meanwhile
            plan = res
            planKey = key
            aiNote = res.aiError
            manualStages = nil
        } catch {
            aiNote = error.userMessage
        }
    }

    private func move(_ app: String, by delta: Int) {
        var next = stages.map { $0.filter { $0 != app } }
        guard let i = stages.firstIndex(where: { $0.contains(app) }) else { return }
        let j = i + delta
        if j < 0 { next.insert([app], at: 0) }
        else if j >= next.count { next.append([app]) }
        else { next[j].append(app) }
        manualStages = next.filter { !$0.isEmpty }
    }

    private func forgetSavedPassword() {
        if let account = passwordAccount { try? Keychain.deleteProductionPassword(for: account) }
        hasSavedPassword = false
    }

    private func submit() async {
        error = nil
        let usingSaved = needsPassword && password.isEmpty && hasSavedPassword
        // Face ID / passcode is the last gate before production — always when
        // a saved password is about to be used, otherwise when the instance
        // asks for it.
        if toProduction, session.requiresBiometricsForProduction || usingSaved {
            let reason = "Confirm promoting \(chosen.count) apps of \(group.name) to production"
            guard await session.biometrics.authenticate(reason: reason) else {
                error = .productionPasswordRequired(
                    "Biometric confirmation was not completed, so nothing was sent."
                )
                return
            }
        }
        var secret: String? = password.isEmpty ? nil : password
        if usingSaved, let account = passwordAccount {
            secret = (try? Keychain.productionPassword(for: account)) ?? nil
        }
        isSubmitting = true
        defer { isSubmitting = false }
        do {
            let res = try await session.api.batchPromote(
                apps: chosen, stages: useOrder ? stages : nil, fromRing: fromRing,
                crCode: crCode.isEmpty ? nil : crCode, password: needsPassword ? secret : nil
            )
            if rememberPassword, !password.isEmpty, let account = passwordAccount {
                try? Keychain.saveProductionPassword(password, for: account)
            }
            password = ""
            Haptics.actionStarted()
            phase = .started(res)
        } catch {
            if usingSaved, case .productionPasswordRequired = error { forgetSavedPassword() }
            if case .productionPasswordRequired = error { phase = .pick }
            self.error = error
            session.note(error)
            Haptics.failure()
        }
    }

    private func followRollout() async {
        guard let id = rolloutID else { return }
        while !Task.isCancelled {
            if let ro = try? await session.api.rollout(id: id) {
                rollout = ro
                if !ro.isRunning { return }
            }
            try? await Task.sleep(for: .seconds(2))
        }
    }
}
