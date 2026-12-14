import SwiftUI

struct RootView: View {
    @EnvironmentObject private var store: AppStore
    @State private var selection: SidebarItem = .overview

    var body: some View {
        NavigationSplitView {
            SidebarView(selection: $selection)
        } detail: {
            detailView
                .toolbar {
                    ToolbarItem(placement: .primaryAction) {
                        Button {
                            store.scan()
                        } label: {
                            Label("重新扫描", systemImage: "arrow.clockwise")
                        }
                        .help("重新扫描所有位置（⌘R）")
                        .disabled(store.isScanning || !store.cliAvailable)
                    }
                    ToolbarItem(placement: .automatic) {
                        if store.isScanning {
                            ProgressView().controlSize(.small)
                        }
                    }
                }
        }
        .task {
            selection = .overview
            store.refreshDisk()
            if store.targets.isEmpty {
                store.scan()
            }
        }
        .sheet(isPresented: $store.showConfirmSheet) {
            ConfirmCleanSheet()
                .environmentObject(store)
        }
        .sheet(isPresented: $store.showOutcomes) {
            CleanOutcomeSheet()
                .environmentObject(store)
        }
        .sheet(isPresented: $store.showIMOutput) {
            TextSheet(title: "微信 / 飞书 清理结果", text: store.imOutput ?? "")
                .environmentObject(store)
        }
        .sheet(isPresented: $store.showDupesOutput) {
            TextSheet(title: "重复文件回收结果", text: store.dupesOutput ?? "")
        }
        .sheet(isPresented: $store.showDoctor) {
            TextSheet(title: "osclean doctor", text: store.doctorText ?? "")
        }
        .sheet(isPresented: $store.showPermissionDetails) {
            PermissionDetailSheet()
                .environmentObject(store)
        }
        .alert("出错了", isPresented: $store.showError) {
            Button("好") { store.errorMessage = nil }
        } message: {
            Text(store.errorMessage ?? "未知错误")
        }
        .overlay {
            if store.isCleaning {
                CleaningOverlay()
            }
        }
    }

    @ViewBuilder
    private var detailView: some View {
        switch selection {
        case .overview:
            OverviewView(selection: $selection)
        case .all:
            CleanView(group: nil)
        case .group(let id):
            if id == "im" {
                IMView()
            } else {
                CleanView(group: id)
            }
        case .dupes:
            DupesView()
        case .analyze:
            AnalyzeView()
        case .schedule:
            ScheduleView()
        case .history:
            HistoryView()
        case .about:
            AboutView()
        }
    }
}

// MARK: - 侧栏

struct SidebarView: View {
    @EnvironmentObject private var store: AppStore
    @Binding var selection: SidebarItem

