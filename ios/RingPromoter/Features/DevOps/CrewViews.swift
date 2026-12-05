import SwiftUI

extension CrewVerdict {
    var tint: Color {
        switch self {
        case .go: .rpHealthy
        case .check: .rpGate
        case .noGo: .rpUnhealthy
        case .unknown: .rpNeutral
        }
    }
}

/// Pilot / CoPilot / AutoPilot. AutoPilot asks for the production password
/// when production is protected — the server refuses it otherwise.
struct FlightModePicker: View {
    let loader: DevOpsLoader
    @State private var askPassword = false
    @State private var password = ""
    @State private var error: APIError?
    @State private var saving = false

    private var mode: FlightMode { loader.copilot?.mode ?? .pilot }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Picker("Flight mode", selection: Binding(
                get: { mode },
                set: { choose($0) }
            )) {
                ForEach(FlightMode.allCases) { m in
                    Label(m.title, systemImage: m.systemImage).tag(m)
                }
            }
            .pickerStyle(.segmented)
            .accessibilityIdentifier("flight-mode")
            .disabled(saving)
            Text(mode.summary)
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let error {
                Text(error.localizedDescription).font(.caption).foregroundStyle(Color.rpUnhealthy)
            }
        }
        .alert("Engage AutoPilot", isPresented: $askPassword) {
            SecureField("Production password", text: $password)
            Button("Cancel", role: .cancel) { password = "" }
            Button("Engage") { apply(.autopilot, password: password) }
        } message: {
            Text("AutoPilot carries healthy versions onward by itself, up to the ring before production.")
        }
    }

    private func choose(_ next: FlightMode) {
        guard next != mode else { return }
        if next == .autopilot, loader.prodProtected {
            password = ""
            askPassword = true
        } else {
            apply(next, password: nil)
        }
    }

    private func apply(_ next: FlightMode, password: String?) {
        saving = true
        Task {
            defer { saving = false; self.password = "" }
            do throws(APIError) {
                try await loader.setFlightMode(next, password: password)
                error = nil
                Haptics.success()
            } catch {
                self.error = error
                Haptics.failure()
            }
        }
    }
}

struct CrewReviewCard: View {
    let review: CrewReview
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                VerdictTag(verdict: review.verdict)
                Text("\(review.version) → \(review.ring)")
                    .font(.subheadline.monospaced())
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 4)
                RelativeTimestamp(date: review.at)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            Text(review.summary).font(.caption).foregroundStyle(.secondary)
            if expanded {
                ForEach(review.verdicts) { v in
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(spacing: 6) {
                            VerdictTag(verdict: v.verdict)
                            Text(v.agent).font(.caption.weight(.semibold))
                            Text(v.role).font(.caption2).foregroundStyle(.secondary)
                            Spacer()
                            Text("\(Int(v.confidence * 100))% · \(String(format: "%.1fs", Double(v.durationMs) / 1000))")
                                .font(.caption2.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                        Text(v.error.isEmpty ? v.reasoning : v.error)
                            .font(.caption)
                            .fixedSize(horizontal: false, vertical: true)
                        ForEach(v.blockers, id: \.self) { b in
                            Label(b, systemImage: "xmark.octagon").font(.caption2).foregroundStyle(Color.rpUnhealthy)
                        }
                        ForEach(v.fixes, id: \.self) { f in
                            Label(f, systemImage: "wrench.adjustable").font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                    .padding(.top, 4)
                }
            }
        }
        .contentShape(Rectangle())
        .onTapGesture { withAnimation(.snappy) { expanded.toggle() } }
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(expanded ? "Hides each agent's reasoning" : "Shows each agent's reasoning")
    }
}

struct VerdictTag: View {
    let verdict: CrewVerdict
    var body: some View {
        Text(verdict.label)
            .font(.system(size: 9, weight: .bold, design: .monospaced))
            .padding(.horizontal, 5)
            .padding(.vertical, 2)
            .foregroundStyle(verdict.tint)
            .background(verdict.tint.opacity(0.14), in: .rect(cornerRadius: 3))
    }
}

