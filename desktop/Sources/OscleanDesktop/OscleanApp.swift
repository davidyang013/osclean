import AppKit
import SwiftUI

@main
struct OscleanDesktopApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @StateObject private var store = AppStore()

    var body: some Scene {
        WindowGroup("Osclean") {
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
            }
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        NSApp.activate(ignoringOtherApps: true)
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        true
    }

    // 侧栏选中项不由系统恢复：避免重启后落在随机分组上。
    func applicationShouldSaveSecureApplicationState(_ app: NSApplication) -> Bool {
        false
    }

    func applicationShouldRestoreSecureApplicationState(_ app: NSApplication) -> Bool {
        false
    }
}