    var body: some View {
        List(selection: $selection) {
            Section {
                row(.overview, title: "概览", icon: "rectangle.grid.2x2", bytes: 0, count: 0)
            } header: {
                Text("总览")
            }

            Section {
                row(.all, title: "全部项目", icon: "sparkles", bytes: store.cleanableTotal,
                    count: store.cleanableTargets.count)
                ForEach(AppStore.groups) { group in
                    row(
                        .group(group.id),
                        title: group.title,
                        icon: group.systemImage,
                        bytes: store.bytes(in: group.id),
                        count: store.targets(in: group.id).filter { !$0.missing && !$0.isReportOnly }.count
                    )
                }
            } header: {
                Text("清理")
            }

            Section {
                row(.dupes, title: "重复文件", icon: "doc.on.doc", bytes: 0, count: 0)
                row(.analyze, title: "空间分析", icon: "chart.bar.xaxis", bytes: 0, count: 0)
                row(.schedule, title: "计划任务", icon: "calendar.badge.clock", bytes: 0, count: 0)
                row(.history, title: "历史记录", icon: "clock.arrow.circlepath", bytes: 0, count: 0)
            } header: {
                Text("工具")
            }

            Section {
                row(.about, title: "关于 osclean", icon: "info.circle", bytes: 0, count: 0)
            }
        }
        .listStyle(.sidebar)
        .navigationSplitViewColumnWidth(min: 208, ideal: 228, max: 280)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            footer
        }
    }

    private func row(_ item: SidebarItem, title: String, icon: String, bytes: Int64, count: Int) -> some View {
        HStack(spacing: 8) {
            Image(systemName: icon)
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
                .frame(width: 17)
            Text(title)
                .font(.system(size: 12.5))
                .lineLimit(1)
            Spacer(minLength: 4)
            if bytes > 0 {
                Text(ByteFormat.string(bytes))
                    .font(.system(size: 10.5))
                    .monospacedDigit()
                    .foregroundStyle(.tertiary)
            } else if count > 0 {
                Text("\(count)")
                    .font(.system(size: 10.5))
                    .monospacedDigit()
                    .foregroundStyle(.tertiary)
            }
        }
        .tag(item)
    }

    private var footer: some View {
        VStack(alignment: .leading, spacing: 7) {
            Divider()
            DiskBar(disk: store.disk, compact: true)
                .padding(.horizontal, 13)
            HStack(spacing: 5) {
                if store.isScanning {
                    ProgressView().controlSize(.mini)
                    Text(store.scanTotal > 0
                         ? "扫描中 \(store.scannedCount)/\(store.scanTotal)"
                         : "扫描中…")
                } else if !store.targets.isEmpty {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 9))
                        .foregroundStyle(.green)
                    Text("已扫描 \(store.targets.count) 项")
                } else {
                    Text("等待扫描")
                }
                Spacer()
                if !store.cliAvailable {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.system(size: 9))
                        .foregroundStyle(.orange)
                }
            }
            .font(.system(size: 9.5))
            .foregroundStyle(.tertiary)
            .padding(.horizontal, 15)
            .padding(.bottom, 9)
        }
        .background(.bar)
    }
}

// MARK: - 清理主视图

struct CleanView: View {
    @EnvironmentObject private var store: AppStore
    let group: String?

    private var groupInfo: CleanGroupInfo? {
        group.flatMap { id in AppStore.groups.first { $0.id == id } }
    }

    private var scoped: [CleanTarget] {
        group.map { store.targets(in: $0) } ?? store.targets
    }

    private var visible: [CleanTarget] {
        store.hideMissing ? scoped.filter { !$0.missing } : scoped
    }

    private var totals: (all: Int64, safe: Int64, caution: Int64, danger: Int64) {
        var result: (all: Int64, safe: Int64, caution: Int64, danger: Int64) = (0, 0, 0, 0)
        for target in visible where !target.isReportOnly && !target.missing {
            result.all += target.bytes
            switch target.riskLevel {
            case .safe: result.safe += target.bytes
            case .caution: result.caution += target.bytes
            case .danger: result.danger += target.bytes
            }
        }
        return result
    }

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    header
                    if !store.cliAvailable {
                        CLIMissingBanner()
                    }
                    if !store.permissionIssues.isEmpty {
                        PermissionBanner(
                            userIssues: store.userPermissionIssues,
                            sudoIssues: store.sudoPermissionIssues,
                            onOpenSettings: { store.openFullDiskAccessSettings() },
                            onRescan: { store.scan() },
                            onShowDetails: { store.showPermissionDetails = true }
                        )
                    }
                    if store.isScanning {
                        ScanBanner(done: store.scannedCount, total: store.scanTotal) {
                            store.cancelScan()
                        }
                    }
                    statsRow
                    diskCard

                    if visible.isEmpty {
                        if store.isScanning {
                            EmptyHint(systemImage: "sparkles", title: "正在扫描…",
                                      message: "大目录可能需要一点时间，结果会逐条出现。")
                        } else {
                            EmptyHint(systemImage: "checkmark.circle", title: "没有需要清理的内容",
                                      message: group == nil ? "磁盘很干净，或者当前没有可读的缓存目录。" : "这个分组下暂时没有内容。")
                        }
                    } else if group == nil {
                        ForEach(AppStore.groups) { info in
                            let items = visible.filter { $0.group == info.id }
                            if !items.isEmpty {
                                TargetSection(groupInfo: info, targets: items)
                            }
                        }
                    } else {
                        TargetSection(groupInfo: groupInfo, targets: visible, showHeader: false)
                    }

