import AppKit
import SwiftUI

private struct PendingIMClean: Identifiable {
    let app: IMApp
    let action: IMCleanAction
    var id: String { app.key + action.rawValue }
}

struct IMView: View {
    @EnvironmentObject private var store: AppStore
    @State private var pending: PendingIMClean?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if store.imApps.isEmpty {
                    if store.isLoadingIM {
                        VStack(spacing: 10) {
                            ProgressView()
                            Text("正在统计微信 / 飞书的数据目录…")
                                .font(.system(size: 11))
                                .foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 60)
                    } else if store.imLoaded {
                        EmptyHint(systemImage: "bubble.left.and.bubble.right",
                                  title: "没有检测到微信或飞书",
                                  message: "只统计本机已存在的数据目录。若应用已安装但这里为空，请在「系统设置 → 隐私与安全性 → 完全磁盘访问权限」中授权 Osclean。")
                    } else {
                        EmptyHint(systemImage: "lock.shield", title: "尚未读取微信 / 飞书",
                                  message: "首次读取需要授予完全磁盘访问权限。")
                        HStack {
                            Button("开始读取") { store.loadIM(force: true) }
                                .buttonStyle(.borderedProminent)
                            Button("打开完全磁盘访问设置") { store.openFullDiskAccessSettings() }
                        }
                        .frame(maxWidth: .infinity)
                    }
                } else {
                    ForEach(store.imApps) { app in
                        IMCard(app: app) { action in
                            pending = PendingIMClean(app: app, action: action)
                        }
                    }
                    permissionFootnote
                }
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .onAppear { store.loadIM() }
        .confirmationDialog(
            pending?.action.title ?? "",
            isPresented: Binding(
                get: { pending != nil },
                set: { if !$0 { pending = nil } }
            ),
            titleVisibility: .visible,
            presenting: pending
        ) { item in
            Button(item.action.danger ? "永久删除" : "清理", role: .destructive) {
                store.cleanIM(app: item.app, action: item.action)
                pending = nil
            }
            Button("取消", role: .cancel) { pending = nil }
        } message: { item in
            Text(item.action.message + "\n应用正在运行时会被拒绝，请先退出。")
        }
    }

    private var header: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 3) {
                Text("微信 / 飞书")
                    .font(.system(size: 21, weight: .semibold))
                Text("聊天数据库永远不动。缓存与媒体分开处理，可重建的副本单独列出。")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            Spacer()
            if store.isLoadingIM {
                ProgressView().controlSize(.small)
            }
            Button {
                store.loadIM(derived: false, force: true)
            } label: {
                Label("刷新", systemImage: "arrow.clockwise")
            }
            .disabled(store.isLoadingIM)

            Button {
                store.loadIM(derived: true, force: true)
            } label: {
                Label("分析可重建副本", systemImage: "square.3.layers.3d")
            }
            .disabled(store.isLoadingIM)
            .help("扫描同一张图片的缩略图 / 高清副本 / 视频原始档，约需十几秒")
        }
    }

    private var permissionFootnote: some View {
        HStack(spacing: 7) {
            Image(systemName: "lock.shield")
                .font(.system(size: 9))
            Text("读取受 TCC 保护的目录需要完全磁盘访问权限；没有授权时这里会显示「无权限」，不会误报成 0 B。")
                .font(.system(size: 9.5))
            Spacer()
            Button("打开系统设置") { store.openFullDiskAccessSettings() }
                .buttonStyle(.link)
                .font(.system(size: 9.5))
        }
        .foregroundStyle(.tertiary)
        .padding(.top, 2)
    }
}

// MARK: - 应用卡片

private struct IMCard: View {
    @EnvironmentObject private var store: AppStore
    let app: IMApp
    let onClean: (IMCleanAction) -> Void

    private var busy: Bool { store.imBusyKey != nil }

    private var cacheBytes: Int64 {
        categoryBytes("cache") + categoryBytes("log")
    }

    private var cacheFiles: Int64 {
        categoryFiles("cache") + categoryFiles("log")
    }

