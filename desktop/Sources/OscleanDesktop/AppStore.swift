import AppKit
import SwiftUI

// MARK: - 侧栏与分组

struct CleanGroupInfo: Identifiable, Hashable {
    let id: String
    let title: String
    let systemImage: String
}

enum SidebarItem: Hashable {
    case overview
    case all
    case group(String)
    case dupes
    case analyze
    case schedule
    case history
    case about
}

enum IMCleanAction: String, Identifiable {
    case cache
    case media
    case files
    case thumbs
    case hd
    case raw

    var id: String { rawValue }

    var flag: String {
        switch self {
        case .cache: return "--clean-cache"
        case .media: return "--all"
        case .files: return "--clean-files"
        case .thumbs: return "--clean-thumbs"
        case .hd: return "--clean-hd"
        case .raw: return "--clean-raw"
        }
    }

    var title: String {
        switch self {
        case .cache: return "清理缓存与日志"
        case .media: return "清理图片 / 视频 / 表情缓存"
        case .files: return "清理接收的文件"
        case .thumbs: return "删除可重建的缩略图"
        case .hd: return "删除可重建的高清副本"
        case .raw: return "删除视频原始档"
        }
    }

    var message: String {
        switch self {
        case .cache:
            return "缓存和日志删除后会自动重建，不影响聊天记录。"
        case .media:
            return "图片、视频、语音与表情的本地缓存会被删除，重新查看时按需下载；超出服务器保留期的旧文件将无法恢复。"
        case .files:
            return "聊天中接收的文档、压缩包会被永久删除，本地可能是唯一副本，无法恢复。"
        case .thumbs:
            return "只删除存在原图、可重新生成的缩略图。"
        case .hd:
            return "只删除存在原图的高清副本，重新查看时会再次下载。"
        case .raw:
            return "视频原始档删除后无法恢复，只能保留转码版，画质会永久降级。"
        }
    }

    var danger: Bool {
        switch self {
        case .files, .raw: return true
        default: return false
        }
    }
}

// MARK: - Store

@MainActor
final class AppStore: ObservableObject {
    static let groups: [CleanGroupInfo] = [
        .init(id: "logs", title: "系统日志", systemImage: "doc.text.magnifyingglass"),
        .init(id: "caches", title: "应用缓存", systemImage: "square.stack.3d.up.fill"),
        .init(id: "dev", title: "开发者缓存", systemImage: "hammer.fill"),
        .init(id: "system", title: "系统与快照", systemImage: "internaldrive"),
        .init(id: "trash", title: "废纸篓", systemImage: "trash"),
        .init(id: "media", title: "媒体与大文件", systemImage: "photo.on.rectangle.angled"),
        .init(id: "im", title: "微信 / 飞书", systemImage: "bubble.left.and.bubble.right.fill")
    ]

    // 扫描
    @Published private(set) var targets: [CleanTarget] = []
    @Published private(set) var isScanning = false
    @Published private(set) var scannedCount = 0
    @Published private(set) var scanTotal = 0
    @Published private(set) var scanDurationMs: Int64 = 0
    @Published private(set) var cliVersion = ""
    @Published var disk: DiskInfo?

    // 选择与清理
    @Published private(set) var selectedIDs: Set<String> = []
    @Published var showConfirmSheet = false
    @Published private(set) var isCleaning = false
    @Published private(set) var outcomes: [CleanOutcome] = []
    @Published var showOutcomes = false
    @Published var hideMissing = true
    @Published var includeOptIn = false
    @Published var showPermissionDetails = false

    // 提示
    @Published var errorMessage: String?
    @Published var showError = false

    // 微信 / 飞书
    @Published private(set) var imApps: [IMApp] = []
    @Published private(set) var isLoadingIM = false
    @Published private(set) var imLoaded = false
    @Published private(set) var imDerivedLoaded = false
    @Published private(set) var imBusyKey: String?
    @Published var imOutput: String?
    @Published var showIMOutput = false

    // 重复文件
    @Published var dupesPath = NSHomeDirectory() + "/Downloads"
    @Published var dupesMinSize = "1M"
    @Published private(set) var dupesReport: DupesReport?
    @Published private(set) var isScanningDupes = false
    @Published private(set) var isDeduping = false
    @Published var dupesOutput: String?
    @Published var showDupesOutput = false

    // 空间分析
    @Published var analyzePath = NSHomeDirectory()
    @Published var analyzeIncludeFiles = true
    @Published private(set) var analyzeReport: AnalyzeReport?
    @Published private(set) var isAnalyzing = false