                    footnote
                }
                .padding(20)
            }

            bottomBar
        }
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private var header: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                Text(groupInfo?.title ?? "磁盘清理")
                    .font(.system(size: 21, weight: .semibold))
                Text(subtitle)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Toggle("含需显式选择项", isOn: $store.includeOptIn)
                .toggleStyle(.checkbox)
                .font(.system(size: 10.5))
                .foregroundStyle(.secondary)
                .help("包括 Docker、iOS 备份、旧下载等需要显式启用的项目；首次扫描默认不读取，避免无关的权限弹窗。")
                .onChange(of: store.includeOptIn) { _, _ in
                    store.scan(resetSelection: true)
                }
            Toggle("显示未找到", isOn: $store.hideMissing.inverted)
                .toggleStyle(.checkbox)
                .font(.system(size: 10.5))
                .foregroundStyle(.secondary)
            Button("全选安全项") { store.selectSafe() }
                .buttonStyle(.link)
                .font(.system(size: 10.5))
            Button("取消全选") { store.clearSelection() }
                .buttonStyle(.link)
                .font(.system(size: 10.5))
        }
    }

    private var subtitle: String {
        if let groupInfo {
            return "\(groupInfo.title)级别的可回收空间，勾选后统一清理。"
        }
        return "只扫描不删除。所有删除路径都在内置白名单内，危险项目需要额外确认。"
    }

    private var statsRow: some View {
        HStack(spacing: 11) {
            StatCard(
                title: "可回收",
                value: ByteFormat.string(totals.all),
                subtitle: "\(visible.filter { !$0.isReportOnly && !$0.missing }.count) 个可清理项目",
                systemImage: "sparkles",
                tint: .accentColor
            )
            StatCard(
                title: "安全",
                value: ByteFormat.string(totals.safe),
                subtitle: "自动重建，默认勾选",
                systemImage: "checkmark.shield.fill",
                tint: .green
            )
            StatCard(
                title: "谨慎",
                value: ByteFormat.string(totals.caution),
                subtitle: "会丢窗口状态或需重新下载",
                systemImage: "exclamationmark.triangle.fill",
                tint: .orange
            )
            StatCard(
                title: "危险",
                value: ByteFormat.string(totals.danger),
                subtitle: "可能删除用户数据",
                systemImage: "exclamationmark.octagon.fill",
                tint: .red
            )
        }
    }

    private var diskCard: some View {
        HStack(alignment: .center, spacing: 18) {
            DiskBar(disk: store.disk)
                .frame(maxWidth: 420)
            Spacer()
            if !store.targets.isEmpty {
                VStack(alignment: .trailing, spacing: 2) {
                    Text("上次扫描 \(store.scanDurationText)")
                        .font(.system(size: 10))
                        .foregroundStyle(.tertiary)
                    if !store.cliVersion.isEmpty {
                        Text("osclean \(store.cliVersion)")
                            .font(.system(size: 10))
                            .foregroundStyle(.tertiary)
                    }
                }
            }
            Button {
                store.scan()
            } label: {
                Label("重新扫描", systemImage: "arrow.clockwise")
            }
            .disabled(store.isScanning || !store.cliAvailable)
        }
        .card(padding: 14)
    }

    private var footnote: some View {
        HStack(spacing: 6) {
            Image(systemName: "lock.shield")
                .font(.system(size: 9))
            Text("白名单路径 · 拒绝符号链接 · 拒绝路径逃逸 · 清理后重新测量真实释放量")
                .font(.system(size: 9.5))
        }
        .foregroundStyle(.tertiary)
        .padding(.top, 2)
    }

    private var bottomBar: some View {
        HStack(spacing: 12) {
            Image(systemName: store.selectedIDs.isEmpty ? "circle.dashed" : "checkmark.circle.fill")
                .foregroundStyle(store.selectedIDs.isEmpty ? Color.secondary : Color.green)
            Text("已选 \(store.selectedTargets.count) 项")
                .font(.system(size: 12, weight: .medium))
            Text("预计释放 \(ByteFormat.string(store.selectedBytes))")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(store.selectedBytes > 0 ? .primary : .secondary)
                .monospacedDigit()

            if store.selectedDangerCount > 0 {
                Label("\(store.selectedDangerCount) 项危险", systemImage: "exclamationmark.octagon.fill")
                    .font(.system(size: 10.5, weight: .medium))
                    .foregroundStyle(.red)
            }
            if store.selectedSudoCount > 0 {
                Label("\(store.selectedSudoCount) 项需要管理员", systemImage: "lock.fill")
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button("清理所选…") {
                store.requestClean()
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(store.selectedIDs.isEmpty || store.isCleaning)
            .keyboardShortcut(.return, modifiers: .command)
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 12)
        .background(.bar)
        .overlay(alignment: .top) { Divider() }
    }
}

// MARK: - 分组区块

struct TargetSection: View {
    @EnvironmentObject private var store: AppStore
    let groupInfo: CleanGroupInfo?
    let targets: [CleanTarget]
    var showHeader: Bool = true

    private var total: Int64 {
        targets.filter { !$0.isReportOnly && !$0.missing }.reduce(0) { $0 + $1.bytes }
    }

    private var selectableIDs: [String] {
        targets.filter(\.selectable).map(\.id)
    }

    private var allSelected: Bool {
        !selectableIDs.isEmpty && selectableIDs.allSatisfy { store.selectedIDs.contains($0) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if showHeader, let groupInfo {
                HStack(spacing: 7) {
                    Image(systemName: groupInfo.systemImage)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(.secondary)
                    Text(groupInfo.title)
                        .font(.system(size: 12, weight: .semibold))
                    Text(ByteFormat.string(total))
                        .font(.system(size: 10.5))
                        .foregroundStyle(.tertiary)
                        .monospacedDigit()
                    Spacer()
                    Button(allSelected ? "取消全选" : "全选") {
                        if allSelected {
                            store.deselectAll(in: groupInfo.id)
                        } else {
                            store.selectAll(in: groupInfo.id)
                        }
                    }
                    .buttonStyle(.link)
                    .font(.system(size: 10.5))
                }
                .padding(.horizontal, 14)
                .padding(.top, 11)
                .padding(.bottom, 7)

                Divider().padding(.horizontal, 14)
            }

            ForEach(Array(targets.enumerated()), id: \.element.id) { index, target in
                TargetRow(target: target)
                if index < targets.count - 1 {
                    Divider().padding(.leading, 44).padding(.trailing, 14)
                }
            }
        }
        .card(padding: 0)
    }
}

// MARK: - 目标行

struct TargetRow: View {
    @EnvironmentObject private var store: AppStore
    let target: CleanTarget
    @State private var hovering = false

    private var selected: Bool { store.isSelected(target) }

    var body: some View {
        Button {
            store.toggle(target)
        } label: {
            HStack(spacing: 11) {
                Image(systemName: checkboxSymbol)
                    .font(.system(size: 15, weight: .regular))
                    .foregroundStyle(checkboxColor)
                    .frame(width: 17)

                RiskBadge(risk: target.riskLevel, compact: true)
                    .frame(width: 18)

                VStack(alignment: .leading, spacing: 2.5) {
                    HStack(spacing: 5) {
                        Text(target.name)
                            .font(.system(size: 12.5, weight: .medium))
                            .foregroundStyle(target.missing ? .secondary : .primary)
                            .lineLimit(1)
                        if target.optin {
                            TagPill(text: "需显式选择", systemImage: "hand.raised.fill")
                        }
                        if target.sudo {
                            TagPill(text: "管理员", systemImage: "lock.fill", tint: .blue)
                        }
                        if target.isCommand {
                            TagPill(text: "命令", systemImage: "terminal.fill")
                        }
                        if target.isReportOnly {
                            TagPill(text: "仅统计", systemImage: "eye")
                        }
                        if target.missing {
                            TagPill(text: "未找到", systemImage: "questionmark.circle")
                        }
                    }
                    if !target.subtitle.isEmpty {
                        Text(target.subtitle)
                            .font(.system(size: 10.5))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    if let error = target.error, !error.isEmpty {
                        Text(error)
                            .font(.system(size: 10))
                            .foregroundStyle(.red)
                            .lineLimit(1)
                    }
                }

                Spacer(minLength: 10)

                VStack(alignment: .trailing, spacing: 2) {
                    Text(target.isCommand && target.bytes == 0
                         ? "命令"
                         : ByteFormat.string(target.bytes))
                        .font(.system(size: 12, weight: .medium, design: .rounded))
                        .monospacedDigit()
                        .foregroundStyle(target.bytes > 0 ? .primary : .secondary)
                    if target.files > 0 {
                        Text("\(CountFormat.string(target.files)) 个文件")
                            .font(.system(size: 9.5))
                            .foregroundStyle(.tertiary)
                            .monospacedDigit()
                    }
                }
                .frame(minWidth: 74, alignment: .trailing)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .contentShape(Rectangle())
            .background(rowBackground)
        }
        .buttonStyle(.plain)
        .disabled(!target.selectable)
        .onHover { hovering = $0 }
        .help(target.tooltip)
    }

    private var checkboxSymbol: String {
        if target.isReportOnly { return "minus.square" }
        return selected ? "checkmark.square.fill" : "square"
    }

    private var checkboxColor: Color {
        if !target.selectable { return Color.secondary.opacity(0.35) }
        return selected ? .accentColor : Color.secondary.opacity(0.55)
    }

    private var rowBackground: Color {
        if selected { return Color.accentColor.opacity(0.07) }
        if hovering && target.selectable { return Color.primary.opacity(0.035) }
        return .clear
    }
}

// MARK: - 确认与结果

struct ConfirmCleanSheet: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss
    @State private var acknowledgedDanger = false

    private var targets: [CleanTarget] { store.selectedTargets }
    private var dangerTargets: [CleanTarget] { targets.filter { $0.riskLevel == .danger } }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 9) {
                Image(systemName: "trash.circle.fill")
                    .font(.system(size: 26))
                    .foregroundStyle(.red)
                VStack(alignment: .leading, spacing: 2) {
                    Text("确认清理")
                        .font(.system(size: 17, weight: .semibold))
                    Text("共 \(targets.count) 项 · 预计释放 \(ByteFormat.string(store.selectedBytes))")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                }
            }

            Text("以下内容会被永久删除，操作不可撤销。缓存类内容会自动重建，个人数据不会。")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            ScrollView {
                VStack(spacing: 0) {
                    ForEach(Array(targets.enumerated()), id: \.element.id) { index, target in
                        HStack(spacing: 8) {
                            RiskBadge(risk: target.riskLevel, compact: true)
                            Text(target.name)
                                .font(.system(size: 11.5))
                                .lineLimit(1)
                            if target.sudo {
                                Image(systemName: "lock.fill")
                                    .font(.system(size: 8))
                                    .foregroundStyle(.tertiary)
                            }
                            Spacer()
                            Text(ByteFormat.string(target.bytes))
                                .font(.system(size: 11, weight: .medium))
                                .monospacedDigit()
                                .foregroundStyle(.secondary)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(index.isMultiple(of: 2) ? Color.primary.opacity(0.025) : .clear)
                    }
                }
            }
            .frame(height: 230)
            .background(
                RoundedRectangle(cornerRadius: 8)
                    .strokeBorder(Color.primary.opacity(0.08))
            )

            if !dangerTargets.isEmpty {
                VStack(alignment: .leading, spacing: 7) {
                    Label("包含 \(dangerTargets.count) 个危险项目", systemImage: "exclamationmark.octagon.fill")
                        .font(.system(size: 11.5, weight: .semibold))
                        .foregroundStyle(.red)
                    Text(dangerTargets.map(\.name).joined(separator: "、"))
                        .font(.system(size: 10.5))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                    Toggle("我确认这些内容删除后无法恢复", isOn: $acknowledgedDanger)
                        .toggleStyle(.checkbox)
                        .font(.system(size: 11))
                }
                .padding(10)
                .background(
                    RoundedRectangle(cornerRadius: 8)
                        .fill(Color.red.opacity(0.06))
                )
            }

            if store.selectedSudoCount > 0 {
                Label("\(store.selectedSudoCount) 项需要管理员权限，会弹出系统授权窗口", systemImage: "lock.shield.fill")
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
            }

            HStack {
                if store.selectedDangerCount == 0 {
                    Text("建议先退出微信 / 飞书再清理对应缓存。")
                        .font(.system(size: 10))
                        .foregroundStyle(.tertiary)
                }
                Spacer()
                Button("取消") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button {
                    Task { await store.performClean() }
                } label: {
                    Label("清理 \(ByteFormat.string(store.selectedBytes))", systemImage: "trash")
                }
                .buttonStyle(.borderedProminent)
                .tint(.red)
                .keyboardShortcut(.defaultAction)
                .disabled(!dangerTargets.isEmpty && !acknowledgedDanger)
            }
        }
        .padding(22)
        .frame(width: 600)
    }
}

