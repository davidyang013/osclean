package catalog

import (
	"path/filepath"
	"sort"
	"strings"

	"osclean/internal/im"
	"osclean/internal/model"
)

func h() string { return model.HomeDir() }

func j(parts ...string) string { return filepath.Join(parts...) }

var targets []*model.Target

func init() {
	targets = build()
	targets = append(targets, im.Targets()...)
}

// All 返回全部目标（含 OptIn）。
func All() []*model.Target { return targets }

// ByID 按 ID 查找。
func ByID(id string) *model.Target {
	for _, t := range targets {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// SelectIDs 按 ID 列表选择目标（保持传入顺序，忽略不存在的 ID）。
func SelectIDs(ids ...string) []*model.Target {
	out := make([]*model.Target, 0, len(ids))
	for _, id := range ids {
		if t := ByID(id); t != nil {
			out = append(out, t)
		}
	}
	return out
}

// Groups 返回所有分组（固定顺序）。
func Groups() []model.Group {
	return []model.Group{
		model.GroupLogs,
		model.GroupCaches,
		model.GroupDev,
		model.GroupSystem,
		model.GroupTrash,
		model.GroupMedia,
		model.GroupIM,
	}
}

// Select 按分组名 / ID 选择目标。
//
// groups 为空时返回所有非 OptIn 的目标。
// 显式指定的 ID 会绕过 OptIn 与风险门槛。
func Select(groups []string, includeOptIn bool) []*model.Target {
	if len(groups) == 0 {
		out := make([]*model.Target, 0, len(targets))
		for _, t := range targets {
			if t.OptIn && !includeOptIn {
				continue
			}
			out = append(out, t)
		}
		return out
	}

	want := map[string]bool{}
	ids := map[string]bool{}
	for _, g := range groups {
		g = strings.TrimSpace(strings.ToLower(g))
		if g == "" {
			continue
		}
		want[g] = true
	}
	// 区分分组名和 ID
	validGroups := map[string]bool{}
	for _, g := range Groups() {
		validGroups[string(g)] = true
	}
	for g := range want {
		if !validGroups[g] {
			ids[g] = true
			delete(want, g)
		}
	}

	out := make([]*model.Target, 0, len(targets))
	seen := map[string]bool{}
	for _, t := range targets {
		if seen[t.ID] {
			continue
		}
		if ids[t.ID] {
			out = append(out, t)
			seen[t.ID] = true
			continue
		}
		if want[string(t.Group)] {
			out = append(out, t)
			seen[t.ID] = true
			continue
		}
	}
	// includeOptIn 时把该分组下的 OptIn 也带上
	if includeOptIn {
		for _, t := range targets {
			if t.OptIn && want[string(t.Group)] && !seen[t.ID] {
				out = append(out, t)
				seen[t.ID] = true
			}
		}
	}
	return out
}

func build() []*model.Target {
	home := h()
	appSupport := j(home, "Library/Application Support")
	chrome := j(appSupport, "Google/Chrome")

	return []*model.Target{
		// ───────────────────────── 系统日志（核心） ─────────────────────────
		{
			ID:            "unified-log",
			Name:          "统一日志库（logd）",
			Desc:          "macOS 统一日志的主存储，绝大多数系统/应用日志都在这里，往往是最大的日志目录",
			Group:         model.GroupLogs,
			Action:        model.RunCommand,
			Cmd:           []string{"log", "erase", "--all"},
			Paths:         []string{"/var/db/diagnostics", "/var/db/uuidtext"},
			Risk:          model.Safe,
			Sudo:          true,
			FallbackClear: true,
			Note:          "官方方式：sudo log erase --all。若命令不可用会自动退化为清空 Persist/Special。",
		},
		{
			ID:     "system-diagnostics",
			Name:   "系统诊断数据",
			Desc:   "Powerlog、电池、Wi-Fi、蓝牙、崩溃上下文等系统诊断数据",
			Group:  model.GroupLogs,
			Action: model.ClearDir,
			Paths:  []string{"/var/db/systemdiagnostics", "/var/db/powerlog"},
			Risk:   model.Safe,
			Sudo:   true,
			Note:   "可安全删除，系统会自动重建。",
		},
		{
			ID:     "var-log",
			Name:   "UNIX 系统日志",
			Desc:   "/var/log 下的系统、安装、安全日志与旧式 ASL 日志",
			Group:  model.GroupLogs,
			Action: model.ClearDir,
			Paths:  []string{"/var/log"},
			Risk:   model.Safe,
			Sudo:   true,
			Note:   "删除后目录保留，日志服务会自动重建文件。",
		},
		{
			ID:     "library-logs",
			Name:   "全局应用日志",
			Desc:   "/Library/Logs 下的系统级应用日志与崩溃报告",
			Group:  model.GroupLogs,
			Action: model.ClearDir,
			Paths:  []string{"/Library/Logs"},
			Risk:   model.Safe,
			Sudo:   true,
		},
		{
			ID:     "user-logs",
			Name:   "用户应用日志",
			Desc:   "~/Library/Logs 下当前用户的日志、崩溃报告与诊断报告",
			Group:  model.GroupLogs,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Logs")},
			Risk:   model.Safe,
		},
		{
			ID:     "crash-reporter-system",
			Name:   "系统崩溃报告",
			Desc:   "/Library/Application Support/CrashReporter",
			Group:  model.GroupLogs,
			Action: model.ClearDir,
			Paths:  []string{"/Library/Application Support/CrashReporter"},
			Risk:   model.Safe,
			Sudo:   true,
		},
		{
			ID:     "crash-reporter-user",
			Name:   "用户崩溃报告",
			Desc:   "~/Library/Application Support/CrashReporter",
			Group:  model.GroupLogs,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Application Support/CrashReporter")},
			Risk:   model.Safe,
		},
		{
			ID:       "var-folders-cache",
			Name:     "系统 per-user 缓存",
			Desc:     "/private/var/folders 下每个用户的 C（cache）目录，常被忽视但可能很大",
			Group:    model.GroupLogs,
			Action:   model.ClearDir,
			Patterns: []string{"/private/var/folders/*/*/C"},
			Risk:     model.Safe,
			Sudo:     true,
			Note:     "系统缓存，可安全重建；正在运行的应用可能需要重启。",
		},
		{
			ID:         "var-folders-temp",
			Name:       "系统临时文件",
			Desc:       "/private/var/folders 下的 T（temp）目录，仅清理 7 天前的文件",
			Group:      model.GroupLogs,
			Action:     model.PruneFiles,
			Patterns:   []string{"/private/var/folders/*/*/T"},
			MinAgeDays: 7,
			Risk:       model.Caution,
			Sudo:       true,
		},
		{
			ID:         "private-tmp",
			Name:       "临时目录",
			Desc:       "/private/tmp 下 7 天前的文件",
			Group:      model.GroupLogs,
			Action:     model.PruneFiles,
			Paths:      []string{"/private/tmp"},
			MinAgeDays: 7,
			Risk:       model.Caution,
			Sudo:       true,
			Note:       "正在运行的程序可能仍在使用其中的文件，因此只删旧文件。",
		},

		// ───────────────────────── 应用缓存 ─────────────────────────
		{
			ID:     "user-caches",
			Name:   "用户应用缓存",
			Desc:   "~/Library/Caches，全用户级缓存（含 Homebrew、pip、Yarn、Xcode 等）",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Caches")},
			Risk:   model.Safe,
			Note:   "缓存会自动重建。少数应用可能要求重新登录或首次打开变慢。",
		},
		{
			ID:       "container-caches",
			Name:     "沙盒应用缓存",
			Desc:     "~/Library/Containers/*/Data/Library/Caches",
			Group:    model.GroupCaches,
			Action:   model.ClearDir,
			Patterns: []string{j(home, "Library/Containers/*/Data/Library/Caches")},
			Risk:     model.Safe,
		},
		{
			ID:       "group-container-caches",
			Name:     "共享容器缓存",
			Desc:     "~/Library/Group Containers/*/Library/Caches",
			Group:    model.GroupCaches,
			Action:   model.ClearDir,
			Patterns: []string{j(home, "Library/Group Containers/*/Library/Caches")},
			Risk:     model.Safe,
		},
		{
			ID:       "chrome-service-worker",
			Name:     "Chrome 站点缓存",
			Desc:     "各 profile 的 Service Worker / PWA 离线缓存，往往有数 GB",
			Group:    model.GroupCaches,
			Action:   model.ClearDir,
			Patterns: []string{j(chrome, "*/Service Worker")},
			Risk:     model.Safe,
			Note:     "不影响书签、密码和登录状态；PWA 首次打开会重新缓存。Chrome 运行时建议先退出。",
		},
		{
			ID:     "chrome-components",
			Name:   "Chrome 组件缓存",
			Desc:   "组件包、语音语言包、屏幕理解与优化指南模型等可重新下载的组件",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths: []string{
				j(chrome, "component_crx_cache"),
				j(chrome, "SODALanguagePacks"),
				j(chrome, "screen_ai"),
				j(chrome, "optimization_guide_model_store"),
				j(chrome, "OptGuideOnDeviceClassifierModel"),
			},
			Risk: model.Safe,
			Note: "Chrome 会在需要时重新下载。",
		},
		{
			ID:     "chrome-ondevice-model",
			Name:   "Chrome 端侧 AI 模型",
			Desc:   "OptGuideOnDeviceModel，Chrome 内置的端侧模型，通常约 4 GB",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths:  []string{j(chrome, "OptGuideOnDeviceModel")},
			Risk:   model.Caution,
			Note:   "删掉后用到相关功能时会重新下载（数 GB 流量）。",
		},
		{
			ID:     "vscode-cache",
			Name:   "VS Code 缓存",
			Desc:   "扩展安装包、编译缓存、GPU 缓存等（不含设置与工作区数据）",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths: []string{
				j(appSupport, "Code/Cache"),
				j(appSupport, "Code/CachedExtensionVSIXs"),
				j(appSupport, "Code/CachedData"),
				j(appSupport, "Code/Code Cache"),
				j(appSupport, "Code/GPUCache"),
			},
			Risk: model.Safe,
			Note: "设置、扩展、历史记录不受影响；首次启动略慢。",
		},
		{
			ID:     "trae-cache",
			Name:   "Trae 缓存",
			Desc:   "VS Code 内核的渲染缓存、扩展缓存与分区数据",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths: []string{
				j(appSupport, "Trae/Partitions"),
				j(appSupport, "Trae/CachedData"),
				j(appSupport, "Trae/Cache"),
				j(appSupport, "Trae/Code Cache"),
				j(appSupport, "Trae/GPUCache"),
			},
			Risk: model.Safe,
			Note: "不含 User 配置与项目数据。",
		},
		{
			ID:     "doubao-cache",
			Name:   "豆包缓存",
			Desc:   "gecko 网页资源缓存与热更新包",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths: []string{
				j(appSupport, "Doubao/gecko_cache"),
				j(appSupport, "Doubao/hot_fix"),
				j(appSupport, "Doubao/GPUCache"),
				j(appSupport, "Doubao/Code Cache"),
			},
			Risk: model.Safe,
			Note: "聊天记录与登录状态不受影响。",
		},
		{
			ID:     "qclaw-cache",
			Name:   "QClaw 缓存",
			Desc:   "QClaw 的网页与运行时缓存",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths:  []string{j(appSupport, "QClaw/Cache")},
			Risk:   model.Safe,
		},
		{
			ID:     "saved-state",
			Name:   "窗口恢复状态",
			Desc:   "~/Library/Saved Application State，应用上次退出时的窗口状态",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Saved Application State")},
			Risk:   model.Caution,
			Note:   "删除后应用下次启动不会恢复上次的窗口布局。",
		},
		{
			ID:     "system-caches",
			Name:   "系统级缓存",
			Desc:   "/Library/Caches",
			Group:  model.GroupCaches,
			Action: model.ClearDir,
			Paths:  []string{"/Library/Caches"},
			Risk:   model.Caution,
			Sudo:   true,
			Note:   "系统级缓存，重建前部分服务可能短暂变慢。",
		},

		// ───────────────────────── 开发者缓存 ─────────────────────────
		{
			ID:     "xcode-derived",
			Name:   "Xcode DerivedData",
			Desc:   "Xcode 的编译中间产物，删掉后重新编译即可",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Developer/Xcode/DerivedData")},
			Risk:   model.Safe,
		},
		{
			ID:     "xcode-archives",
			Name:   "Xcode Archives",
			Desc:   "归档的构建产物，用于重新导出 IPA / 提交 App Store",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Developer/Xcode/Archives")},
			Risk:   model.Caution,
			Note:   "删掉后无法再用旧归档导出安装包。",
		},
		{
			ID:       "xcode-devicesupport",
			Name:     "iOS DeviceSupport",
			Desc:     "真机调试用的系统符号文件，每个 iOS 版本约 2-6 GB",
			Group:    model.GroupDev,
			Action:   model.ClearDir,
			Patterns: []string{j(home, "Library/Developer/Xcode/*DeviceSupport")},
			Risk:     model.Caution,
			Note:     "删掉后首次连接对应版本设备会重新生成（耗时较长）。",
		},
		{
			ID:     "xcode-previews",
			Name:   "SwiftUI Previews",
			Desc:   "SwiftUI 预览缓存",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Developer/Xcode/UserData/Previews")},
			Risk:   model.Safe,
		},
		{
			ID:     "xcode-docs",
			Name:   "Xcode 文档缓存",
			Desc:   "~/Library/Developer/Xcode/DocumentationCache",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Developer/Xcode/DocumentationCache")},
			Risk:   model.Safe,
		},
		{
			ID:     "coresim-caches",
			Name:   "模拟器缓存",
			Desc:   "CoreSimulator 的缓存与临时镜像",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Developer/CoreSimulator/Caches")},
			Risk:   model.Safe,
		},
		{
			ID:     "coresim-unavailable",
			Name:   "失效模拟器",
			Desc:   "删除当前 Xcode 无法使用的模拟器设备",
			Group:  model.GroupDev,
			Action: model.RunCommand,
			Cmd:    []string{"xcrun", "simctl", "delete", "unavailable"},
			Risk:   model.Safe,
		},
		{
			ID:     "brew-cleanup",
			Name:   "Homebrew 旧版本",
			Desc:   "brew cleanup --prune=all，删除旧版本包与下载缓存",
			Group:  model.GroupDev,
			Action: model.RunCommand,
			Cmd:    []string{"brew", "cleanup", "--prune=all"},
			Risk:   model.Safe,
		},
		{
			ID:     "npm-cache",
			Name:   "npm 缓存",
			Desc:   "~/.npm/_cacache",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, ".npm/_cacache")},
			Risk:   model.Safe,
		},
		{
			ID:     "bun-cache",
			Name:   "Bun 缓存",
			Desc:   "~/.bun/install/cache，Bun 的包下载缓存",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, ".bun/install/cache")},
			Risk:   model.Safe,
			Note:   "下次安装依赖会重新下载。",
		},
		{
			ID:     "pnpm-store",
			Name:   "pnpm store",
			Desc:   "pnpm 全局内容寻址存储",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/pnpm/store")},
			Risk:   model.Caution,
			Note:   "删掉后现有项目的 node_modules 仍可用，但重装会重新下载。",
		},
		{
			ID:     "cargo-cache",
			Name:   "Cargo 缓存",
			Desc:   "Rust 依赖的下载缓存与 git 数据库",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, ".cargo/registry/cache"), j(home, ".cargo/git/db")},
			Risk:   model.Caution,
		},
		{
			ID:     "gradle-caches",
			Name:   "Gradle 缓存",
			Desc:   "~/.gradle/caches",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, ".gradle/caches")},
			Risk:   model.Caution,
			Note:   "下次构建会重新下载依赖。",
		},
		{
			ID:     "m2-repo",
			Name:   "Maven 本地仓库",
			Desc:   "~/.m2/repository",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, ".m2/repository")},
			Risk:   model.Caution,
		},
		{
			ID:     "go-modcache",
			Name:   "Go 模块缓存",
			Desc:   "~/go/pkg/mod，等同于 go clean -modcache",
			Group:  model.GroupDev,
			Action: model.ClearDir,
			Paths:  []string{j(home, "go/pkg/mod")},
			Risk:   model.Caution,
			Note:   "下次 go build 会重新下载依赖。",
		},
		{
			ID:     "docker-prune",
			Name:   "Docker 清理",
			Desc:   "docker system prune -af --volumes，删除所有未使用镜像、容器、卷、构建缓存",
			Group:  model.GroupDev,
			Action: model.RunCommand,
			Cmd:    []string{"docker", "system", "prune", "-af", "--volumes"},
			Risk:   model.Dangerous,
			OptIn:  true,
			Note:   "会删除未运行的容器与其数据卷，不可恢复。",
		},

		// ───────────────────────── 系统与快照 ─────────────────────────
		{
			ID:     "sleepimage",
			Name:   "休眠镜像",
			Desc:   "/private/var/vm/sleepimage，睡眠时写入内存的镜像",
			Group:  model.GroupSystem,
			Action: model.RemoveDir,
			Paths:  []string{"/private/var/vm/sleepimage"},
			Risk:   model.Caution,
			Sudo:   true,
			Note:   "删除后系统可能重建；如要长期关闭可用 sudo pmset -a hibernatemode 0。",
		},
		{
			ID:     "tm-snapshots",
			Name:   "Time Machine 本地快照",
			Desc:   "APFS 本地快照，常占用数十 GB 却不在「关于本机」里显示",
			Group:  model.GroupSystem,
			Action: model.RunCommand,
			Cmd:    []string{"tmutil", "thinlocalsnapshots", "/", "999999999999", "4"},
			Risk:   model.Safe,
			Sudo:   true,
			Note:   "只删除本地快照，不影响 Time Machine 备份盘上的历史备份。",
		},
		{
			ID:       "swap",
			Name:     "交换文件",
			Desc:     "/private/var/vm 下的 swapfile，由系统管理",
			Group:    model.GroupSystem,
			Action:   model.ReportOnly,
			Patterns: []string{"/private/var/vm/swapfile*"},
			Risk:     model.Dangerous,
			Note:     "不要手动删除，重启后系统会自行回收。此项仅统计。",
		},

		// ───────────────────────── 废纸篓 ─────────────────────────
		{
			ID:     "user-trash",
			Name:   "当前用户废纸篓",
			Desc:   "~/.Trash",
			Group:  model.GroupTrash,
			Action: model.ClearDir,
			Paths:  []string{j(home, ".Trash")},
			Risk:   model.Caution,
			Note:   "永久删除，无法恢复。",
		},
		{
			ID:       "volumes-trash",
			Name:     "外置磁盘废纸篓",
			Desc:     "/Volumes/*/.Trashes",
			Group:    model.GroupTrash,
			Action:   model.ClearDir,
			Patterns: []string{"/Volumes/*/.Trashes"},
			Risk:     model.Caution,
			Sudo:     true,
			Note:     "外接硬盘/ U 盘上的废纸篓。",
		},

		// ───────────────────────── 媒体与大文件 ─────────────────────────
		{
			ID:     "ios-backup",
			Name:   "iOS 设备备份",
			Desc:   "~/Library/Application Support/MobileSync/Backup，每台设备可达数十 GB",
			Group:  model.GroupMedia,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Application Support/MobileSync/Backup")},
			Risk:   model.Dangerous,
			OptIn:  true,
			Note:   "删除后无法从本机恢复 iPhone/iPad。建议先用「访达」管理备份。",
		},
		{
			ID:     "mail-downloads",
			Name:   "邮件附件缓存",
			Desc:   "Mail.app 下载的附件",
			Group:  model.GroupMedia,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Library/Containers/com.apple.mail/Data/Library/Mail Downloads")},
			Risk:   model.Caution,
			Note:   "附件在需要时会从服务器重新下载。",
		},
		{
			ID:     "photos-derivatives",
			Name:   "照片衍生文件",
			Desc:   "照片图库的缩略图与编辑预览缓存",
			Group:  model.GroupMedia,
			Action: model.ClearDir,
			Paths:  []string{j(home, "Pictures/Photos Library.photoslibrary/resources/derivatives")},
			Risk:   model.Caution,
			Note:   "删掉后「照片」会重新生成缩略图，首次打开会明显变慢。",
		},
		{
			ID:         "downloads-old",
			Name:       "下载目录旧文件",
			Desc:       "~/Downloads 中 90 天未修改的文件，移入废纸篓（可恢复）",
			Group:      model.GroupMedia,
			Action:     model.TrashFiles,
			Paths:      []string{j(home, "Downloads")},
			MinAgeDays: 90,
			Risk:       model.Caution,
			OptIn:      true,
			Note:       "只是移到废纸篓，不会直接删除。请先确认没有需要的安装包。",
		},
		{
			ID:     "steam-games",
			Name:   "Steam 游戏库",
			Desc:   "Steam 安装的游戏",
			Group:  model.GroupMedia,
			Action: model.ReportOnly,
			Paths:  []string{j(home, "Library/Application Support/Steam/steamapps")},
			Risk:   model.Dangerous,
			OptIn:  true,
			Note:   "仅统计并展示，避免误删游戏。",
		},
	}
}

