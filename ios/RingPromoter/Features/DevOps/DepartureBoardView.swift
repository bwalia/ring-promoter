import SwiftUI

/// An airport monitor: split-flap rows on a near-black board.
///
/// "Departures" lists version movements from history; "On stand" lists what
/// each ring runs now. Cells flip when their character changes (not with
/// Reduce Motion). The board is dark in both appearances, like the real thing.
struct DepartureBoardView: View {
    struct Row: Identifiable, Hashable {
        enum Tone: Hashable { case ok, warn, bad, info, dim }
        let id: String
        let time: String
        let flight: String
        let place: String
        let checkpoint: (String, Tone)
        let status: (String, Tone)

        static func == (a: Row, b: Row) -> Bool { a.id == b.id && a.status.0 == b.status.0 && a.flight == b.flight }
        func hash(into h: inout Hasher) { h.combine(id) }
    }

    let title: String
    let placeHeader: String
    let rows: [Row]
    let empty: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(title).tracking(3).foregroundStyle(.white.opacity(0.9))
                Spacer()
                Text("LIVE").tracking(2).font(.system(size: 9, design: .monospaced)).foregroundStyle(.white.opacity(0.35))
            }
            .font(.system(size: 11, weight: .semibold, design: .monospaced))
            Divider().overlay(.white.opacity(0.1))
            HStack(spacing: 5) {
                header("TIME", 5); header("FLIGHT", 7); header(placeHeader, 4); header("CHKPT", 7); header("STATUS", 8)
            }
            if rows.isEmpty {
                Text(empty)
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.white.opacity(0.4))
                    .padding(.vertical, 6)
            }
            ForEach(rows) { row in
                HStack(spacing: 5) {
                    FlapText(text: row.time, width: 5, color: .orange.opacity(0.9))
                    FlapText(text: row.flight, width: 7, color: .white)
                    FlapText(text: row.place, width: 4, color: .orange.opacity(0.9))
                    FlapText(text: row.checkpoint.0, width: 7, color: Self.color(row.checkpoint.1))
                    FlapText(text: row.status.0, width: 8, color: Self.color(row.status.1))
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("\(row.flight) \(row.place), checkpoint \(row.checkpoint.0), \(row.status.0)")
            }
        }
        .padding(8)
        .background(Color(red: 0.043, green: 0.043, blue: 0.047), in: .rect(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(.white.opacity(0.06)))
        .environment(\.colorScheme, .dark)
        .accessibilityIdentifier("board-\(title.lowercased().replacingOccurrences(of: " ", with: "-"))")
    }

    private func header(_ text: String, _ width: Int) -> some View {
        Text(text)
            .font(.system(size: 8, design: .monospaced))
            .tracking(1.5)
            .foregroundStyle(.white.opacity(0.4))
            .frame(width: FlapText.cellWidth * CGFloat(width) + CGFloat(width - 1), alignment: .leading)
    }

    static func color(_ tone: Row.Tone) -> Color {
        switch tone {
        case .ok: .rpHealthy
        case .warn: .rpGate
        case .bad: .rpUnhealthy
        case .info: .rpInFlight
        case .dim: .white.opacity(0.4)
        }
    }
}

/// Fixed-width split-flap characters.
struct FlapText: View {
    static let cellWidth: CGFloat = 8.5
    let text: String
    let width: Int
    let color: Color

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var chars: [Character] {
        let up = text.uppercased()
        let fitted = up.count > width ? String(up.prefix(width - 1)) + "…" : up.padding(toLength: width, withPad: " ", startingAt: 0)
        return Array(fitted)
    }

    var body: some View {
        HStack(spacing: 1) {
            ForEach(Array(chars.enumerated()), id: \.offset) { index, c in
                Text(String(c))
                    .font(.system(size: 10, weight: .semibold, design: .monospaced))
                    .foregroundStyle(color)
                    .frame(width: Self.cellWidth, height: 15)
                    .background(.white.opacity(0.06), in: .rect(cornerRadius: 1.5))
                    .overlay(Rectangle().fill(.black.opacity(0.5)).frame(height: 0.5))
                    .id("\(index)-\(c)")
                    .transition(reduceMotion ? .identity : .asymmetric(
                        insertion: .scale(scale: 1, anchor: .top).combined(with: .opacity),
                        removal: .opacity
                    ))
            }
        }
        .animation(reduceMotion ? nil : .easeOut(duration: 0.25), value: text)
    }
}

extension DepartureBoardView {
    static func departures(history: [HistoryEntry], ringLabel: (String) -> String) -> [Row] {
        history.prefix(6).map { h in
            let ok = h.result == "success"
            let status: (String, Row.Tone) =
                h.action == "rollback" ? (ok ? "Returned" : "Ret.fail", ok ? .info : .bad)
                : ok ? ("Departed", .ok) : ("Cancelled", .bad)
            let held = !ok && h.message.range(of: "gate|checkpoint|budget|security|sign-off|window|ai ", options: [.regularExpression, .caseInsensitive]) != nil
            return Row(
                id: "h-\(h.id)",
                time: h.createdAt.formatted(.dateTime.hour(.twoDigits(amPM: .omitted)).minute(.twoDigits)),
                flight: h.toVersion.isEmpty ? h.fromVersion : h.toVersion,
                place: h.ring,
                checkpoint: held ? ("Held", .bad) : (ok ? ("Cleared", .ok) : ("—", .dim)),
                status: status
            )
        }
    }

    static func stands(rings: [RingStatus], security: AppSecurity) -> [Row] {
        rings.filter(\.configured).reversed().map { r in
            let status: (String, Row.Tone) =
                r.isEmpty ? ("Empty", .dim) : (!r.liveHealthy && !r.healthy) ? ("Delayed", .bad) : ("On time", .ok)
            let posture = security.posture.first { $0.ring == r.ring.name }
            let cp: (String, Row.Tone) =
                posture?.guarded != true ? ("Open", .dim)
                : ["go", "pass"].contains(posture?.verdict.lowercased() ?? "") ? ("Cleared", .ok)
                : posture?.isUnscanned == true ? ("Pending", .warn) : ("Held", .bad)
            return Row(
                id: "s-\(r.ring.name)",
                time: r.latencyMs.map { "\($0)ms" } ?? "—",
                flight: r.isEmpty ? "—" : r.currentVersion,
                place: r.ring.name,
                checkpoint: cp,
                status: status
            )
        }
    }
}