struct CleanOutcomeSheet: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                Image(systemName: store.hasOutcomeFailures ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                    .font(.system(size: 30))
                    .foregroundStyle(store.hasOutcomeFailures ? .orange : .green)
                VStack(alignment: .leading, spacing: 2) {
                    Text("本次释放 \(ByteFormat.string(store.lastFreed))")
                        .font(.system(size: 19, weight: .semibold))
                    Text(store.hasOutcomeFailures ? "部分项目未能清理，详情见下。" : "清理已完成，释放量来自清理前后重新测量。")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                }
            }

            ScrollView {
                VStack(spacing: 0) {
                    ForEach(store.outcomes) { outcome in
                        HStack(spacing: 8) {
                            Image(systemName: symbol(for: outcome))
                                .font(.system(size: 11))
                                .foregroundStyle(color(for: outcome))
                                .frame(width: 15)
                            Text(outcome.name)
                                .font(.system(size: 11.5))
                                .lineLimit(1)
                            Spacer()
                            Text(detail(for: outcome))
                                .font(.system(size: 10.5))
                                .foregroundStyle(.secondary)
                                .lineLimit(2)
                                .multilineTextAlignment(.trailing)
                                .frame(maxWidth: 280, alignment: .trailing)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                    }
                }
            }
            .frame(height: 250)

            HStack {
                Spacer()
                Button("完成") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(22)
        .frame(width: 600)
    }

    private func symbol(for outcome: CleanOutcome) -> String {
        switch outcome.status {
        case .freed: return "checkmark.circle.fill"
        case .skipped: return "minus.circle"
        case .failed: return "xmark.octagon.fill"
        }
    }

    private func color(for outcome: CleanOutcome) -> Color {
        switch outcome.status {
        case .freed: return .green
        case .skipped: return .secondary
        case .failed: return .red
        }
    }

    private func detail(for outcome: CleanOutcome) -> String {
        if let error = outcome.error { return error }
        if let skip = outcome.skip { return skip }
        return "释放 " + ByteFormat.string(outcome.freed)
    }
}

