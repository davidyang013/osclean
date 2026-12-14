import AppKit
import SwiftUI

/// 每日定时清理设置：复用 Go 侧已有的 launchd LaunchAgent。
struct ScheduleView: View {
    @EnvironmentObject private var store: AppStore
    @State private var timeText = "03:30"
    @State private var groupsText = ""
    @State private var isBusy = false

    private var status: ScheduleStatus? { store.schedule }
    private var enabled: Bool { status?.enabled ?? false }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                header
                settingsCard
                if status?.stale == true { staleBanner }
                statusCard
                actionRow
                noteCard
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .task {
            await store.refreshSchedule()
            syncFields()
        }
        .onChange(of: status?.time) { _, _ in syncFields() }
    }

    private func syncFields() {
        timeText = status?.time ?? "03:30"
        groupsText = (status?.groups ?? []).joined(separator: ",")
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("计划任务")
                .font(.system(size: 21, weight: .semibold))
            Text("每天自动清理一次，默认只清「安全」级项目。")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
        }
    }

    private var settingsCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("每日自动清理")
                    .font(.system(size: 13, weight: .semibold))
                Spacer()
                Toggle("", isOn: Binding(
                    get: { enabled },
                    set: { newValue in
                        store.scheduleTime = timeText
                        store.scheduleGroups = groupsText
                        Task { await store.setScheduleEnabled(newValue) }
                    }
                ))
                .toggleStyle(.switch)
                .disabled(isBusy)
            }
            HStack(spacing: 10) {
                Text("每天")
                    .font(.system(size: 12))
                TextField("HH:MM", text: $timeText)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 90)
                Text("执行")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                Spacer()
            }
            HStack(spacing: 10) {
                Text("分组白名单")
                    .font(.system(size: 12))
                TextField("留空 = 全部安全类别", text: $groupsText)
                    .textFieldStyle(.roundedBorder)
            }
            Text("时间格式 HH:MM，例如 03:30；白名单用逗号分隔，例如 logs,caches。")
                .font(.system(size: 10.5))
                .foregroundStyle(.tertiary)
        }
        .card(padding: 14)
    }

    private var staleBanner: some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.orange)
            Text("定时任务指向旧的 App 位置，可能已失效。请点「重新安装」。")
                .font(.system(size: 11))
            Spacer()
        }
        .padding(10)
        .background(Color.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 8))
    }

    private var statusCard: some View {
        VStack(alignment: .leading, spacing: 8) {
            statusRow("状态", status?.state.map { stateLabel($0) } ?? "未安装")
            if let at = status?.lastRunAt {
                statusRow("上次执行", "\(at) · 释放 \(ByteFormat.string(status?.lastFreed ?? 0))")
            } else {
                statusRow("上次执行", "从未执行")
            }
            statusRow("下次执行", status?.nextRunAt ?? "—")
            HStack {
                Text("日志")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .frame(width: 64, alignment: .leading)
                if let log = status?.logPath {
                    Button(log) {
                        NSWorkspace.shared.open(URL(fileURLWithPath: log))
                    }
                    .buttonStyle(.link)
                    .font(.system(size: 10.5))
                    .lineLimit(1)
                    .truncationMode(.middle)
                } else {
                    Text("—").font(.system(size: 11))
                }
            }
        }
        .card(padding: 14)
    }

    private func statusRow(_ label: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(label)
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .frame(width: 64, alignment: .leading)
            Text(value)
                .font(.system(size: 11))
            Spacer()
        }
    }

    private func stateLabel(_ state: String) -> String {
        switch state {
        case "enabled": return "已安装并加载"
        case "disabled": return "已安装但未加载"
        default: return "未安装"
        }
    }

    private var actionRow: some View {
        HStack(spacing: 9) {
            Button {
                isBusy = true
                Task {
                    store.scheduleTime = timeText
                    store.scheduleGroups = groupsText
                    try? await store.installSchedule()
                    isBusy = false
                }
            } label: {
                Label(status?.installed == true ? "重新安装" : "安装", systemImage: "square.and.arrow.down")
                    .frame(maxWidth: .infinity)
            }
            Button {
                isBusy = true
                Task {
                    await store.runScheduleNow()
                    isBusy = false
                }
            } label: {
                Label("立即执行一次", systemImage: "play.fill")
                    .frame(maxWidth: .infinity)
            }
            Button(role: .destructive) {
                isBusy = true
                Task {
                    try? await store.uninstallSchedule()
                    isBusy = false
                }
            } label: {
                Label("卸载", systemImage: "trash")
                    .frame(maxWidth: .infinity)
            }
            .disabled(status?.installed != true)
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
        .disabled(isBusy || !store.cliAvailable)
    }

    private var noteCard: some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "info.circle.fill")
                .foregroundStyle(.blue)
            Text("定时清理只处理缓存、日志这类系统会自动重建的安全项；「谨慎」和「危险」级永远不会自动清理。执行结果会写入清理历史。")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            Spacer()
        }
        .card(padding: 12)
    }
}
