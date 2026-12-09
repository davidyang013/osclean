import AppKit
import SwiftUI

struct DupesView: View {
    @EnvironmentObject private var store: AppStore
    @State private var confirmDedupe = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                controls

                if store.isScanningDupes {
                    HStack(spacing: 9) {
                        ProgressView().controlSize(.small)
                        Text("正在比对文件（大小 → 128 KB 部分哈希 → SHA-256），大目录可能需要一会儿…")
                            .font(.system(size: 11))
                        Spacer()
                    }
                    .padding(12)
                    .background(RoundedRectangle(cornerRadius: 9).fill(Color.accentColor.opacity(0.08)))
                } else if let report = store.dupesReport {
                    summary(report)
                    if report.groups.isEmpty {
                        EmptyHint(systemImage: "checkmark.circle", title: "没有发现内容重复的文件",
                                  message: "换一个目录，或把最小文件大小调小一些再试。")
                    } else {
                        ForEach(report.groups) { group in
                            groupCard(group)
                        }
                    }
                } else {
                    EmptyHint(systemImage: "doc.on.doc", title: "查找重复文件",
                              message: "三级比对避免读取全部数据；回收方式是硬链接，所有路径都会保留。")
                }

                footnote
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .confirmationDialog(
            "用硬链接回收重复文件？",
            isPresented: $confirmDedupe,
            titleVisibility: .visible
        ) {
            Button("回收", role: .destructive) { store.dedupe() }
            Button("取消", role: .cancel) {}
        } message: {
            if let report = store.dupesReport {
                Text("把 \(report.groups.count) 组重复文件替换为硬链接，预计回收 \(ByteFormat.string(report.Wasted))。所有路径都会保留，内容保持一致；数据库文件永远跳过。")
            }
        }
    }

    private var header: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 3) {
                Text("重复文件")
                    .font(.system(size: 21, weight: .semibold))
                Text("只读报告优先。需要回收时把副本换成硬链接，不删除任何路径。")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            Spacer()
            if store.isDeduping {
                ProgressView().controlSize(.small)
                Text("正在回收…").font(.system(size: 10.5)).foregroundStyle(.secondary)
            }
        }
    }

    private var controls: some View {
        HStack(spacing: 9) {
            Image(systemName: "folder")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            TextField("要扫描的文件夹", text: $store.dupesPath)
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11, design: .monospaced))
            Button("选择…") {
                if let path = FolderPicker.pick(prompt: "扫描", initial: store.dupesPath) {
                    store.dupesPath = path
                }
            }
            Picker("最小", selection: $store.dupesMinSize) {
                Text("64 KB").tag("64K")
                Text("256 KB").tag("256K")
                Text("1 MB").tag("1M")
                Text("10 MB").tag("10M")
            }
            .labelsHidden()
            .frame(width: 88)
            Button("开始扫描") { store.scanDupes() }
                .buttonStyle(.borderedProminent)
                .disabled(store.isScanningDupes || store.isDeduping)
        }
        .card(padding: 12)
    }

    private func summary(_ report: DupesReport) -> some View {
        HStack(spacing: 11) {
            StatCard(
                title: "可回收",
                value: ByteFormat.string(report.Wasted),
                subtitle: "\(report.groups.count) 组重复",
                systemImage: "arrow.triangle.2.circlepath",
                tint: report.Wasted > 0 ? .green : .secondary
            )
            StatCard(
                title: "候选文件",
                value: CountFormat.string(Int64(report.Files)),
                subtitle: "共 \(ByteFormat.string(report.Bytes)) · 用时 \(report.elapsedText)",
                systemImage: "doc.on.doc",
                tint: .accentColor
            )
            StatCard(
                title: "已共享",
                value: ByteFormat.string(report.Hardlinked),
                subtitle: "已是硬链接，不重复计算",
                systemImage: "link",
                tint: .secondary
            )
            if report.Wasted > 0 {
                Button {
                    confirmDedupe = true
                } label: {
                    Label("用硬链接回收", systemImage: "link.badge.plus")
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.large)
                .disabled(store.isDeduping || store.isScanningDupes)
            }
        }
    }

    private func groupCard(_ group: DupesGroup) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack(spacing: 7) {
                Image(systemName: "doc.on.doc.fill")
                    .font(.system(size: 10))
                    .foregroundStyle(.secondary)
                Text("\(group.Files.count) 份 × \(ByteFormat.string(group.Size))")
                    .font(.system(size: 11.5, weight: .medium))
                Spacer()
                Text("可回收 \(ByteFormat.string(group.Wasted))")
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.green)
                    .monospacedDigit()
                if let first = group.Files.first {
                    Button {
                        NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: first.Path)])
                    } label: {
                        Image(systemName: "arrow.right.circle")
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(.secondary)
                    .help("在访达中显示")
                }
            }

            ForEach(group.Files.prefix(6)) { file in
                HStack(spacing: 6) {
                    Image(systemName: file.Path == group.Files.first?.Path ? "checkmark.circle.fill" : "circle")
                        .font(.system(size: 9))
                        .foregroundStyle(file.Path == group.Files.first?.Path ? Color.green : Color.secondary.opacity(0.4))
                    Text(file.Path.prettyPath)
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer()
                    if file.Nlink > 1 {
                        Text("硬链接").font(.system(size: 9)).foregroundStyle(.tertiary)
                    }
                }
            }
            if group.Files.count > 6 {
                Text("… 还有 \(group.Files.count - 6) 份")
                    .font(.system(size: 9.5))
                    .foregroundStyle(.tertiary)
            }
        }
        .card(padding: 12)
    }

    private var footnote: some View {
        Text("保留策略：默认保留最早修改的那份（earliest）。数据库（.db / .sqlite / -wal / -shm）永远跳过。")
            .font(.system(size: 9.5))
            .foregroundStyle(.tertiary)
            .padding(.top, 2)
    }
}

