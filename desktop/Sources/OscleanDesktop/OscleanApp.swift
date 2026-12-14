import AppKit
import ServiceManagement
import SwiftUI

@main
struct OscleanDesktopApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @StateObject private var store = AppStore()

    var body: some Scene {
        WindowGroup("Osclean", id: "main") {
            RootView()
                .environmentObject(store)
                .frame(minWidth: 1_000, minHeight: 680)
        }
        .windowToolbarStyle(.unified)
        .commands {
            CommandMenu("清理") {
                Button("重新扫描") { store.scan() }
                    .keyboardShortcut("r", modifiers: .command)
                Button("全选安全项") { store.selectSafe() }
                    .keyboardShortcut("a", modifiers: [.command, .shift])
                Divider()
                Button("清理所选…") { store.requestClean() }
                    .keyboardShortcut(.return, modifiers: .command)
                    .disabled(store.selectedIDs.isEmpty)
            }
            CommandGroup(after: .appInfo) {
                Button("重新扫描") { store.scan() }
                    .keyboardShortcut("r", modifiers: .command)
                Button("退出 Osclean") { NSApp.terminate(nil) }
                    .keyboardShortcut("q", modifiers: .command)
            }
        }

        MenuBarExtra {
            MenuBarContent()
                .environmentObject(store)
        } label: {
            Label("Osclean \(ByteFormat.string(store.history?.summary.totalFreed ?? 0))",
                  systemImage: "sparkles")
        }
        .menuBarExtraStyle(.menu)
    }
}

/// 菜单栏内容与主窗口共享同一个 AppStore。
private struct MenuBarContent: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.openWindow) private var openWindow
    @State private var loginEnabled = SMAppService.mainApp.status == .enabled

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("累计节省 \(ByteFormat.string(store.history?.summary.totalFreed ?? 0))")
                .font(.system(size: 12, weight: .semibold))
            if let at = store.history?.summary.lastRunAt {
                Text("上次清理 \(String(at.prefix(16)))")
                    .font(.system(size: 10))
                    .foregroundStyle(.secondary)
            }
            Divider()
            if let next = store.schedule?.nextRunAt {
                Text("下次定时 \(next)\(store.schedule?.enabled == true ? " · 已开启" : "")")
                    .font(.system(size: 11))
            } else {
                Text("每日定时清理未开启")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            Divider()
            Button("打开主窗口") {
                openWindow(id: "main")
                NSApp.activate(ignoringOtherApps: true)
            }
            Button("立即扫描") { store.scan() }
            Button("立即执行定时清理") {
                Task { await store.runScheduleNow() }
            }
            .disabled(store.isRunningSchedule)
            Divider()
            Toggle("登录时启动", isOn: $loginEnabled)
                .onChange(of: loginEnabled) { _, newValue in
                    do {
                        if newValue {
                            try SMAppService.mainApp.register()
                        } else {
                            try SMAppService.mainApp.unregister()
                        }
                    } catch {
                        store.present(error)
                        loginEnabled = SMAppService.mainApp.status == .enabled
                    }
                }
            Divider()
            Button("退出 Osclean") { NSApp.terminate(nil) }
                .keyboardShortcut("q", modifiers: .command)
        }
        .task {
            await store.refreshOverview()
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // 菜单栏常驻：不显示 Dock 图标；关闭窗口后进程继续运行。
        NSApp.setActivationPolicy(.accessory)
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    // 侧栏选中项不由系统恢复：避免重启后落在随机分组上。
    func applicationShouldSaveSecureApplicationState(_ app: NSApplication) -> Bool {
        false
    }

    func applicationShouldRestoreSecureApplicationState(_ app: NSApplication) -> Bool {
        false
    }
}
