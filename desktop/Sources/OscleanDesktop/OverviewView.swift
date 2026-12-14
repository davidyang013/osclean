import SwiftUI

/// 桌面版默认首页：汇总累计节省、磁盘状态、定时任务与最近清理记录。
struct OverviewView: View {
    @EnvironmentObject private var store: AppStore
    @Binding var selection: SidebarItem

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                header
                statsRow
                diskCard
                quickActions
                recentSection
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .task {
            await store.refreshOverview()
        }
    }

    private var summary: HistorySummary? { store.history?.summary }
    private var entries: [HistoryEntry] { store.history?.entries ?? [] }

    private var greeting: String {
        let hour = Calendar.current.component(.hour, from: Date())
        switch hour {
        case 5..<11: return "早上好"
        case 11..<14: return "中午好"
        case 14..<18: return "下午好"
        default: return "晚上好"
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("\(greeting) 👋")
                .font(.system(size: 21, weight: .semibold))
            Text(store.targets.isEmpty
                 ? "还没有扫描结果，点右上角「重新扫描」开始。"
                 : "上次扫描 \(store.scanDurationText) · 共 \(store.targets.count) 项")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
        }
    }

    private var statsRow: some View {
        HStack(spacing: 11) {
            StatCard(
                title: "累计节省",
                value: ByteFormat.string(summary?.totalFreed ?? 0),
                subtitle: summary.map { "共 \($0.runs) 次清理" } ?? "还没有记录",
                systemImage: "arrow.down.to.line",
                tint: .green
            )
            .contentShape(Rectangle())
            .onTapGesture { selection = .history }

            StatCard(
                title: "上次清理",
                value: summary?.lastRunAt.map { String($0.prefix(16)) } ?? "—",
                subtitle: store.schedule?.lastRunAt.map { _ in "释放 \(ByteFormat.string(store.schedule?.lastFreed ?? 0))" } ?? "暂无",
                systemImage: "clock",
                tint: .blue
            )
            .contentShape(Rectangle())
            .onTapGesture { selection = .history }

            StatCard(
                title: "下次定时",
                value: store.schedule?.nextRunAt ?? "未开启",
                subtitle: store.schedule?.enabled == true ? "已开启 · 只清安全级" : "未开启",
                systemImage: "calendar.badge.clock",
                tint: .orange
            )
            .contentShape(Rectangle())
            .onTapGesture { selection = .schedule }
        }
    }

    private var diskCard: some View {
        HStack(alignment: .center, spacing: 18) {
            DiskBar(disk: store.disk)
                .frame(maxWidth: 420)
            Spacer()
            Button {
                store.scan()
            } label: {
                Label("重新扫描", systemImage: "arrow.clockwise")
            }
            .disabled(store.isScanning || !store.cliAvailable)
        }
        .card(padding: 14)
    }

    private var quickActions: some View {
        VStack(alignment: .leading, spacing: 9) {
            Text("快速操作")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(.secondary)
            HStack(spacing: 9) {
                Button {
                    store.scan()
                } label: {
                    Label("重新扫描", systemImage: "arrow.clockwise")
                        .frame(maxWidth: .infinity)
                }
                Button {
                    selection = .all
                    store.clearSelection()
                    store.selectSafe()
                    store.requestClean()
                } label: {
                    Label("清理安全项", systemImage: "checkmark.shield.fill")
                        .frame(maxWidth: .infinity)
                }
                .disabled(!store.cliAvailable)
                Button {
                    Task { await store.runScheduleNow() }
                } label: {
                    Label("立即执行定时", systemImage: "play.fill")
                        .frame(maxWidth: .infinity)
                }
                .disabled(store.isRunningSchedule || !store.cliAvailable)
                Button {
                    selection = .history
                } label: {
                    Label("查看历史", systemImage: "clock.arrow.circlepath")
                        .frame(maxWidth: .infinity)
                }
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
        }
    }

    private var recentSection: some View {
        VStack(alignment: .leading, spacing: 9) {
            HStack {
                Text("最近执行")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                Button("查看全部 →") { selection = .history }
                    .buttonStyle(.link)
                    .font(.system(size: 10.5))
            }
            if entries.isEmpty {
                EmptyHint(systemImage: "clock.arrow.circlepath",
                          title: "还没有清理记录",
                          message: "完成第一次清理后，这里会显示累计节省的空间。")
            } else {
                VStack(spacing: 0) {
                    ForEach(Array(entries.prefix(5))) { entry in
                        HStack(spacing: 8) {
                            Image(systemName: entry.ok ? "checkmark.circle.fill" : "xmark.octagon.fill")
                                .foregroundStyle(entry.ok ? .green : .red)
                            Text(entry.shortTime)
                                .font(.system(size: 11).monospacedDigit())
                            Text(entry.triggerLabel)
                                .font(.system(size: 10))
                                .foregroundStyle(.secondary)
                            Text(entry.kindLabel)
                                .font(.system(size: 11))
                            Text(entry.groupsLabel)
                                .font(.system(size: 10))
                                .foregroundStyle(.tertiary)
                            Spacer()
                            Text(ByteFormat.string(entry.freed))
                                .font(.system(size: 11, weight: .medium).monospacedDigit())
                                .foregroundStyle(entry.ok ? .green : .orange)
                        }
                        .padding(.vertical, 8)
                        .contentShape(Rectangle())
                        .onTapGesture { selection = .history }
                        if entry.id != entries.prefix(5).last?.id {
                            Divider()
                        }
                    }
                }
                .card(padding: 12)
            }
        }
    }
}