    private var media: IMCategory? { app.categories.first { $0.key == "media" } }
    private var files: IMCategory? { app.categories.first { $0.key == "file" } }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            if app.permissionDenied {
                permissionBanner
            }
            Divider().padding(.horizontal, 16)
            if app.running {
                runningBanner
            }

            VStack(spacing: 0) {
                categoryRow(
                    title: "缓存与日志",
                    detail: "渲染、HTTP、代码缓存与日志",
                    bytes: cacheBytes,
                    files: cacheFiles,
                    risk: .safe,
                    action: .cache
                )
                rowDivider
                categoryRow(
                    title: "图片 / 视频 / 表情缓存",
                    detail: "重新查看时按需下载",
                    bytes: media?.bytes ?? 0,
                    files: media?.files ?? 0,
                    risk: .caution,
                    action: .media
                )
                rowDivider
                categoryRow(
                    title: "接收的文件",
                    detail: "本地可能是唯一副本",
                    bytes: files?.bytes ?? 0,
                    files: files?.files ?? 0,
                    risk: .danger,
                    action: .files
                )
            }

            if let derived = app.derived, hasDerivedContent(derived) {
                Divider().padding(.horizontal, 16)
                derivedSection(derived)
            }

            Divider().padding(.horizontal, 16)
            protectedLine
        }
        .card(padding: 0)
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            ZStack {
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .fill(Color.accentColor.opacity(0.12))
                    .frame(width: 38, height: 38)
                Image(systemName: "bubble.left.and.bubble.right.fill")
                    .font(.system(size: 16))
                    .foregroundStyle(Color.accentColor)
            }

            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(app.name)
                        .font(.system(size: 14, weight: .semibold))
                    if app.running {
                        TagPill(text: "运行中 · \(app.process ?? "进程")", systemImage: "circle.fill", tint: .orange)
                    } else {
                        TagPill(text: "未运行", systemImage: "checkmark.circle.fill", tint: .green)
                    }
                    if app.permissionDenied {
                        TagPill(text: "无权限", systemImage: "lock.fill", tint: .red)
                    }
                }
                Text(app.roots.first?.prettyPath ?? "")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }

            Spacer()

            VStack(alignment: .trailing, spacing: 1) {
                Text(ByteFormat.string(app.total))
                    .font(.system(size: 19, weight: .semibold, design: .rounded))
                    .monospacedDigit()
                Text("\(CountFormat.string(app.files)) 个文件")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(16)
    }

    private var permissionBanner: some View {
        HStack(spacing: 9) {
            Image(systemName: "lock.trianglebadge.exclamationmark.fill")
                .foregroundStyle(.red)
            VStack(alignment: .leading, spacing: 2) {
                Text("无法读取 \(app.name) 的数据目录")
                    .font(.system(size: 11, weight: .medium))
                Text("这是 macOS 的 TCC 保护，不是文件权限问题。请给 Osclean 授予完全磁盘访问权限后重启 App。")
                    .font(.system(size: 10))
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button("去授权") { store.openFullDiskAccessSettings() }
                .controlSize(.small)
        }
        .padding(11)
        .background(Color.red.opacity(0.06))
        .padding(.horizontal, 16)
        .padding(.bottom, 10)
    }

    private var runningBanner: some View {
        HStack(spacing: 7) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 9))
                .foregroundStyle(.orange)
            Text("应用正在运行，清理会被拒绝。请先退出 \(app.name)，再刷新状态。")
                .font(.system(size: 10))
                .foregroundStyle(.secondary)
            Spacer()
            Button("刷新") { store.loadIM(derived: store.imDerivedLoaded, force: true) }
                .buttonStyle(.link)
                .font(.system(size: 10))
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 9)
    }

    private func categoryRow(
        title: String,
        detail: String,
        bytes: Int64,
        files: Int64,
        risk: Risk,
        action: IMCleanAction
    ) -> some View {
        HStack(spacing: 10) {
            RiskBadge(risk: risk, compact: true)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 11.5, weight: .medium))
                Text(detail)
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 1) {
                Text(ByteFormat.string(bytes))
                    .font(.system(size: 11.5, weight: .medium))
                    .monospacedDigit()
                if files > 0 {
                    Text("\(CountFormat.string(files)) 个文件")
                        .font(.system(size: 9))
                        .foregroundStyle(.tertiary)
                }
            }
            .frame(minWidth: 78, alignment: .trailing)

            Button {
                onClean(action)
            } label: {
                if store.imBusyKey == app.key + action.rawValue {
                    ProgressView().controlSize(.mini)
                } else {
                    Text("清理")
                }
            }
            .controlSize(.small)
            .disabled(bytes == 0 || app.running || app.permissionDenied || busy)
            .frame(width: 54)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 9)
    }

    private var rowDivider: some View {
        Divider().padding(.leading, 44).padding(.trailing, 16)
    }

    private func derivedSection(_ d: IMDerived) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "square.3.layers.3d")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(.secondary)
                Text("一份内容存多份")
                    .font(.system(size: 10.5, weight: .semibold))
                Text("只统计有原图 / 转码版可回退的副本")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
                Spacer()
            }
            .padding(.horizontal, 16)
            .padding(.top, 10)
            .padding(.bottom, 6)

            derivedRow("缩略图 _t.dat", bytes: d.safeThumbBytes, total: d.thumbBytes, files: d.safeThumbFiles, risk: .safe, action: .thumbs)
            derivedRow("高清副本 _h.dat", bytes: d.safeHDBytes, total: d.hdBytes, files: d.safeHDFiles, risk: .safe, action: .hd)
            derivedRow("视频原始档 _raw.mp4", bytes: d.safeRawBytes, total: d.rawBytes, files: d.safeRawFiles, risk: .danger, action: .raw)

            HStack(spacing: 6) {
                Text("原图 .dat")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
                Text("\(CountFormat.string(d.origFiles)) 个 · \(ByteFormat.string(d.origBytes))")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
                Text("聊天记录依赖，保留")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
        }
    }

    private func derivedRow(_ title: String, bytes: Int64, total: Int64, files: Int64, risk: Risk, action: IMCleanAction) -> some View {
        HStack(spacing: 10) {
            RiskBadge(risk: risk, compact: true)
                .frame(width: 18)
            Text(title)
                .font(.system(size: 10.5))
            Spacer()
            Text("可删 \(ByteFormat.string(bytes)) / \(ByteFormat.string(total))")
                .font(.system(size: 9.5))
                .foregroundStyle(.secondary)
                .monospacedDigit()
            Button("清理") { onClean(action) }
                .controlSize(.small)
                .disabled(bytes == 0 || app.running || app.permissionDenied || busy)
                .frame(width: 54)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 5)
    }

    private var protectedLine: some View {
        HStack(spacing: 6) {
            Image(systemName: "lock.fill")
                .font(.system(size: 8))
                .foregroundStyle(.tertiary)
            Text("聊天记录 / 数据库 \(ByteFormat.string(app.db))（受保护）")
                .font(.system(size: 9.5))
            Text("·")
                .foregroundStyle(.tertiary)
            Text("其他 \(ByteFormat.string(app.other))")
                .font(.system(size: 9.5))
            Spacer()
            Text("合计 \(ByteFormat.string(app.total))")
                .font(.system(size: 9.5, weight: .medium))
        }
        .foregroundStyle(.tertiary)
        .padding(.horizontal, 16)
        .padding(.vertical, 9)
    }

    private func categoryBytes(_ key: String) -> Int64 {
        app.categories.first { $0.key == key }?.bytes ?? 0
    }

    private func categoryFiles(_ key: String) -> Int64 {
        app.categories.first { $0.key == key }?.files ?? 0
    }

    private func hasDerivedContent(_ d: IMDerived) -> Bool {
        d.thumbBytes > 0 || d.hdBytes > 0 || d.rawBytes > 0
    }
}
