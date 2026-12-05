import SwiftUI

/// One app's DevOps & SRE screen: the conveyor, the airport boards, the AI
/// crew and observability.
struct DevOpsScreen: View {
    let app: String

    @Environment(AppSession.self) private var session
    @State private var loader: DevOpsLoader?
    @State private var rings: [RingStatus] = []
    @State private var history: [HistoryEntry] = []
    @State private var security: AppSecurity = .empty
    @State private var selected: Int?

    var body: some View {
        Group {
            if let loader {
                content(loader)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationTitle("DevOps & SRE")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: app) {
            let created = DevOpsLoader(app: app, session: session)
            loader = created
            await reload(created)
            await created.pollWhileFixing()
        }
    }

    private func reload(_ loader: DevOpsLoader) async {
        let api = session.api
        rings = (try? await api.rings(app: app)) ?? rings
        history = (try? await api.history(app: app)) ?? history
        security = (try? await api.security(app: app)) ?? security
        await loader.refresh()
    }

    /// The version riding the belt: the newest one in any ring.
    private var newestVersion: String? {
        rings.filter { $0.configured && !$0.isEmpty }.max { $0.updatedAt < $1.updatedAt }?.currentVersion
    }

    private func label(for ring: String) -> String {
        rings.first { $0.ring.name == ring }?.ring.label ?? ring
    }

    @ViewBuilder
    private func content(_ loader: DevOpsLoader) -> some View {
        List {
            if let devops = loader.devops {
                Section {
                    LevelsHeader(view: devops)
                    ConveyorBeltView(view: devops, version: newestVersion, selected: $selected)
                        .listRowInsets(EdgeInsets(top: 4, leading: 8, bottom: 12, trailing: 8))
                    if let n = selected, let level = devops.levels.first(where: { $0.n == n }) {
                        LevelDetail(level: level, agents: loader.copilot?.crew.filter { $0.levels.contains(level.id) } ?? [])
                    }
                } header: {
                    Text("Seven levels of DevOps")
                } footer: {
                    Text("Save → Test → Pack → Build → Run → Watch → Budget. Tap a station for its evidence and checkpoints.")
                }
            }

            Section("Airport") {
                DepartureBoardView(
                    title: "DEPARTURES", placeHeader: "TO",
                    rows: DepartureBoardView.departures(history: history, ringLabel: label(for:)),
                    empty: "NO MOVEMENTS YET"
                )
                .listRowInsets(EdgeInsets(top: 6, leading: 6, bottom: 6, trailing: 6))
                DepartureBoardView(
                    title: "ON STAND", placeHeader: "RING",
                    rows: DepartureBoardView.stands(rings: rings, security: security),
                    empty: "NO RINGS CONFIGURED"
                )
                .listRowInsets(EdgeInsets(top: 6, leading: 6, bottom: 6, trailing: 6))
            }

            if let copilot = loader.copilot {
                crewSections(loader, copilot)
            }

            if let obs = loader.observability, obs.enabled, !obs.rings.isEmpty {
                Section {
                    ForEach(obs.rings.filter(\.configured)) { RingObservabilityCard(ring: $0) }
                } header: {
                    Text("Observability")
                } footer: {
                    if let slo = obs.slo {
                        Text("SLO \(String(format: "%g", slo.target))% over \(slo.windowSeconds / 86_400) days"
                             + (slo.enforce ? " — enforced: an exhausted budget holds promotions (rollbacks never)." : "."))
                    } else {
                        Text("Every ring is probed every \(obs.intervalSeconds)s.")
                    }
                }
            }
        }
        .refreshable { await reload(loader) }
    }

    @ViewBuilder
    private func crewSections(_ loader: DevOpsLoader, _ copilot: CopilotView) -> some View {
        Section {
            if copilot.crew.isEmpty {
                Text("No AI crew is configured on this server. Set RP_CLAUDE_API_KEY, an Ollama URL, or ai.providers to bring one aboard.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } else {
                FlightModePicker(loader: loader)
                ForEach(copilot.crew) { agent in
                    HStack {
                        Image(systemName: agent.fixer ? "wrench.adjustable" : "person.crop.circle")
                            .foregroundStyle(.secondary)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(agent.name).font(.subheadline.weight(.medium))
                            Text([agent.role, agent.provider, agent.model].filter { !$0.isEmpty }.joined(separator: " · "))
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                        Spacer()
                        Text(agent.levels.isEmpty ? (agent.fixer ? "fixer" : "") : agent.levels.joined(separator: " "))
                            .font(.caption2.monospaced())
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                    .accessibilityElement(children: .combine)
                }
                AskCrewRow(loader: loader, rings: rings)
                ForEach(copilot.reviews.prefix(5)) { CrewReviewCard(review: $0) }
                if let error = loader.actionError {
                    Text(error.localizedDescription).font(.caption).foregroundStyle(Color.rpUnhealthy)
                }
            }
        } header: {
            Text("AI crew")
        } footer: {
            if copilot.learning {
                Text("The crew learns from every run: recurring blockers from history and refused checkpoints go into each review.")
            }
        }

        if !copilot.blockers.isEmpty {
            Section {
                ForEach(copilot.blockers) { blocker in
                    BlockerRow(blocker: blocker, canFix: copilot.crew.contains { $0.fixer } || !copilot.crew.isEmpty) {
                        Task { await loader.requestFix(blocker) }
                    }
                }
            } header: {
                Text("Everyday blockers")
            } footer: {
                Text("“Fix permanently” asks the AI fixer for the root cause, a patch and a checkpoint that stops it coming back.")
            }
        }

        if let delivery = copilot.delivery {
            Section {
                DeliveryTiles(delivery: delivery)
            } header: {
                Text("Time to market · \(label(for: delivery.ring))")
            } footer: {
                if !delivery.tier.isEmpty { Text("DORA tier: \(delivery.tier). Last 30 days.") }
            }
        }
    }
}

private struct LevelsHeader: View {
    let view: DevOpsView

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            stat("Maturity", "\(view.score)%")
            stat("Reached", "L\(view.reached)")
            stat("Held", "\(view.holds.count)", tint: view.holds.isEmpty ? .primary : .rpUnhealthy)
        }
    }

    private func stat(_ label: String, _ value: String, tint: Color = .primary) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.title2.weight(.semibold).monospacedDigit()).foregroundStyle(tint)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

private struct LevelDetail: View {
    let level: DevOpsLevel
    let agents: [CrewAgent]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("L\(level.n) · \(level.name)").font(.headline)
                Spacer()
                Text(level.isHeld ? "HELD" : level.status.uppercased())
                    .font(.system(size: 10, weight: .bold, design: .monospaced))
                    .foregroundStyle(level.isHeld ? Color.rpUnhealthy : level.status == "done" ? Color.rpHealthy : Color.rpGate)
            }
            Text("Solves: \(level.problem)").font(.caption).foregroundStyle(.secondary)
            ForEach(level.evidence, id: \.label) { e in
                Label {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(e.label).font(.caption)
                        if !e.detail.isEmpty { Text(e.detail).font(.caption2).foregroundStyle(.secondary) }
                    }
                } icon: {
                    Image(systemName: e.ok ? "checkmark.circle.fill" : "circle.dashed")
                        .foregroundStyle(e.ok ? Color.rpHealthy : Color.rpNeutral)
                }
            }
            ForEach(level.checkpoints) { c in
                HStack(spacing: 6) {
                    Image(systemName: c.enforced ? "lock.shield" : "shield")
                    Text(c.label).font(.caption)
                    Spacer()
                    Text(c.status.uppercased())
                        .font(.system(size: 9, weight: .bold, design: .monospaced))
                        .foregroundStyle(c.status == "pass" ? Color.rpHealthy : c.status == "off" ? Color.rpNeutral : Color.rpUnhealthy)
                }
                .accessibilityElement(children: .combine)
            }
            if !agents.isEmpty {
                Text("On duty: " + agents.map(\.name).joined(separator: ", "))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            if !level.next.isEmpty {
                Text("Next: \(level.next)").font(.caption).fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.vertical, 4)
    }
}

/// Ask the crew about the next hop now, without starting it.
private struct AskCrewRow: View {
    let loader: DevOpsLoader
    let rings: [RingStatus]

    /// The next hop: the newest version in the furthest non-empty ring,
    /// heading to the ring after it.
    private var hop: (ring: String, version: String)? {
        let configured = rings.filter(\.configured)
        guard let from = configured.lastIndex(where: { !$0.isEmpty }) else { return nil }
        let next = configured.index(after: from)
        guard next < configured.endIndex else { return nil }
        return (configured[next].ring.name, configured[from].currentVersion)
    }

    var body: some View {
        if let hop {
            let busy = loader.reviewing == "\(hop.ring)@\(hop.version)"
            Button {
                Task { await loader.askCrew(ring: hop.ring, version: hop.version) }
            } label: {
                HStack {
                    Label("Ask the crew about \(hop.version) → \(hop.ring)", systemImage: "sparkles")
                    Spacer()
                    if busy { ProgressView().controlSize(.small) }
                }
            }
            .disabled(busy)
        }
    }
}
