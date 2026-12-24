import PCNKit
import SwiftUI

/// The sign of a device or a job, 10 points in size: each state has its own shape and color.
struct StateMark: View {
    static let size: CGFloat = 10

    let mark: Mark

    init(_ mark: Mark) { self.mark = mark }

    var body: some View {
        let color = Palette.color(for: mark)
        Group {
            switch mark {
            case .computing:
                Circle().fill(color).padding(1)
            case .failed:
                Strokes(lines: [[CGPoint(x: 1.5, y: 1.5), CGPoint(x: 8.5, y: 8.5)], [CGPoint(x: 8.5, y: 1.5), CGPoint(x: 1.5, y: 8.5)]])
                    .stroke(color, style: Self.stroke(2))
            case .special:
                Diamond().fill(color)
            case .done:
                Strokes(lines: [[CGPoint(x: 1, y: 5.5), CGPoint(x: 3.8, y: 8.3), CGPoint(x: 9, y: 2)]])
                    .stroke(color, style: Self.stroke(1.8))
            case .paused:
                HStack(spacing: 2) {
                    Rectangle().fill(color).frame(width: 2.5, height: 9)
                    Rectangle().fill(color).frame(width: 2.5, height: 9)
                }
            case .waiting, .away:
                Circle().strokeBorder(color, lineWidth: 1.5).padding(1)
            }
        }
        .frame(width: Self.size, height: Self.size)
        // The words beside it say the same; VoiceOver skips the drawing.
        .accessibilityHidden(true)
    }

    private static func stroke(_ width: CGFloat) -> StrokeStyle {
        StrokeStyle(lineWidth: width, lineCap: .round, lineJoin: .round)
    }

    /// Lines through points given in the mark's own size.
    private struct Strokes: Shape {
        let lines: [[CGPoint]]

        func path(in rect: CGRect) -> Path {
            var path = Path()
            for line in lines { path.addLines(line) }
            return path
        }
    }

    private struct Diamond: Shape {
        func path(in rect: CGRect) -> Path {
            var path = Path()
            path.addLines([CGPoint(x: rect.midX, y: rect.minY), CGPoint(x: rect.maxX, y: rect.midY),
                           CGPoint(x: rect.midX, y: rect.maxY), CGPoint(x: rect.minX, y: rect.midY)])
            path.closeSubpath()
            return path
        }
    }
}
