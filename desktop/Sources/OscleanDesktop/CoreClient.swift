import Foundation

enum CoreError: LocalizedError {
    case cliNotFound
    case cancelled
    case failed(String)

    var errorDescription: String? {
        switch self {
        case .cliNotFound:
            return "没有找到 osclean 命令行程序。请重新构建 App，或在「关于」里手动指定路径。"
        case .cancelled:
            return "操作已取消。"
        case .failed(let message):
            return message
        }
    }

    var isCancelled: Bool {
        if case .cancelled = self { return true }
        return false
    }
}

struct CLIResult {
    let stdout: String
    let stderr: String
    let status: Int32

    var output: String {
        let out = stdout.trimmingCharacters(in: .whitespacesAndNewlines)
        let err = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        return [out, err].filter { !$0.isEmpty }.joined(separator: "\n")
    }
}

/// 调用内置的 osclean 命令行程序。所有磁盘逻辑都在 Go 侧，
/// 这里只负责进程、JSON 解码与管理员提权。
final class CoreClient: @unchecked Sendable {
    static let shared = CoreClient()

    private let defaults = UserDefaults.standard
    private let overrideKey = "osclean.cliPath"
    private let lock = NSLock()
    private var currentProcess: Process?

    // MARK: 可执行文件

    var cliURL: URL? {
        let fm = FileManager.default

        if let path = defaults.string(forKey: overrideKey),
           fm.isExecutableFile(atPath: path) {
            return URL(fileURLWithPath: path)
        }
        if let bundled = Bundle.main.url(forResource: "osclean", withExtension: nil),
           fm.isExecutableFile(atPath: bundled.path) {
            return bundled
        }
        let candidates = [
            "/usr/local/bin/osclean",
            NSHomeDirectory() + "/Desktop/osclean/osclean",
            "/opt/homebrew/bin/osclean",
            NSHomeDirectory() + "/.local/bin/osclean"
        ]
        for path in candidates where fm.isExecutableFile(atPath: path) {
            return URL(fileURLWithPath: path)
        }
        return nil
    }

    var cliPathDescription: String { cliURL?.path ?? "未找到" }

    func setCLIOverride(_ url: URL?) {
        if let url {
            defaults.set(url.path, forKey: overrideKey)
        } else {
            defaults.removeObject(forKey: overrideKey)
        }
    }

    // MARK: 进程基础

    private func baseEnvironment() -> [String: String] {
        var env = ProcessInfo.processInfo.environment
        env["PATH"] = "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
        return env
    }

    private func makeProcess(_ args: [String]) throws -> Process {
        guard let cli = cliURL else { throw CoreError.cliNotFound }
        let process = Process()
        process.executableURL = cli
        process.arguments = args
        process.environment = baseEnvironment()
        return process
    }

    private func markRunning(_ process: Process?) {
        lock.lock()
        currentProcess = process
        lock.unlock()
    }

    private func clearRunning(_ process: Process) {
        lock.lock()
        if currentProcess === process { currentProcess = nil }
        lock.unlock()
    }

    func cancelCurrent() {
        lock.lock()
        let process = currentProcess
        lock.unlock()
        if let process, process.isRunning {
            process.terminate()
        }
    }

    // MARK: 普通执行

    func run(_ args: [String]) async throws -> CLIResult {
        let process = try makeProcess(args)
        let outPipe = Pipe()
        let errPipe = Pipe()
        process.standardOutput = outPipe
        process.standardError = errPipe

        try process.run()
        markRunning(process)
        defer { clearRunning(process) }

        async let outData = Self.readAll(outPipe)
        async let errData = Self.readAll(errPipe)
        let (out, err) = await (outData, errData)
        process.waitUntilExit()

        return CLIResult(
            stdout: String(decoding: out, as: UTF8.self),
            stderr: String(decoding: err, as: UTF8.self),
            status: process.terminationStatus
        )
    }

    private static func readAll(_ pipe: Pipe) async -> Data {
        (try? pipe.fileHandleForReading.readToEnd()) ?? Data()
    }

    // MARK: 管理员执行