// IDs 返回所有 ID（排序后），供补全与错误提示使用。
func IDs() []string {
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		out = append(out, t.ID)
	}
	sort.Strings(out)
	return out
}

// SafeSelect 返回「安全」级可清理目标（Risk == Safe，且不是仅统计项），
// 用于定时自动清理等只应执行安全级清理的场景。
//
// groups 支持分组名或目标 ID（与 Select 相同的解析规则），
// 为空 / 全空时返回全部非 OptIn 的安全级目标；
// 显式指定安全级目标 ID 时同样纳入白名单（如 docker-prune 虽 OptIn 但风险为危险，不会被选）。
func SafeSelect(groups []string) []*model.Target {
	selected := Select(groups, false)
	out := make([]*model.Target, 0, len(selected))
	for _, t := range selected {
		if t.Risk != model.Safe {
			continue
		}
		if t.Action == model.ReportOnly {
			continue
		}
		out = append(out, t)
	}

	// 显式指定 ID：即使 OptIn 也不会被 Select 过滤，这里再按「安全」做最终闸门。
	explicit := map[string]bool{}
	for _, g := range groups {
		g = strings.ToLower(strings.TrimSpace(g))
		if g == "" {
			continue
		}
		if ByID(g) != nil {
			explicit[g] = true
		}
	}
	if len(explicit) > 0 {
		out = out[:0]
		for _, g := range groups {
			if !explicit[strings.ToLower(strings.TrimSpace(g))] {
				continue
			}
			if t := ByID(strings.ToLower(strings.TrimSpace(g))); t != nil && t.Risk == model.Safe && t.Action != model.ReportOnly {
				out = append(out, t)
			}
		}
	}
	return out
}
