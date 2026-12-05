import SwiftUI

/// The seven levels as a rising conveyor belt.
///
/// Seven numbered stations along the belt, each under an arch coloured by its
/// checkpoint: green clear, amber partial or advisory, red held. The newest
/// version rides as a parcel and waits at the first held or unbuilt level.
/// Slats move unless Reduce Motion is on. Tap a station to select its level.
struct ConveyorBeltView: View {
    let view: DevOpsView
    var version: String?
    @Binding var selected: Int?

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        GeometryReader { geo in
            let size = geo.size
            ZStack(alignment: .topLeading) {
                belt(size: size)
                ForEach(view.levels) { level in
                    station(level, at: point(level.n, size: size), size: size)
                }
                if let stop = view.parcelStop {
                    parcel(at: point(stop, size: size), held: view.levels.first { $0.n == stop }?.isHeld == true)
                }
            }
        }
        .aspectRatio(2.1, contentMode: .fit)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Seven levels conveyor. Level \(view.reached) reached, maturity \(view.score) percent.")
    }

    // MARK: Geometry

    /// Stations sit along a line rising left to right.
    private func point(_ n: Int, size: CGSize) -> CGPoint {
        let t = CGFloat(n - 1) / 6
        let x = size.width * (0.08 + 0.84 * t)
        let y = size.height * (0.80 - 0.30 * t)
        return CGPoint(x: x, y: y)
    }

    private func belt(size: CGSize) -> some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: reduceMotion)) { context in
            Canvas { ctx, canvasSize in
                let start = CGPoint(x: 0, y: canvasSize.height * 0.86)
                let end = CGPoint(x: canvasSize.width, y: canvasSize.height * 0.50)
                var band = Path()
                band.move(to: start)
                band.addLine(to: end)
                ctx.stroke(band, with: .color(.secondary.opacity(0.35)), style: StrokeStyle(lineWidth: 16, lineCap: .round))
                // slats
                let phase = reduceMotion ? 0 : context.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 1)
                let dx = end.x - start.x, dy = end.y - start.y
                let length = (dx * dx + dy * dy).squareRoot()
                let spacing: CGFloat = 14
                var d = CGFloat(phase) * spacing
                while d < length {
                    let t = d / length
                    let c = CGPoint(x: start.x + dx * t, y: start.y + dy * t)
                    var slat = Path()
                    slat.move(to: CGPoint(x: c.x - 1, y: c.y - 7))
                    slat.addLine(to: CGPoint(x: c.x + 1, y: c.y + 7))
                    ctx.stroke(slat, with: .color(.primary.opacity(0.12)), lineWidth: 1.5)
                    d += spacing
                }
            }
        }
        .allowsHitTesting(false)
    }

    // MARK: Pieces

    private func tone(_ level: DevOpsLevel) -> Color {
        if level.isHeld { return .rpUnhealthy }
        switch level.status {
        case "done": return .rpHealthy
        case "partial": return .rpGate
        default: return .rpNeutral
        }
    }

    private func station(_ level: DevOpsLevel, at p: CGPoint, size: CGSize) -> some View {
        let archH = size.height * 0.36
        return StationView(
            level: level, tone: tone(level), isSelected: selected == level.n,
            archSize: CGSize(width: size.width * 0.095, height: archH)
        ) {
            selected = selected == level.n ? nil : level.n
        }
        .position(x: p.x, y: p.y - archH / 2 - 8)
    }

    private func parcel(at p: CGPoint, held: Bool) -> some View {
        VStack(spacing: 1) {
            if held {
                Text("HOLD")
                    .font(.system(size: 7, weight: .heavy, design: .monospaced))
                    .padding(.horizontal, 3)
                    .background(Color.rpUnhealthy, in: .rect(cornerRadius: 2))
                    .foregroundStyle(.white)
            }
            Text(version ?? "next")
                .font(.system(size: 8, weight: .semibold, design: .monospaced))
                .lineLimit(1)
                .padding(.horizontal, 4)
                .padding(.vertical, 2)
                .background(Color.rpInFlight, in: .rect(cornerRadius: 3))
                .foregroundStyle(.white)
        }
        .position(x: p.x - 22, y: p.y - 12)
        .animation(reduceMotion ? nil : .spring(duration: 0.6), value: p)
        .accessibilityLabel(held ? "Version \(version ?? "") held at this level" : "Version \(version ?? "") waiting here")
    }
}

/// An open arch: two posts and a rounded top. Original art, drawn here.
private struct ArchShape: Shape {
    func path(in rect: CGRect) -> Path {
        var p = Path()
        let r = rect.width / 2
        p.move(to: CGPoint(x: rect.minX, y: rect.maxY))
        p.addLine(to: CGPoint(x: rect.minX, y: rect.minY + r))
        p.addCurve(
            to: CGPoint(x: rect.maxX, y: rect.minY + r),
            control1: CGPoint(x: rect.minX, y: rect.minY - r * 0.3),
            control2: CGPoint(x: rect.maxX, y: rect.minY - r * 0.3)
        )
        p.addLine(to: CGPoint(x: rect.maxX, y: rect.maxY))
        return p
    }
}

private struct StationView: View {
    let level: DevOpsLevel
    let tone: Color
    let isSelected: Bool
    let archSize: CGSize
    let onTap: () -> Void

    var body: some View {
        Button(action: onTap) {
            VStack(spacing: 2) {
                disc
                arch
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Level \(level.n), \(level.name), \(level.isHeld ? "held" : level.status)")
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private var disc: some View {
        let fill: Color = isSelected ? tone : .clear
        let ink: Color = isSelected ? .white : tone
        return Text(verbatim: "\(level.n)")
            .font(.caption2.weight(.bold).monospacedDigit())
            .frame(width: 20, height: 20)
            .background(Circle().fill(fill))
            .overlay(Circle().stroke(tone, lineWidth: 1.5))
            .foregroundStyle(ink)
    }

    private var arch: some View {
        let style = StrokeStyle(lineWidth: isSelected ? 3 : 2, lineCap: .round)
        return ArchShape()
            .stroke(tone, style: style)
            .frame(width: archSize.width, height: archSize.height)
            .overlay(alignment: .bottom) {
                Text(level.verb.uppercased())
                    .font(.system(size: 7, weight: .semibold, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .fixedSize()
                    .offset(y: 11)
            }
    }
}