    // 自检
    @Published var doctorText: String?
    @Published var showDoctor = false
    @Published private(set) var isRunningDoctor = false

    // 定时自动清理
    @Published var schedule: ScheduleStatus?
    @Published var isRefreshingSchedule = false
    @Published var isRunningSchedule = false
    @Published var scheduleTime = "03:30"
    @Published var scheduleGroups = ""

    // 清理历史与累计节省
    @Published var history: HistoryResponse?
    @Published var isRefreshingHistory = false

    // 内部
    private var targetMap: [String: CleanTarget] = [:]
    private var hasAutoSelected = false
    private var scanTask: Task<Void, Never>?

    @Published private(set) var cliPath = CoreClient.shared.cliPathDescription
    @Published private(set) var cliAvailable = CoreClient.shared.cliURL != nil

    var appVersion: String {
        (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? "0.1.0"
    }

    func refreshCLIInfo() {
        cliPath = CoreClient.shared.cliPathDescription
        cliAvailable = CoreClient.shared.cliURL != nil
    }

    func useCLI(_ url: URL?) {
        CoreClient.shared.setCLIOverride(url)
        refreshCLIInfo()
        if cliAvailable {
            scan(resetSelection: true)
        }
    }

    // MARK: 派生数据

    var cleanableTargets: [CleanTarget] {
        targets.filter { !$0.isReportOnly && !$0.missing }
    }

    var cleanableTotal: Int64 {
        cleanableTargets.reduce(0) { $0 + $1.bytes }
    }

    /// 扫描时因权限（通常是缺少完全磁盘访问）而读不到的项目。
    var permissionIssues: [CleanTarget] {
        targets.filter { target in
            guard let message = target.error, !message.isEmpty else { return false }
            let lower = message.lowercased()
            return lower.contains("operation not permitted")
                || lower.contains("permission denied")
                || message.contains("无权")
                || message.contains("权限")
        }
    }

    /// 需要「完全磁盘访问」的用户目录（TCC）。
    var userPermissionIssues: [CleanTarget] {
        permissionIssues.filter { !$0.sudo }
    }

    /// 需要管理员权限才能统计的系统位置。
    var sudoPermissionIssues: [CleanTarget] {
        permissionIssues.filter(\.sudo)
    }

    func bytes(forRisk risk: Risk) -> Int64 {
        cleanableTargets.filter { $0.riskLevel == risk }.reduce(0) { $0 + $1.bytes }
    }

    func targets(in group: String) -> [CleanTarget] {
        targets.filter { $0.group == group }
    }

    func bytes(in group: String) -> Int64 {
        targets(in: group)
            .filter { !$0.isReportOnly && !$0.missing }
            .reduce(0) { $0 + $1.bytes }
    }

    var selectedTargets: [CleanTarget] {
        targets.filter { selectedIDs.contains($0.id) }
    }

    var selectedBytes: Int64 {
        selectedTargets.reduce(0) { $0 + $1.bytes }
    }

    var selectedDangerCount: Int {
        selectedTargets.filter { $0.riskLevel == .danger }.count
    }

    var selectedSudoCount: Int {
        selectedTargets.filter(\.sudo).count
    }

    var selectedCommandCount: Int {
        selectedTargets.filter(\.isCommand).count
    }

    var lastFreed: Int64 {
        outcomes.reduce(0) { $0 + $1.freed }
    }

    var hasOutcomeFailures: Bool {
        outcomes.contains { $0.error != nil }
    }

    var scanDurationText: String {
        if scanDurationMs < 1000 { return "\(scanDurationMs) ms" }
        return String(format: "%.1f s", Double(scanDurationMs) / 1000)
    }

    // MARK: 扫描

    func scan(resetSelection: Bool = false) {
        guard !isScanning else { return }
        scanTask?.cancel()
        scanTask = Task { [weak self] in
            await self?.runScan(resetSelection: resetSelection)
        }
    }

    private func runScan(resetSelection: Bool) async {
        isScanning = true
        scannedCount = 0
        scanTotal = 0
        scanDurationMs = 0
        targetMap.removeAll()
        targets.removeAll()
        if resetSelection {
            selectedIDs.removeAll()
            hasAutoSelected = false
        }

        do {
            for try await event in CoreClient.shared.scanStream(includeOptIn: includeOptIn) {
                if event.start == true {
                    scanTotal = event.count ?? 0
                    if let version = event.version, !version.isEmpty {
                        cliVersion = version
                    }
                }
                if let item = event.item {
                    targetMap[item.id] = item
                    rebuildTargets()
                    if let completed = event.completed { scannedCount = completed }
                }
                if event.done == true, let duration = event.durationMs {
                    scanDurationMs = duration
                }
            }
            isScanning = false
            rebuildTargets()
            selectedIDs = selectedIDs.intersection(Set(targets.map(\.id)))
            if !hasAutoSelected {
                autoSelectSafe()
                hasAutoSelected = true
            }
            refreshDisk()
        } catch {
            isScanning = false
            if let core = error as? CoreError, core.isCancelled {
                // 用户主动停止，保留已扫描到的结果
            } else {
                present(error)
            }
        }
    }

    func cancelScan() {
        scanTask?.cancel()
        CoreClient.shared.cancelCurrent()
    }

    private func rebuildTargets() {
        let order = Dictionary(uniqueKeysWithValues: Self.groups.enumerated().map { ($1.id, $0) })
        targets = targetMap.values.sorted { lhs, rhs in
            let lo = order[lhs.group] ?? 99
            let ro = order[rhs.group] ?? 99
            if lo != ro { return lo < ro }
            if lhs.bytes != rhs.bytes { return lhs.bytes > rhs.bytes }
            return lhs.name < rhs.name
        }
    }

    private func autoSelectSafe() {
        selectedIDs = Set(
            targets
                .filter {
                    $0.risk == "safe"
                        && $0.selectable
                        && !$0.optin
                        && $0.group != "im"
                        && $0.bytes > 0
                }
                .map(\.id)
        )
    }

    // MARK: 选择

    func isSelected(_ target: CleanTarget) -> Bool {
        selectedIDs.contains(target.id)
    }

    func setSelection(_ target: CleanTarget, _ on: Bool) {
        guard target.selectable else { return }
        if on {
            selectedIDs.insert(target.id)
        } else {
            selectedIDs.remove(target.id)
        }
    }

    func toggle(_ target: CleanTarget) {
        setSelection(target, !isSelected(target))
    }

    func selectAll(in group: String?) {
        let pool = group.map { targets(in: $0) } ?? targets
        selectedIDs.formUnion(pool.filter(\.selectable).map(\.id))
    }

    func clearSelection() {
        selectedIDs.removeAll()
    }

    func deselectAll(in group: String) {
        selectedIDs.subtract(targets(in: group).map(\.id))
    }

    func selectSafe() {
        selectedIDs.formUnion(
            targets.filter { $0.risk == "safe" && $0.selectable && !$0.optin }.map(\.id)
        )
    }

    // MARK: 清理

    func requestClean() {
        guard !selectedTargets.isEmpty else { return }
        showConfirmSheet = true
    }

    func performClean() async {
        guard !isCleaning else { return }
        let selected = selectedTargets
        guard !selected.isEmpty else { return }

        showConfirmSheet = false
        isCleaning = true
        defer { isCleaning = false }

        let adminIDs = selected.filter(\.sudo).map(\.id)
        let userIDs = selected.filter { !$0.sudo }.map(\.id)
        var collected: [CleanOutcome] = []

        do {
            // 先处理需要管理员权限的项：用户取消授权时，普通清理尚未执行。
            if !adminIDs.isEmpty {
                collected += try await CoreClient.shared.clean(ids: adminIDs, admin: true)
            }
            if !userIDs.isEmpty {
                collected += try await CoreClient.shared.clean(ids: userIDs, admin: false)
            }
            outcomes = collected
            showOutcomes = true
            hasAutoSelected = false
            await runScan(resetSelection: true)
            await refreshHistory()
        } catch {
            if !collected.isEmpty {
                outcomes = collected
                showOutcomes = true
            }
            present(error)
        }
    }

    // MARK: 磁盘

    func refreshDisk() {
        let url = URL(fileURLWithPath: "/")
        let keys: Set<URLResourceKey> = [
            .volumeTotalCapacityKey,
            .volumeAvailableCapacityForImportantUsageKey
        ]
        guard let values = try? url.resourceValues(forKeys: keys),
              let total = values.volumeTotalCapacity,
              let free = values.volumeAvailableCapacityForImportantUsage
        else { return }
        disk = DiskInfo(total: Int64(total), free: Int64(free))
    }

    // MARK: 微信 / 飞书

    func loadIM(derived: Bool = false, force: Bool = false) {
        guard !isLoadingIM else { return }
        if imLoaded && !force && derived == imDerivedLoaded { return }
        isLoadingIM = true
        Task { [weak self] in
            guard let self else { return }
            do {
                let apps = try await CoreClient.shared.loadIM(derived: derived)
                self.imApps = apps
                self.imLoaded = true
                self.imDerivedLoaded = derived
            } catch {
                self.present(error)
            }
            self.isLoadingIM = false
        }
    }

    func cleanIM(app: IMApp, action: IMCleanAction) {
        guard imBusyKey == nil else { return }
        imBusyKey = app.key + action.rawValue
        Task { [weak self] in
            guard let self else { return }
            do {
                let output = try await CoreClient.shared.cleanIM(appKey: app.key, flag: action.flag)
                self.imOutput = output.isEmpty ? "已完成清理。" : output
                self.showIMOutput = true
                self.loadIM(derived: self.imDerivedLoaded, force: true)
                self.scan(resetSelection: false)
            } catch {
                self.present(error)
            }
            self.imBusyKey = nil
        }
    }

    func openFullDiskAccessSettings() {
        let raw = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"
        if let url = URL(string: raw) {
            NSWorkspace.shared.open(url)
        }
    }

    // MARK: 重复文件

    func scanDupes() {
        guard !isScanningDupes else { return }
        isScanningDupes = true
        Task { [weak self] in
            guard let self else { return }
            do {
                self.dupesReport = try await CoreClient.shared.scanDupes(
                    path: self.dupesPath, minSize: self.dupesMinSize
                )
            } catch {
                self.present(error)
            }
            self.isScanningDupes = false
        }
    }

    func dedupe() {
        guard !isDeduping else { return }
        isDeduping = true
        Task { [weak self] in
            guard let self else { return }
            do {
                let output = try await CoreClient.shared.dedupe(
                    path: self.dupesPath, minSize: self.dupesMinSize
                )
                self.dupesOutput = output
                self.showDupesOutput = true
                self.dupesReport = try await CoreClient.shared.scanDupes(
                    path: self.dupesPath, minSize: self.dupesMinSize
                )
            } catch {
                self.present(error)
            }
            self.isDeduping = false
        }
    }

    // MARK: 空间分析

    func analyze() {
        guard !isAnalyzing else { return }
        isAnalyzing = true
        Task { [weak self] in
            guard let self else { return }
            do {
                self.analyzeReport = try await CoreClient.shared.analyze(
                    path: self.analyzePath, includeFiles: self.analyzeIncludeFiles
                )
            } catch {
                self.present(error)
            }
            self.isAnalyzing = false
        }
    }

    // MARK: 自检

    func runDoctor() {
        guard !isRunningDoctor else { return }
        isRunningDoctor = true
        Task { [weak self] in
            guard let self else { return }
            do {
                self.doctorText = try await CoreClient.shared.doctor()
                self.showDoctor = true
            } catch {
                self.present(error)
            }
            self.isRunningDoctor = false
        }
    }

    // MARK: 清理历史

    func refreshHistory() async {
        guard !isRefreshingHistory else { return }
        isRefreshingHistory = true
        defer { isRefreshingHistory = false }
        do {
            history = try await CoreClient.shared.history()
        } catch {
            history = nil
        }
    }

    func refreshOverview() async {
        refreshDisk()
        await refreshHistory()
        await refreshSchedule()
    }

    // MARK: 定时自动清理

    func refreshSchedule() async {
        guard !isRefreshingSchedule else { return }
        isRefreshingSchedule = true
        defer { isRefreshingSchedule = false }
        do {
            schedule = try await CoreClient.shared.scheduleStatus()
        } catch {
            schedule = nil
        }
    }

    func installSchedule() async throws {
        _ = try await CoreClient.shared.scheduleInstall(time: scheduleTime, groups: scheduleGroups)
        await refreshSchedule()
    }

    func uninstallSchedule() async throws {
        _ = try await CoreClient.shared.scheduleUninstall()
        schedule = nil
        isRefreshingSchedule = true
        defer { isRefreshingSchedule = false }
        await refreshSchedule()
    }

    func setScheduleEnabled(_ enabled: Bool) async {
        if enabled {
            try? await installSchedule()
        } else {
            try? await uninstallSchedule()
        }
    }

    func runScheduleNow() async {
        guard !isRunningSchedule else { return }
        isRunningSchedule = true
        defer { isRunningSchedule = false }
        do {
            _ = try await CoreClient.shared.scheduleRun()
            await refreshSchedule()
            await refreshHistory()
        } catch {
            present(error)
        }
    }

    // MARK: 错误

    func present(_ error: Error) {
        errorMessage = error.localizedDescription
        showError = true
    }
}

// MARK: - 文件夹选择

enum FolderPicker {
    @MainActor
    static func pick(prompt: String, initial: String) -> String? {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = prompt
        panel.directoryURL = URL(fileURLWithPath: initial)
        return panel.runModal() == .OK ? panel.url?.path : nil
    }
}
