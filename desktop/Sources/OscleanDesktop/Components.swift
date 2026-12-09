import SwiftUI

// MARK: - 颜色

extension Risk {
    var color: Color {
        switch self {
        case .safe: return .green
        case .caution: return .orange
        case .danger: return .red
        }
    }

    var symbol: String {
        switch self {
        case .safe: return "checkmark.shield.fill"
        case .caution: return "exclamationmark.triangle.fill"
        case .danger: return "exclamationmark.octagon.fill"
        }
    }
}

// MARK: - 卡片

struct CardBackground: ViewModifier {
    var padding: CGFloat = 16
    var highlighted: Bool = false

    func body(content: Content) -> some View {
        content
            .padding(padding)
            .background(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(Color(nsColor: .controlBackgroundColor))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(
                        highlighted ? Color.accentColor.opacity(0.45) : Color.primary.opacity(0.07),
                        lineWidth: highlighted ? 1.5 : 1
                    )
            )
    }
}

extension View {
    func card(padding: CGFloat = 16, highlighted: Bool = false) -> some View {
        modifier(CardBackground(padding: padding, highlighted: highlighted))
    }
}

// MARK: - 风险徽章

struct RiskBadge: View {
    let risk: Risk
    var compact: Bool = false

    var body: some View {
        HStack(spacing: 3) {
            Image(systemName: risk.symbol)
                .font(.system(size: compact ? 9 : 10, weight: .semibold))
            if !compact {
                Text(risk.label)
                    .font(.system(size: 10, weight: .semibold))
            }
        }
        .foregroundStyle(risk.color)
        .padding(.horizontal, compact ? 4 : 6)
        .padding(.vertical, 2)
        .background(
            Capsule().fill(risk.color.opacity(0.12))
        )
    }
}

struct TagPill: View {
    let text: String
    var systemImage: String?
    var tint: Color = .secondary

    var body: some View {
        HStack(spacing: 3) {
            if let systemImage {
                Image(systemName: systemImage).font(.system(size: 9, weight: .semibold))
            }
            Text(text).font(.system(size: 10, weight: .medium))
        }
        .foregroundStyle(tint)
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Capsule().fill(tint.opacity(0.1)))
    }
}

// MARK: - 统计卡

struct StatCard: View {
    let title: String
    let value: String
    var subtitle: String?
    var systemImage: String
    var tint: Color = .accentColor

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: systemImage)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(tint)
                Text(title)
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.secondary)
            }
            Text(value)
                .font(.system(size: 28, weight: .semibold, design: .rounded))
                .monospacedDigit()
                .lineLimit(1)
                .minimumScaleFactor(0.7)
            if let subtitle {
                Text(subtitle)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .card(padding: 14)
    }
}

// MARK: - 磁盘条

struct DiskBar: View {
    let disk: DiskInfo?
    var compact: Bool = false

    var body: some View {
        VStack(alignment: .leading, spacing: compact ? 6 : 8) {
            HStack(alignment: .firstTextBaseline) {
                Text(compact ? "磁盘" : "启动磁盘")
                    .font(.system(size: compact ? 10 : 11, weight: .medium))
                    .foregroundStyle(.secondary)
                Spacer()
                if let disk {
                    Text("\(ByteFormat.string(disk.free)) 可用 / \(ByteFormat.string(disk.total))")
                        .font(.system(size: compact ? 10 : 11, weight: .medium))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                } else {
                    Text("读取中…").font(.system(size: 10)).foregroundStyle(.tertiary)
                }
            }
            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule().fill(Color.primary.opacity(0.08))
                    Capsule()
                        .fill(
                            LinearGradient(
                                colors: [Color.accentColor, Color.accentColor.opacity(0.55)],
                                startPoint: .leading, endPoint: .trailing
                            )
                        )
                        .frame(width: max(3, geo.size.width * (disk?.usedRatio ?? 0)))
                }
            }
            .frame(height: compact ? 4 : 6)
            if let disk, !compact {
                Text("已用 \(ByteFormat.string(disk.used))（\(Int(disk.usedRatio * 100))%）")
                    .font(.system(size: 10))
                    .foregroundStyle(.tertiary)
            }
        }
    }
}

// MARK: - 进度横幅

struct ScanBanner: View {
    let done: Int
    let total: Int
    var onCancel: (() -> Void)?

    var body: some View {
        HStack(spacing: 10) {
            ProgressView().controlSize(.small)
            if total > 0 {
                Text("正在扫描 \(done) / \(total) 个位置…")
                    .font(.system(size: 12))
            } else {
                Text("正在扫描…")
                    .font(.system(size: 12))
            }
            Spacer()
            if let onCancel {
                Button("停止", action: onCancel)
                    .buttonStyle(.link)
                    .font(.system(size: 11))
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Color.accentColor.opacity(0.08))
        )
    }
}

// MARK: - 空状态

struct EmptyHint: View {
    let systemImage: String
    let title: String
    var message: String?

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: systemImage)
                .font(.system(size: 30, weight: .light))
                .foregroundStyle(.tertiary)
            Text(title)
                .font(.system(size: 13, weight: .medium))
            if let message {
                Text(message)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 360)
            }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 46)
    }
}
