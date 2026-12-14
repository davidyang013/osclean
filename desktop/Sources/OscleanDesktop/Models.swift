import Foundation

// MARK: - 清理项目

/// `osclean scan --json` 的单条结果。
struct CleanTarget: Decodable, Identifiable, Hashable {
    let id: String
    let name: String
    let description: String?
    let group: String
    let groupLabel: String
    let risk: String
    let bytes: Int64
    let apparent: Int64?
    let files: Int64
    let paths: [String]
    let perPath: [PathSize]?
    let action: String
    let command: String?
    let sudo: Bool
    let optin: Bool
    let note: String?
    let missing: Bool
    let error: String?

    var riskLevel: Risk { Risk(rawValue: risk) ?? .safe }
    var isReportOnly: Bool { action == "仅统计" }
    var isCommand: Bool { action == "执行命令" }
    var selectable: Bool { !missing && !isReportOnly }

    var subtitle: String {
        if let description, !description.isEmpty { return description }
        if let note, !note.isEmpty { return note }
        return paths.first.map(Self.prettyPath) ?? ""
    }

    var tooltip: String {
        var lines: [String] = []
        if let description, !description.isEmpty { lines.append(description) }
        if let note, !note.isEmpty { lines.append(note) }
        if let command, !command.isEmpty { lines.append("命令：" + command) }
        for p in paths.prefix(6) { lines.append(Self.prettyPath(p)) }
        if paths.count > 6 { lines.append("… 还有 \(paths.count - 6) 个路径") }
        if let error, !error.isEmpty { lines.append("错误：" + error) }
        return lines.joined(separator: "\n")
    }

    static func prettyPath(_ p: String) -> String {
        let home = NSHomeDirectory()
        if p == home { return "~" }
        if p.hasPrefix(home + "/") { return "~" + p.dropFirst(home.count) }
        return p
    }
}

struct PathSize: Decodable, Hashable, Identifiable {
    let path: String
    let bytes: Int64
    var id: String { path }
}

enum Risk: String {
    case safe
    case caution
    case danger

    var label: String {
        switch self {
        case .safe: return "安全"
        case .caution: return "谨慎"
        case .danger: return "危险"
        }
    }
}

/// 扫描流式事件（NDJSON）。
struct ScanEvent: Decodable {
    let start: Bool?
    let count: Int?
    let item: CleanTarget?
    let completed: Int?
    let done: Bool?
    let total: Int64?
    let durationMs: Int64?
    let version: String?
}

/// `osclean clean --json --apply` 的单条结果。
struct CleanOutcome: Decodable, Identifiable, Hashable {
    let id: String
    let name: String
    let freed: Int64
    let error: String?
    let skip: String?

    var status: OutcomeStatus {
        if error != nil { return .failed }
        if skip != nil { return .skipped }
        return .freed
    }
}

enum OutcomeStatus {
    case freed
    case skipped
    case failed
}

// MARK: - 微信 / 飞书

struct IMResponse: Decodable {
    let apps: [IMApp]
}

struct IMApp: Decodable, Identifiable {
    let key: String
    let name: String
    let roots: [String]
    let running: Bool
    let process: String?
    let permissionDenied: Bool
    let total: Int64
    let files: Int64
    let db: Int64
    let other: Int64
    let categories: [IMCategory]
    let derived: IMDerived?

    var id: String { key }
}

struct IMCategory: Decodable, Identifiable {
    let key: String
    let label: String
    let risk: String
    let bytes: Int64
    let files: Int64
    let dirs: [IMDir]

    var id: String { key }
    var riskLevel: Risk { Risk(rawValue: risk) ?? .safe }
}

struct IMDir: Decodable, Identifiable {
    let path: String
    let bytes: Int64
    let files: Int64
    var id: String { path }
}

struct IMDerived: Decodable {
    let thumbBytes: Int64
    let thumbFiles: Int64
    let safeThumbBytes: Int64
    let safeThumbFiles: Int64
    let hdBytes: Int64
    let hdFiles: Int64
    let safeHDBytes: Int64
    let safeHDFiles: Int64
    let rawBytes: Int64
    let rawFiles: Int64
    let safeRawBytes: Int64
    let safeRawFiles: Int64
    let origBytes: Int64
    let origFiles: Int64
}

// MARK: - 重复文件

/// 直接对应 Go 的 `dupes.Report`（无 json tag，字段名即键名）。
struct DupesReport: Decodable {
    let Roots: [String]?
    let Files: Int
    let Bytes: Int64
    let Groups: [DupesGroup]?
    let Wasted: Int64
    let Hardlinked: Int64
    let Elapsed: Int64

    var groups: [DupesGroup] { Groups ?? [] }
    var elapsedText: String {
        let ms = Double(Elapsed) / 1_000_000
        if ms < 1000 { return String(format: "%.0f ms", ms) }
        return String(format: "%.1f s", ms / 1000)
    }
}

struct DupesGroup: Decodable, Identifiable {
    let Size: Int64
    let Hash: String
    let Files: [DupesFile]
    let Wasted: Int64

    var id: String { Hash }
}

struct DupesFile: Decodable, Identifiable {
    let Path: String
    let Size: Int64
    let Alloc: Int64
    let Nlink: UInt64

    var id: String { Path }
}

// MARK: - 空间分析

struct AnalyzeReport: Decodable {
    let root: String
    let total: Int64
    let dirs: [AnalyzeEntry]
    let files: [AnalyzeEntry]
}

struct AnalyzeEntry: Decodable, Identifiable {
    let path: String
    let name: String
    let bytes: Int64
    var id: String { path }
}

// MARK: - 磁盘

struct DiskInfo {
    let total: Int64
    let free: Int64
    var used: Int64 { max(0, total - free) }
    var usedRatio: Double { total > 0 ? Double(used) / Double(total) : 0 }
}

// MARK: - 定时自动清理

/// `osclean schedule status --json` 的输出。
struct ScheduleStatus: Decodable {
    let enabled: Bool
    let time: String
    let groups: [String]?
    let installed: Bool?
    let state: String?
    let plistPath: String?
    let logPath: String?
    let lastRunAt: String?
    let lastFreed: Int64?
    let nextRunAt: String?
    let stale: Bool?
}

// MARK: - 清理历史

/// `osclean history --json` 的单条记录。
struct HistoryEntry: Decodable, Identifiable {
    let v: Int?
    let at: String
    let kind: String
    let trigger: String
    let groups: [String]?
    let targets: Int?
    let freed: Int64
    let ok: Bool
    let error: String?
    let durationMs: Int64?

    var id: String { "\(at)-\(kind)-\(trigger)-\(freed)-\(targets ?? 0)" }
    var triggerLabel: String { trigger == "schedule" ? "定时" : "手动" }
    var kindLabel: String {
        switch kind {
        case "clean": return "分组清理"
        case "logs": return "系统日志"
        case "im": return "微信 / 飞书"
        case "dedupe": return "重复文件"
        default: return kind
        }
    }
    var groupsLabel: String {
        let g = (groups ?? []).joined(separator: ",")
        return g.isEmpty ? "—" : g
    }
    var shortTime: String { String(at.prefix(16)) }
}

struct HistorySummary: Decodable {
    let totalFreed: Int64
    let runs: Int
    let okRuns: Int
    let failedRuns: Int
    let lastRunAt: String?
    let since: String?
}

struct HistoryResponse: Decodable {
    let summary: HistorySummary
    let entries: [HistoryEntry]?
}