// MARK: - 空间分析

struct AnalyzeView: View {
    @EnvironmentObject private var store: AppStore

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                controls

                if store.isAnalyzing {
                    HStack(spacing: 9) {
                        ProgressView().controlSize(.small)
                        Text("正在统计目录占用…")
                            .font(.system(size: 11))
                        Spacer()
                    }
                    .padding(12)
                    .background(RoundedRectangle(cornerRadius: 9).fill(Color.accentColor.opacity(0.08)))
                } else if let report = store.analyzeReport {
                    result(report)
                } else {
                    EmptyHint(systemImage: "chart.bar.xaxis", title: "分析某个目录的空间去向",
                              message: "只读统计，不会修改任何文件。适合排查「系统数据」或某个项目目录为什么这么大。")
                }
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("空间分析")
                .font(.system(size: 21, weight: .semibold))
            Text("按实际占用排序，找出最大的子目录与文件。")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
        }
    }

    private var controls: some View {
        HStack(spacing: 9) {
            Image(systemName: "folder")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            TextField("要分析的目录", text: $store.analyzePath)
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11, design: .monospaced))
            Button("选择…") {
                if let path = FolderPicker.pick(prompt: "分析", initial: store.analyzePath) {
                    store.analyzePath = path
                }
            }
            Toggle("列出大文件", isOn: $store.analyzeIncludeFiles)
                .toggleStyle(.checkbox)
                .font(.system(size: 11))
            Button("开始分析") { store.analyze() }
                .buttonStyle(.borderedProminent)
                .disabled(store.isAnalyzing)
        }
        .card(padding: 12)
    }

    private func result(_ report: AnalyzeReport) -> some View {
        let maxBytes = report.dirs.map(\.bytes).max() ?? 1

        return VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .firstTextBaseline) {
                Text(report.root.prettyPath)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer()
                Text("合计 \(ByteFormat.string(report.total)) · \(report.dirs.count) 个目录")
                    .font(.system(size: 11, weight: .medium))
                    .monospacedDigit()
            }

            VStack(spacing: 0) {
                ForEach(Array(report.dirs.enumerated()), id: \.element.id) { index, entry in
                    AnalyzeRow(entry: entry, maxBytes: maxBytes, isDirectory: true)
                    if index < report.dirs.count - 1 {
                        Divider().padding(.leading, 14)
                    }
                }
            }
            .card(padding: 0)

            if !report.files.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 6) {
                        Image(systemName: "doc.fill")
                            .font(.system(size: 9))
                            .foregroundStyle(.secondary)
                        Text("最大的文件")
                            .font(.system(size: 11, weight: .semibold))
                        Text("≥ 100 MB")
                            .font(.system(size: 9.5))
                            .foregroundStyle(.tertiary)
                        Spacer()
                    }
                    .padding(.horizontal, 14)
                    .padding(.top, 11)
                    .padding(.bottom, 7)
                    Divider().padding(.horizontal, 14)
                    ForEach(Array(report.files.enumerated()), id: \.element.id) { index, entry in
                        AnalyzeRow(entry: entry, maxBytes: maxBytes, isDirectory: false)
                        if index < report.files.count - 1 {
                            Divider().padding(.leading, 14)
                        }
                    }
                }
                .card(padding: 0)
            }
        }
    }
}

private struct AnalyzeRow: View {
    let entry: AnalyzeEntry
    let maxBytes: Int64
    let isDirectory: Bool
    @State private var hovering = false

    private var ratio: Double {
        guard maxBytes > 0 else { return 0 }
        return max(0.02, Double(entry.bytes) / Double(maxBytes))
    }

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: isDirectory ? "folder.fill" : "doc.fill")
                .font(.system(size: 10))
                .foregroundStyle(.secondary)
                .frame(width: 16)

            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 8) {
                    Text(entry.name)
                        .font(.system(size: 11.5, weight: .medium))
                        .lineLimit(1)
                    Spacer()
                    Text(ByteFormat.string(entry.bytes))
                        .font(.system(size: 10.5))
                        .monospacedDigit()
                        .foregroundStyle(.secondary)
                }
                GeometryReader { geo in
                    ZStack(alignment: .leading) {
                        RoundedRectangle(cornerRadius: 3)
                            .fill(Color.primary.opacity(0.05))
                        RoundedRectangle(cornerRadius: 3)
                            .fill(
                                LinearGradient(
                                    colors: [Color.accentColor.opacity(0.8), Color.accentColor.opacity(0.4)],
                                    startPoint: .leading, endPoint: .trailing
                                )
                            )
                            .frame(width: max(2, geo.size.width * ratio))
                    }
                }
                .frame(height: 5)
            }

            if hovering {
                Button {
                    NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: entry.path)])
                } label: {
                    Image(systemName: "arrow.right.circle")
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .help("在访达中显示")
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(hovering ? Color.primary.opacity(0.03) : .clear)
        .onHover { hovering = $0 }
    }
}
