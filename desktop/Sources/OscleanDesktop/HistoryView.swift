import SwiftUI

/// 每次实际清理的结果与累计节省空间。
struct HistoryView: View {
    @EnvironmentObject private var store: AppStore
    @State private var filter: Filter = .all

    private enum Filter: String, CaseIterable, Identifiable {
        case all, schedule, manual
        var id: String { rawValue }
        var label: String {
            switch self {
            case .all: return "全部"
            case .schedule: return "定时"
            case .manual: return "手动"
            }
        }
    }

    private var summary: HistorySummary? { store.history?.summary }
    private var allEntries: [HistoryEntry] { store.history?.entries ?? [] }
    private var entries: [HistoryEntry] {
        switch filter {
        case .all: return allEntries
        case .schedule: return allEntries.filter { $0.trigger == "schedule" }
        case .manual: return allEntries.filter { $0.trigger != "schedule" }
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            content
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .task { await store.refreshHistory() }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 3) {
                    Text("历史记录")
                        .font(.system(size: 21, weight: .semibold))
                    if let since = summary?.since {
                        Text("自 \(String(since.prefix(10))) 开始记录")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                }
                Spacer()
                Picker("", selection: $filter) {
                    ForEach(Filter.allCases) { Text($0.label).tag($0) }
                }
                .pickerStyle(.segmented)
                .frame(width: 180)
                Button {
                    Task { await store.refreshHistory() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .help("刷新")
                .disabled(store.isRefreshingHistory)
            }
            if let s = summary {
                HStack(spacing: 24) {
                    StatCard(
                        title: "累计节省",
                        value: ByteFormat.string(s.totalFreed),
                        subtitle: "所有成功释放之和",
                        systemImage: "arrow.down.to.line",
                        tint: .green
                    )
                    StatCard(
                        title: "执行次数",
                        value: "\(s.runs)",
                        subtitle: "\(s.okRuns) 成功 · \(s.failedRuns) 失败",
                        systemImage: "number",
                        tint: .blue
                    )
                }
            }
        }
        .padding(20)
    }

    @ViewBuilder
    private var content: some View {
        if allEntries.isEmpty {
            EmptyHint(systemImage: "clock.arrow.circlepath",
                      title: "还没有清理记录",
                      message: "完成第一次清理后，这里会显示每次释放的空间与累计节省。")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if entries.isEmpty {
            EmptyHint(systemImage: "line.3.horizontal.decrease.circle",
                      title: "没有匹配的记录",
                      message: "换个筛选条件看看。")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            List {
                ForEach(entries) { entry in
                    VStack(alignment: .leading, spacing: 5) {
                        HStack(spacing: 8) {
                            Image(systemName: entry.ok ? "checkmark.circle.fill" : "xmark.octagon.fill")
                                .foregroundStyle(entry.ok ? .green : .red)
                            Text(entry.shortTime)
                                .font(.system(size: 11.5).monospacedDigit())
                            Text(entry.triggerLabel)
                                .font(.system(size: 10))
                                .foregroundStyle(.secondary)
                            Text(entry.kindLabel)
                                .font(.system(size: 11.5))
                            Text(entry.groupsLabel)
                                .font(.system(size: 10.5))
                                .foregroundStyle(.tertiary)
                            Spacer()
                            Text(ByteFormat.string(entry.freed))
                                .font(.system(size: 12, weight: .semibold).monospacedDigit())
                                .foregroundStyle(entry.ok ? .green : .orange)
                        }
                        if let error = entry.error, !error.isEmpty {
                            Text(error)
                                .font(.system(size: 10.5))
                                .foregroundStyle(.red)
                                .lineLimit(2)
                        }
                    }
                    .padding(.vertical, 4)
                }
            }
            .listStyle(.inset)
        }
    }
}