// MARK: - 通用弹窗

struct TextSheet: View {
    let title: String
    let text: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title)
                .font(.system(size: 15, weight: .semibold))
            ScrollView {
                Text(text.isEmpty ? "（无输出）" : text)
                    .font(.system(size: 11, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(10)
            .background(
                RoundedRectangle(cornerRadius: 8)
                    .fill(Color(nsColor: .textBackgroundColor))
            )
            .frame(height: 340)

            HStack {
                Spacer()
                Button("关闭") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 660)
    }
}

struct CleaningOverlay: View {
    var body: some View {
        ZStack {
            Color.black.opacity(0.22)
                .ignoresSafeArea()
            VStack(spacing: 12) {
                ProgressView()
                    .controlSize(.large)
                Text("正在清理…")
                    .font(.system(size: 13, weight: .medium))
                Text("涉及系统日志时会弹出管理员授权窗口")
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 34)
            .padding(.vertical, 26)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
            .shadow(radius: 24, y: 8)
        }
        .contentShape(Rectangle())
    }
}

struct PermissionBanner: View {
    let userIssues: [CleanTarget]
    let sudoIssues: [CleanTarget]
    let onOpenSettings: () -> Void
    let onRescan: () -> Void
    let onShowDetails: () -> Void

    private var allIssues: [CleanTarget] { userIssues + sudoIssues }

    private var title: String {
        if !userIssues.isEmpty {
            return "\(userIssues.count) 个位置需要完全磁盘访问权限"
        }
        return "\(sudoIssues.count) 个系统位置需要管理员权限才能统计"
    }

    private var reason: String? {
        (userIssues.first?.error ?? sudoIssues.first?.error).flatMap { $0.isEmpty ? nil : $0 }
    }

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "lock.trianglebadge.exclamationmark.fill")
                .font(.system(size: 14))
                .foregroundStyle(.orange)
                .padding(.top, 1)
            VStack(alignment: .leading, spacing: 4) {
                Text(title)
                    .font(.system(size: 11.5, weight: .semibold))
                Text(summary)
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                if let reason {
                    Text(reason)
                        .font(.system(size: 9.5, design: .monospaced))
                        .foregroundStyle(.tertiary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 6) {
                if !userIssues.isEmpty {
                    Button("去授权") { onOpenSettings() }
                        .controlSize(.small)
                }
                Button("详情") { onShowDetails() }
                    .buttonStyle(.link)
                    .font(.system(size: 10))
                Button("重新扫描") { onRescan() }
                    .buttonStyle(.link)
                    .font(.system(size: 10))
            }
        }
        .padding(12)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Color.orange.opacity(0.08))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(Color.orange.opacity(0.18))
        )
    }

    private var summary: String {
        var parts: [String] = []
        if !userIssues.isEmpty {
            parts.append("受 TCC 保护的目录（\(userIssues.prefix(3).map(\.name).joined(separator: "、"))\(userIssues.count > 3 ? " 等" : "")）读不到，会显示为 0 B。授权后需要重启 App。")
        }
        if !sudoIssues.isEmpty {
            parts.append("另有 \(sudoIssues.count) 个系统位置（如 /private/var/folders）需要管理员权限，普通扫描只能显示部分大小；清理时会使用管理员权限。")
        }
        return parts.joined(separator: "\n")
    }
}