/// A learned blocker, with the AI fixer's permanent fix when asked.
struct BlockerRow: View {
    let blocker: Blocker
    let canFix: Bool
    let onFix: () -> Void
    @State private var showFix = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Text(blocker.category.uppercased())
                    .font(.system(size: 9, weight: .bold, design: .monospaced))
                    .foregroundStyle(blocker.resolved ? Color.rpNeutral : Color.rpGate)
                Text("×\(blocker.count)").font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                if blocker.resolved {
                    Label("resolved", systemImage: "checkmark").font(.caption2).foregroundStyle(Color.rpHealthy)
                }
                Spacer()
                Text(blocker.rings.joined(separator: ", ")).font(.caption2).foregroundStyle(.secondary)
            }
            Text(blocker.signature).font(.subheadline)
            Text(blocker.example)
                .font(.caption2.monospaced())
                .foregroundStyle(.secondary)
                .lineLimit(2)
            fixArea
        }
        .sheet(isPresented: $showFix) {
            if let fix = blocker.fix { FixSheet(blocker: blocker, fix: fix) }
        }
    }

    @ViewBuilder
    private var fixArea: some View {
        switch blocker.fix?.status {
        case "running":
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("\(blocker.fix?.agent ?? "The fixer") is writing a permanent fix…")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        case "done":
            Button { showFix = true } label: {
                Label("View the permanent fix", systemImage: "wrench.and.screwdriver")
            }
            .font(.caption.weight(.semibold))
        case "failed":
            VStack(alignment: .leading, spacing: 4) {
                Text(blocker.fix?.error ?? "The fixer failed.").font(.caption2).foregroundStyle(Color.rpUnhealthy)
                if canFix { Button("Try again", action: onFix).font(.caption.weight(.semibold)) }
            }
        default:
            if canFix {
                Button(action: onFix) {
                    Label("Fix permanently", systemImage: "sparkles")
                }
                .font(.caption.weight(.semibold))
            }
        }
    }
}

struct FixSheet: View {
    let blocker: Blocker
    let fix: BlockerFix
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section("Blocker") { Text(blocker.signature) }
                if !fix.rootCause.isEmpty { Section("Root cause") { Text(fix.rootCause) } }
                if !fix.fix.isEmpty { Section("Fix") { Text(fix.fix) } }
                if !fix.patch.isEmpty {
                    Section {
                        ScrollView(.horizontal) {
                            Text(fix.patch)
                                .font(.caption.monospaced())
                                .textSelection(.enabled)
                                .padding(.vertical, 4)
                        }
                    } header: {
                        Text("Patch")
                    } footer: {
                        Text("Review before applying. The fixer proposes; it never commits.")
                    }
                }
                if !fix.prevention.isEmpty { Section("Prevention") { Text(fix.prevention) } }
                if !fix.checkpoint.isEmpty { Section("New checkpoint") { Text(fix.checkpoint) } }
            }
            .navigationTitle("Permanent fix")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
                if !fix.patch.isEmpty {
                    ToolbarItem(placement: .topBarLeading) {
                        ShareLink(item: fix.patch) { Label("Share patch", systemImage: "square.and.arrow.up") }
                    }
                }
            }
        }
    }
}

struct DeliveryTiles: View {
    let delivery: DeliveryMetrics

    var body: some View {
        Grid(horizontalSpacing: 12, verticalSpacing: 10) {
            GridRow {
                tile("Deploys / week", String(format: "%.1f", delivery.deploysPerWeek))
                tile("Lead time", delivery.leadTimeHours < 0 ? "—" : Self.hours(delivery.leadTimeHours))
            }
            GridRow {
                tile("Change failure", "\(Int((delivery.changeFailureRate * 100).rounded()))%")
                tile("Time to restore", delivery.mttrMinutes < 0 ? "—" : "\(Int(delivery.mttrMinutes.rounded()))m")
            }
        }
    }