    func runAdmin(_ args: [String]) async throws -> CLIResult {
        guard let cli = cliURL else { throw CoreError.cliNotFound }

        let errorPath = NSTemporaryDirectory() + "osclean-admin-\(UUID().uuidString).log"
        var command = "SUDO_USER=\(Self.shellQuote(NSUserName())) HOME=\(Self.shellQuote(NSHomeDirectory()))"
        command += " " + Self.shellQuote(cli.path)
        for arg in args { command += " " + Self.shellQuote(arg) }
        command += " 2>" + Self.shellQuote(errorPath)

        let script = "do shell script \"\(Self.appleScriptEscape(command))\" with administrator privileges"

        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        process.arguments = ["-e", script]
        process.environment = baseEnvironment()

        let outPipe = Pipe()
        let errPipe = Pipe()
        process.standardOutput = outPipe
        process.standardError = errPipe

        try process.run()
        markRunning(process)
        defer { clearRunning(process) }

        async let outData = Self.readAll(outPipe)
        async let errData = Self.readAll(errPipe)
        let (out, err) = await (outData, errData)
        process.waitUntilExit()

        var errorText = String(decoding: err, as: UTF8.self)
        if let fileText = try? String(contentsOfFile: errorPath, encoding: .utf8) {
            errorText += fileText
        }
        try? FileManager.default.removeItem(atPath: errorPath)

        let result = CLIResult(
            stdout: String(decoding: out, as: UTF8.self),
            stderr: errorText,
            status: process.terminationStatus
        )

        if process.terminationStatus != 0 {
            if errorText.contains("User canceled") || errorText.contains("(-128)") {
                throw CoreError.cancelled
            }
            let trimmed = errorText.trimmingCharacters(in: .whitespacesAndNewlines)
            throw CoreError.failed(trimmed.isEmpty ? "管理员授权失败，已取消清理。" : trimmed)
        }
        return result
    }

    // MARK: 扫描（流式）

    func scanStream(includeOptIn: Bool = false) -> AsyncThrowingStream<ScanEvent, Error> {
        AsyncThrowingStream { continuation in
            let task = Task { [weak self] in
                guard let self else {
                    continuation.finish()
                    return
                }
                do {
                    try await self.streamScan(includeOptIn: includeOptIn) { event in
                        continuation.yield(event)
                    }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { [weak self] _ in
                task.cancel()
                self?.cancelCurrent()
            }
        }
    }

    private func streamScan(includeOptIn: Bool, onEvent: @escaping (ScanEvent) -> Void) async throws {
        var args = ["scan", "--json", "--stream"]
        if includeOptIn { args.append("--all") }
        let process = try makeProcess(args)
        let outPipe = Pipe()
        let errPipe = Pipe()
        process.standardOutput = outPipe
        process.standardError = errPipe

        try process.run()
        markRunning(process)
        defer { clearRunning(process) }

        let errorBox = DataBox()
        let drain = Task.detached {
            errorBox.data = (try? errPipe.fileHandleForReading.readToEnd()) ?? Data()
        }

        let decoder = JSONDecoder()
        for try await line in outPipe.fileHandleForReading.bytes.lines {
            guard !line.isEmpty, let data = line.data(using: .utf8) else { continue }
            if let event = try? decoder.decode(ScanEvent.self, from: data) {
                onEvent(event)
            }
        }

        process.waitUntilExit()
        await drain.value

        if Task.isCancelled {
            throw CoreError.cancelled
        }
        if process.terminationStatus != 0 {
            let message = String(decoding: errorBox.data, as: UTF8.self)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            throw CoreError.failed(message.isEmpty
                ? "扫描进程异常退出（状态码 \(process.terminationStatus)）。"
                : message)
        }
    }

    // MARK: 清理

    func clean(ids: [String], admin: Bool) async throws -> [CleanOutcome] {
        guard !ids.isEmpty else { return [] }
        let args = ["clean"] + ids + ["--apply", "-y", "--json"]
        let result = admin ? try await runAdmin(args) : try await run(args)
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty
                ? "清理失败（状态码 \(result.status)）。"
                : result.output)
        }
        return try Self.decode([CleanOutcome].self, from: result.stdout)
    }

