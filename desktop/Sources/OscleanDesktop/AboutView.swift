import AppKit
import SwiftUI

struct AboutView: View {
    @EnvironmentObject private var store: AppStore

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                hero
                backendCard
                safetyCard
                actionsCard
            }
            .padding(24)
            .frame(maxWidth: 720, alignment: .leading)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private var hero: some View {
        HStack(alignment: .center, spacing: 16) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 72, height: 72)
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
            VStack(alignment: .leading, spacing: 4) {
                Text("Osclean")
                    .font(.system(size: 26, weight: .semibold))
                Text("macOS 磁盘空间优化 · 桌面版")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                Text("version \(store.appVersion)")
                    .font(.system(size: 10.5))
                    .foregroundStyle(.tertiary)
            }
            Spacer()
        }
        .padding(.top, 6)
    }

    private var backendCard: some View {
        VStack(alignment: .leading, spacing: 9) {
            HStack(spacing: 6) {
                Image(systemName: "terminal.fill")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                Text("命令行后端")
                    .font(.system(size: 12, weight: .semibold))
                Spacer()
                HStack(spacing: 4) {
                    Circle()
                        .fill(store.cliAvailable ? Color.green : Color.red)
                        .frame(width: 6, height: 6)
                    Text(store.cliAvailable ? "可用" : "未找到")
                        .font(.system(size: 9.5))
                        .foregroundStyle(.secondary)
                }
            }
            Text(store.cliPath)
                .font(.system(size: 10.5, design: .monospaced))
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
                .lineLimit(2)
                .truncationMode(.middle)

            Text("所有扫描、安全校验与删除动作都由内置的 Go 版 osclean 完成，桌面端只负责展示与确认。")
                .font(.system(size: 10))
                .foregroundStyle(.tertiary)
                .fixedSize(horizontal: false, vertical: true)

            HStack(spacing: 8) {
                Button("选择可执行文件…") {
                    let panel = NSOpenPanel()
                    panel.canChooseFiles = true
                    panel.canChooseDirectories = false
                    panel.allowsMultipleSelection = false
                    panel.prompt = "使用"
                    if panel.runModal() == .OK, let url = panel.url {
                        store.useCLI(url)
                    }
                }
                if store.cliPath != "未找到" {
                    Button("重新扫描") { store.scan() }
                        .disabled(store.isScanning)
                }
                Spacer()
            }
        }
        .card()
    }

    private var safetyCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("安全模型")
                .font(.system(size: 12, weight: .semibold))
            bullet("白名单路径", "只有内置清单里的路径能被清空，系统根目录与家目录本身会被拒绝。")
            bullet("拒绝符号链接与路径逃逸", "目标若是软链接直接跳过；路径会做 Clean + EvalSymlinks 校验。")
            bullet("默认只扫描", "桌面端同样先展示计划，确认后才执行；危险项目还需额外勾选确认。")
            bullet("真实释放量", "清理前后重新测量，只报告实际释放的空间，不按预估虚报。")
            bullet("个人数据隔离", "微信 / 飞书的聊天记录、数据库与备份目录永远不进入清理列表。")
        }
        .card()
    }

    private func bullet(_ title: String, _ detail: String) -> some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "checkmark.shield.fill")
                .font(.system(size: 9))
                .foregroundStyle(.green)
                .padding(.top, 2)
            VStack(alignment: .leading, spacing: 1) {
                Text(title)
                    .font(.system(size: 11, weight: .medium))
                Text(detail)
                    .font(.system(size: 10))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var actionsCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("权限与自检")
                .font(.system(size: 12, weight: .semibold))
            Text("读取微信 / 飞书、邮件、信息等受 TCC 保护的目录，需要在系统设置中给 Osclean 授予完全磁盘访问权限，然后重启 App。")
                .font(.system(size: 10))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                Button {
                    store.openFullDiskAccessSettings()
                } label: {
                    Label("打开完全磁盘访问设置", systemImage: "lock.shield")
                }
                Button {
                    store.runDoctor()
                } label: {
                    Label("运行环境自检", systemImage: "stethoscope")
                }
                .disabled(store.isRunningDoctor)
                if store.isRunningDoctor {
                    ProgressView().controlSize(.small)
                }
                Spacer()
                Button {
                    store.scan()
                } label: {
                    Label("重新扫描", systemImage: "arrow.clockwise")
                }
                .disabled(store.isScanning)
            }
        }
        .card()
    }
}