struct PermissionDetailSheet: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 9) {
                Image(systemName: "lock.trianglebadge.exclamationmark.fill")
                    .font(.system(size: 22))
                    .foregroundStyle(.orange)
                VStack(alignment: .leading, spacing: 2) {
                    Text("无法读取的位置")
                        .font(.system(size: 16, weight: .semibold))
                    Text("这些项目在扫描时不可读，显示为 0 B。它们仍会被内置白名单保护。")
                        .font(.system(size: 10.5))
                        .foregroundStyle(.secondary)
                }
            }

            ScrollView {
                VStack(spacing: 0) {
                    ForEach(Array(store.permissionIssues.enumerated()), id: \.element.id) { index, target in
                        HStack(alignment: .top, spacing: 8) {
                            Image(systemName: target.sudo ? "lock.fill" : "lock.shield.fill")
                                .font(.system(size: 10))
                                .foregroundStyle(target.sudo ? Color.secondary : Color.orange)
                                .frame(width: 15)
                                .padding(.top, 2)
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 5) {
                                    Text(target.name)
                                        .font(.system(size: 11.5, weight: .medium))
                                    if target.sudo {
                                        TagPill(text: "管理员", systemImage: "lock.fill", tint: .blue)
                                    }
                                }
                                if let path = target.paths.first {
                                    Text(path.prettyPath)
                                        .font(.system(size: 9.5, design: .monospaced))
                                        .foregroundStyle(.tertiary)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                if let error = target.error {
                                    Text(error)
                                        .font(.system(size: 9.5))
                                        .foregroundStyle(.secondary)
                                        .lineLimit(2)
                                }
                            }
                            Spacer()
                            Text(ByteFormat.string(target.bytes))
                                .font(.system(size: 10.5))
                                .monospacedDigit()
                                .foregroundStyle(.tertiary)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 7)
                        .background(index.isMultiple(of: 2) ? Color.primary.opacity(0.025) : .clear)
                    }
                }
            }
            .frame(height: 300)
            .background(
                RoundedRectangle(cornerRadius: 8)
                    .strokeBorder(Color.primary.opacity(0.08))
            )

            HStack {
                Button("打开完全磁盘访问设置") { store.openFullDiskAccessSettings() }
                Spacer()
                Button("关闭") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(22)
        .frame(width: 620)
    }
}

struct CLIMissingBanner: View {
    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 2) {
                Text("没有找到 osclean 命令行程序")
                    .font(.system(size: 11.5, weight: .medium))
                Text("请重新构建 App（make app），或在「关于 osclean」里手动指定可执行文件路径。")
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
            }
        }
        .padding(11)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 9)
                .fill(Color.orange.opacity(0.09))
        )
    }
}

// MARK: - 小工具

extension Binding where Value == Bool {
    var inverted: Binding<Bool> {
        Binding<Bool>(
            get: { !wrappedValue },
            set: { wrappedValue = !$0 }
        )
    }
}