    // MARK: 微信 / 飞书

    func loadIM(derived: Bool) async throws -> [IMApp] {
        var args = ["im", "--json"]
        if derived { args.append("--derived") }
        let result = try await run(args)
        if result.status != 0 { throw CoreError.failed(result.output) }
        let response = try Self.decode(IMResponse.self, from: result.stdout)
        return response.apps
    }

    /// 微信 / 飞书的专项清理。返回 CLI 的可读输出。
    func cleanIM(appKey: String, flag: String) async throws -> String {
        let result = try await run([appKey, flag, "-y"])
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty ? "清理失败。" : result.output)
        }
        return result.output
    }

    // MARK: 重复文件

    func scanDupes(path: String, minSize: String) async throws -> DupesReport {
        let result = try await run(["dupes", path, "--json", "--min-size", minSize, "--top", "0"])
        if result.status != 0 { throw CoreError.failed(result.output) }
        return try Self.decode(DupesReport.self, from: result.stdout)
    }

    /// 用硬链接回收重复文件（不删除任何路径）。
    func dedupe(path: String, minSize: String) async throws -> String {
        let result = try await run(["dupes", path, "--dedupe", "-y", "--min-size", minSize])
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty ? "回收失败。" : result.output)
        }
        return result.output
    }

    // MARK: 空间分析

    func analyze(path: String, includeFiles: Bool) async throws -> AnalyzeReport {
        var args = ["analyze", path, "--json", "--top", "40"]
        if includeFiles { args += ["--files", "--min", "100"] }
        let result = try await run(args)
        if result.status != 0 { throw CoreError.failed(result.output) }
        return try Self.decode(AnalyzeReport.self, from: result.stdout)
    }

    // MARK: 自检

    func doctor() async throws -> String {
        let result = try await run(["doctor"])
        return result.output
    }

    // MARK: 定时自动清理

    /// `osclean schedule status --json`。
    func scheduleStatus() async throws -> ScheduleStatus {
        let result = try await run(["schedule", "status", "--json"])
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty
                ? "读取定时任务状态失败（状态码 \(result.status)）。"
                : result.output)
        }
        return try Self.decode(ScheduleStatus.self, from: result.stdout)
    }

    /// `osclean schedule install --time <HH:MM> [--groups <csv>]`.
    func scheduleInstall(time: String, groups: String) async throws -> String {
        var args = ["schedule", "install", "--time", time]
        if !groups.isEmpty { args += ["--groups", groups] }
        let result = try await run(args)
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty ? "安装定时任务失败。" : result.output)
        }
        return result.output
    }

    func scheduleUninstall() async throws -> String {
        let result = try await run(["schedule", "uninstall"])
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty ? "卸载定时任务失败。" : result.output)
        }
        return result.output
    }

    func scheduleRun() async throws -> String {
        let result = try await run(["schedule", "run"])
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty ? "立即执行定时清理失败。" : result.output)
        }
        return result.output
    }

    // MARK: 清理历史

    /// `osclean history --json --limit <n>`。
    func history(limit: Int = 50) async throws -> HistoryResponse {
        let result = try await run(["history", "--json", "--limit", String(limit)])
        if result.status != 0 {
            throw CoreError.failed(result.output.isEmpty
                ? "读取清理历史失败（状态码 \(result.status)）。"
                : result.output)
        }
        return try Self.decode(HistoryResponse.self, from: result.stdout)
    }

    // MARK: 工具

    private static func decode<T: Decodable>(_ type: T.Type, from text: String) throws -> T {
        guard let data = text.data(using: .utf8) else {
            throw CoreError.failed("返回内容不是 UTF-8 文本。")
        }
        do {
            return try JSONDecoder().decode(type, from: data)
        } catch {
            let preview = text.prefix(400)
            throw CoreError.failed("无法解析 osclean 输出：\(error.localizedDescription)\n\(preview)")
        }
    }

    private static func shellQuote(_ value: String) -> String {
        "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }

    private static func appleScriptEscape(_ value: String) -> String {
        value
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
    }
}

private final class DataBox: @unchecked Sendable {
    var data = Data()
}