    private func tile(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.title3.weight(.semibold).monospacedDigit())
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    static func hours(_ h: Double) -> String {
        h >= 48 ? "\(Int((h / 24).rounded()))d" : "\(Int(h.rounded()))h"
    }
}

// MARK: - Observability

struct RingObservabilityCard: View {
    let ring: RingObservability

    private var tint: Color {
        if !ring.watched || ring.stats.samples == 0 { return .rpNeutral }
        return ring.stats.up ? (ring.stats.spike ? .rpGate : .rpHealthy) : .rpUnhealthy
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Circle().fill(tint).frame(width: 8, height: 8)
                Text(ring.ring.label).font(.subheadline.weight(.semibold))
                if ring.stats.spike {
                    Text("SPIKE").font(.system(size: 9, weight: .bold, design: .monospaced)).foregroundStyle(Color.rpGate)
                }
                Spacer()
                Text(ring.stats.uptime < 0 ? "—" : String(format: "%.2f%%", ring.stats.uptime))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
            if ring.watched, !ring.series.isEmpty {
                Sparkline(samples: ring.series).frame(height: 28)
                Text("p50 \(ring.stats.p50Ms)ms · p95 \(ring.stats.p95Ms)ms · \(ring.stats.incidents) incident\(ring.stats.incidents == 1 ? "" : "s")")
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.secondary)
            } else {
                Text(ring.watched ? "Waiting for the first probe." : "No health URL: this ring is not probed.")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            if !ring.stats.lastError.isEmpty, !ring.stats.up {
                Text(ring.stats.lastError).font(.caption2.monospaced()).foregroundStyle(Color.rpUnhealthy).lineLimit(2)
            }
            if let budget = ring.budget { BudgetBar(budget: budget) }
        }
        .accessibilityElement(children: .combine)
    }
}

/// Latency bars; down samples are drawn full height in red.
struct Sparkline: View {
    let samples: [ProbeSample]

    var body: some View {
        Canvas { ctx, size in
            guard !samples.isEmpty else { return }
            let peak = max(1, samples.map(\.latencyMs).max() ?? 1)
            let w = size.width / CGFloat(samples.count)
            for (i, s) in samples.enumerated() {
                let h = s.up ? max(1.5, size.height * CGFloat(s.latencyMs) / CGFloat(peak)) : size.height
                let rect = CGRect(x: CGFloat(i) * w, y: size.height - h, width: max(1, w - 1), height: h)
                ctx.fill(Path(rect), with: .color(s.up ? Color.rpInFlight.opacity(0.7) : Color.rpUnhealthy))
            }
        }
        .accessibilityHidden(true)
    }
}

struct BudgetBar: View {
    let budget: ErrorBudget

    private var tint: Color {
        switch budget.status {
        case "exhausted": .rpUnhealthy
        case "warning": .rpGate
        default: .rpHealthy
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text("Error budget · \(String(format: "%g", budget.target))% SLO")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                Spacer()
                Text(budget.exhausted ? "exhausted" : "\(Int((max(0, budget.remainingRatio) * 100).rounded()))% left")
                    .font(.caption2.weight(.semibold).monospacedDigit())
                    .foregroundStyle(tint)
            }
            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule().fill(.quaternary)
                    Capsule().fill(tint).frame(width: geo.size.width * max(0, min(1, budget.remainingRatio)))
                }
            }
            .frame(height: 5)
            Text("burn rate \(String(format: "%.1f", budget.burnRate))×")
                .font(.caption2.monospacedDigit())
                .foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Error budget \(budget.exhausted ? "exhausted" : "\(Int(max(0, budget.remainingRatio) * 100)) percent left"), burn rate \(String(format: "%.1f", budget.burnRate))")
    }
}
