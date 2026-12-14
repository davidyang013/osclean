# osclean

![Osclean 桌面版：扫描结果与清理界面](docs/screenshots/desktop.png)

macOS 磁盘空间优化工具。一个零依赖的单文件 Go 命令行程序，外加一个原生 SwiftUI 桌面版；两者共用同一套清理引擎与安全模型。

它专注的不是「再做一个 Cleaner」，而是那些**在「系统设置 → 储存空间」里几乎看不见、却常年吃掉好几个 GB** 的目录：统一日志、应用缓存、Xcode 衍生数据、微信 / 飞书的 Group Containers、Time Machine 本地快照……

[![macOS 14+](https://img.shields.io/badge/macOS-14%2B-007AFF?logo=apple&logoColor=white)](https://developer.apple.com/macos/)
[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Swift 6](https://img.shields.io/badge/Swift-6-F05138?logo=swift&logoColor=white)](https://swift.org/)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)
[![Download DMG](https://img.shields.io/badge/Download-DMG%20v0.1.0-007AFF?logo=apple&logoColor=white)](https://github.com/davidyang013/osclean/releases/latest/download/Osclean-0.1.0.dmg)

```text
$ osclean

系统日志
  ✓ 统一日志库（logd）           2.3 GiB
       macOS 统一日志的主存储…
  ✓ 系统 per-user 缓存           716.4 MiB
  ...
应用缓存
  ✓ 用户应用缓存                 12.8 GiB
  ...
────────────────────────────────────────
  可回收合计 24.6 GiB
  安全 18.2 GiB   谨慎 6.4 GiB   危险 0 B

  磁盘 340.5 GiB / 460.4 GiB 已用 · 120.0 GiB 可用
```

## 目录

- [下载安装](#下载安装)
- [它能做什么](#它能做什么)
- [为什么单独做系统日志](#为什么单独做系统日志)
- [安装](#安装)
- [快速开始](#快速开始)
- [命令行用法](#命令行用法)
  - [清理分组](#清理分组)
  - [微信 / 飞书瘦身](#微信--飞书瘦身)
  - [重复文件](#重复文件)
  - [每日定时清理](#每日定时清理)
  - [执行历史与累计节省](#执行历史与累计节省)
- [桌面版](#桌面版)
- [安全模型](#安全模型)
- [权限与 TCC](#权限与-tcc)
- [架构](#架构)
- [开发](#开发)
- [常见问题](#常见问题)
- [许可证](#许可证)

## 下载安装

**[下载 Osclean-0.1.0.dmg](https://github.com/davidyang013/osclean/releases/latest/download/Osclean-0.1.0.dmg)** · [查看所有版本](https://github.com/davidyang013/osclean/releases)

> DMG 为 **Universal** 版本（x86_64 + arm64），一个包同时支持 Intel 与 Apple Silicon，要求 macOS 14+。

1. 打开 DMG，把 `Osclean.app` 拖进「应用程序」
2. 首次打开若提示「无法验证开发者」：右键点 App → 「打开」，或执行
   ```bash
   xattr -cr /Applications/Osclean.app
   ```
3. 首次使用微信 / 飞书 / 废纸篓扫描前，在「系统设置 → 隐私与安全性 → 完全磁盘访问权限」中勾选 `Osclean.app`，然后**退出并重启 App**

App 为 ad-hoc 签名，未做 Developer ID 签名与公证，因此下载后会触发 Gatekeeper 提示。源码构建方式见[安装](#安装)。

## 它能做什么

| 能力 | CLI | 桌面版 | 说明 |
| :--- | :--- | :--- | :--- |
| 磁盘占用扫描 | ✅ | ✅ | 分组展示、体积排序、流式刷新 |
| 分级清理 | ✅ | ✅ | 安全 / 谨慎 / 危险三级，危险项永不默认勾选 |
| 系统日志专项 | ✅ | ✅ | 优先 `log erase --all`，失败时退化清理 `Diagnostics` |
| 微信 / 飞书瘦身 | ✅ | ✅ | 按目录分类，数据库与聊天记录永不进入清理列表 |
| 重复文件回收 | ✅ | ✅ | 大小 → 部分哈希 → SHA-256 三级比对，默认转硬链接而非删除 |
| 大目录 / 大文件分析 | ✅ | ✅ | 按路径查看占用排行 |
| 每日定时清理 | ✅ | ⚠️ | 基于 launchd，默认只清「安全」级；桌面端已对接底层调用，界面入口待接入 |
| 环境自检 | ✅ | ✅ | `doctor` 检查 sudo、TCC、快照等 |

所有清理都遵循同一条原则：**先扫描、后确认、真实测量释放量**。默认只报告不删除，清理前后会重新测量，不虚报数字。

## 为什么单独做系统日志

macOS 的统一日志由 `logd` 写入 `/var/db/diagnostics`，同时 `/var/db/uuidtext` 存放符号化用的文本片段。它按滚动窗口保留，但在日志量大的机器上：

- 可能长期占用 **2–10 GB**；
- 「系统设置 → 通用 → 储存空间」里基本看不到；
- 用 `du` 看 `/var/log` 只有一百多 MB，容易误以为日志不占空间，其实大头在 `/var/db`。

官方清理方式只有一条：

```bash
sudo log erase --all
```

`osclean` 会优先调用它，失败时自动退化为清空 `Persist` / `Special` / `Diagnostics` 目录。

## 安装

需要 **macOS 14+**、**Go 1.22+**；桌面版还需要 Xcode 命令行工具（含 Swift 6）。项目无第三方 Go / Swift 依赖。

```bash
git clone https://github.com/davidyang013/osclean.git
cd osclean

make build          # 生成 ./osclean
make install        # 可选：安装到 /usr/local/bin/osclean
```

桌面版：

```bash
make app            # 构建 CLI + SwiftUI + 图标 + ad-hoc 签名
open desktop/build/Osclean.app

make install-desktop   # 可选：安装到 /Applications
make dmg               # 可选：打包 DMG
```

> App 使用 ad-hoc 签名，适合本机使用；若分发给他人，需要 Developer ID 签名并公证。

## 快速开始

```bash
osclean                       # 扫描并汇总（什么都不删）
osclean logs --apply          # 系统日志专项清理（通常收益最大）
osclean clean caches --apply  # 应用缓存
osclean doctor                # 环境自检：sudo / TCC / 磁盘
osclean analyze ~ --files     # 看看个人目录里的大文件
```

图形界面：

1. `make app && open desktop/build/Osclean.app`
2. 左侧选「清理」，等扫描完成；勾选想清理的项目（危险项需显式确认）
3. 点「清理所选」；需要管理员权限的项目会弹出 macOS 授权窗口

## 命令行用法

```bash
osclean scan --all            # 含 Docker / iOS 备份 / 旧下载等需显式启用的项目
osclean scan logs --json      # 脚本化输出
osclean scan --stream --json  # NDJSON 流式输出（桌面版使用）

osclean logs                  # 系统日志专项报告
osclean logs --apply          # 清理系统日志

osclean clean logs caches     # 演练：只打印计划
osclean clean logs caches --apply
osclean clean --all --apply   # 含「谨慎」级
osclean clean docker-prune --apply   # 显式指定危险项

osclean analyze ~/Library --files
osclean doctor
```

### 清理分组

| 分组 | 内容 |
| :--- | :--- |
| `logs` | 统一日志、系统诊断、`/var/log`、崩溃报告、per-user 缓存 |
| `caches` | `~/Library/Caches`、Chrome 站点/组件/端侧模型、VS Code / Trae / 豆包 / QClaw 缓存、沙盒容器、窗口状态 |
| `dev` | Xcode、模拟器、Homebrew、npm / pnpm / Bun / Cargo / Gradle / Maven / Go |
| `system` | Time Machine 本地快照、休眠镜像 |
| `trash` | 用户废纸篓、外置磁盘废纸篓 |
| `media` | iOS 备份、邮件附件、照片衍生文件、旧下载、Steam |
| `im` | 微信 / 飞书缓存、图片视频、接收的文件 |

> Chrome 的 Service Worker（PWA 离线缓存）和端侧 AI 模型不在 `~/Library/Caches`，而在 `~/Library/Application Support/Google/Chrome`。前者常有数 GB，清理不影响书签、密码和登录状态；端侧模型删掉后用到时会重新下载。Electron 系应用（VS Code、Trae、豆包、QClaw）的缓存同理，单独列成了目标。

### 微信 / 飞书瘦身

这两个应用的数据不在 `~/Library/Caches`，而在 TCC 保护的 Group Containers 里，「储存空间」里也算进「系统数据」，普通清理扫不到。

```bash
osclean wechat                # 占用拆解
osclean wechat --explore      # 列出最大的子目录，看清 20GB 到底在哪
osclean wechat --clean-cache  # 只清缓存/日志（安全）
osclean wechat --all          # 再加图片/视频/表情缓存（谨慎）
osclean wechat --clean-files  # 接收的文件（危险，需输入 DELETE）
osclean feishu --clean-cache
```

```text
微信  运行中（WeChat），建议先退出
  数据目录 ~/Library/Group Containers/5A4RE8SF68.com.tencent.xinWeChat

  ✓ 缓存                        1.2 GiB
  ✓ 日志                       34.0 MiB
  ! 图片 / 视频 / 表情          8.4 GiB
  ‼ 接收的文件                  6.2 GiB
  ────────────────────────────────────────────
  · 聊天记录 / 数据库（受保护）   3.9 GiB
  · 其他                        0.8 GiB
  ────────────────────────────────────────────
    合计                       20.3 GiB
```

**分类规则**（按目录名，宁可少删）：

| 类别 | 例子 | 处理 |
| :--- | :--- | :--- |
| 缓存 / 日志 | `Cache` `GPUCache` `Code Cache` `aha` `logs` | 直接清，自动重建 |
| 图片 / 视频 | `MessageTemp` `attach` `image` `video` `voice2` `Sticker` | 谨慎，服务器可重下 |
| 接收的文件 | `File` `Download` `received` | 危险，本地可能是唯一副本 |
| 数据库 | `msg` `sdk_storage` `Backup` `*.db` | **永远不动** |

两条硬规则：

1. **应用运行中拒绝清理**（微信/飞书会持续写缓存，边跑边删容易异常），确认要删就加 `--force`。
2. **聊天记录、数据库、备份目录永不进入清理列表**，无论什么参数。

### 重复文件

通用能力，不限于微信：

```bash
osclean dupes ~/Downloads              # 只读报告
osclean dupes ~/Downloads --dedupe     # 回收（把副本换成硬链接）
osclean dupes ~/Pictures --min-size 1M --json
```

三级比对，避免读取全部数据：

1. 按文件大小分组，大小唯一的直接排除；
2. 同尺寸文件取前 128 KB 做部分哈希；
3. 部分哈希也相同的，才做完整 SHA-256。

**回收方式默认是硬链接，不是删除。** 重复的两条路径都继续存在、内容一致，只是共享同一份磁盘数据，因此不会破坏应用里保存的文件引用。同一 inode 的多条路径会被识别为硬链接，不会重复计算。保留策略 `--keep`：`earliest`（默认）、`newest`、`shortest`；数据库文件（`.db` / `.sqlite` / `-wal` / `-shm`）永远跳过。

微信的「一份内容存多份」按机制拆解：

| 文件 | 含义 | 处理 |
| :--- | :--- | :--- |
| `.dat` | 原图 / 预览 | 聊天记录依赖，保留 |
| `_t.dat` | 缩略图 | 有原图时可删（无原图的会丢最后的预览） |
| `_h.dat` | 高清副本 | 有原图时可删，重看时自动重新下载 |
| `_raw.mp4` | 视频原始档 | 有转码版时可删，**画质永久降级** |
| `cache/` | 聊天 / 网页缓存 | 可重建 |

对应参数：`--clean-hd`（收益最大且可重下）、`--clean-thumbs`、`--clean-raw`（会失去原始画质）、`--clean-cache`。这些操作都要求应用已退出（或显式 `--force`），且默认演练，加 `-y` 才执行。

### 每日定时清理

默认只清「安全」级，不会触碰「谨慎 / 危险」级；复用同一套白名单、符号链接检查、路径逃逸检查与风险分级。

机制是生成并安装一个 launchd LaunchAgent（`~/Library/LaunchAgents/com.osclean.clean.plist`），通过 `StartCalendarInterval` 每天在指定时间执行：

```bash
osclean clean --apply -y --json [--group <csv>]
```

后台运行时通过环境变量 `OSCLEAN_SCHEDULED=1` 进入「定时模式」：无 TTY 时不做交互式 sudo 密码输入，能自动清的才清，否则记入错误日志。

```bash
osclean schedule install --time 03:30              # 安装，默认 03:30、全部安全类别
osclean schedule install --time 04:15 --groups logs,caches
osclean schedule status                            # 查看状态
osclean schedule status --json                     # 脚本化输出
osclean schedule run                               # 立即执行一次
osclean schedule uninstall                         # 卸载
```

- `--time`：每天执行时间，格式 `HH:MM`，默认 `03:30`。
- `--groups`：清理类别白名单，逗号分隔；空表示全部安全类别。
- 配置在 `~/.osclean/schedule.json`（`enabled / time / groups / lastRunAt / lastFreed`）。
- 每次结果写入 `~/Library/Logs/osclean/clean.log`，错误写入 `clean-error.log`。

桌面版在侧栏「工具 → 计划任务」里提供同一份配置的图形界面（开关、每日时间、分组白名单、立即执行、卸载），与 CLI 共用 `~/.osclean/schedule.json`。如果提示「定时任务指向旧的 App 位置」，点「重新安装」即可。

> 想连「谨慎」级一起自动清，目前仍需手动执行 `osclean clean --all --apply`；「危险」级永远需要显式指定 ID 并输入 `DELETE`。

### 执行历史与累计节省

每次实际清理（`clean --apply`、`logs --apply`、微信 / 飞书清理、重复文件回收）都会追加一条记录到 `~/.osclean/history.jsonl`，包含时间、触发方式、分组、释放量与结果；**不记录具体文件路径**。

```bash
osclean history              # 汇总 + 最近 50 条
osclean history --json       # 脚本化输出（summary + entries）
osclean history --limit 10   # 只看最近 10 条
```

`summary` 包含 `totalFreed`（累计释放）、`runs`、`okRuns`、`failedRuns`、`lastRunAt`、`since`。定时任务触发的记录 `trigger` 为 `schedule`，手动执行为 `manual`，因此不会重复计数。

> 累计值从启用本版本开始统计；升级前的执行没有记录，不从 `lastFreed` 推算。

## 桌面版

SwiftUI 原生界面 + 内置 Go 引擎，无 Electron / Tauri，无额外运行时依赖。扫描走 NDJSON 流式输出，边扫边显示；需要 sudo 的项目通过 `osascript ... with administrator privileges` 弹窗授权，并显式传入 `SUDO_USER` / `HOME`，避免 root 下解析到 `/var/root`。

```bash
make app
open desktop/build/Osclean.app
```

- **概览**（默认首页）：累计节省、上次 / 下次清理、磁盘状态、最近执行记录与快捷操作
- **清理**：按分组展示，安全 / 谨慎 / 危险标签、体积排序、逐项勾选
- **重复文件**：扫描 + 硬链接回收
- **空间分析**：目录占用排行
- **微信 / 飞书**：专项分析与清理
- **计划任务**：每日定时清理设置（开关 / 时间 / 白名单 / 立即执行 / 卸载）
- **历史记录**：每次清理结果、累计节省，按「全部 / 定时 / 手动」筛选
- **关于**：显示 CLI 版本、路径，可手动指定其他 `osclean` 二进制

桌面版常驻菜单栏：关掉窗口不会退出进程，点菜单栏图标可重新打开主窗口、立即扫描 / 执行定时清理，并可开启「登录时启动」。定时与历史共用 CLI 的同一份数据，不在 App 内另存一份。

快捷键：`⌘R` 重新扫描，`⌘⇧A` 全选安全项，`⌘↩` 清理所选。

> 修改 Go 代码后必须重新 `make app`：App 内置的是构建时的 CLI 副本，否则桌面版仍用旧引擎。更多细节见 [desktop/README.md](desktop/README.md)。

## 安全模型

默认「只扫描不删除」，所有破坏性操作受四层约束：

1. **白名单路径**：只有内置清单里的路径（及其子路径）能被清空。`/`、`/System`、`/Users`、家目录本身、`~/Library` 这类路径会被直接拒绝。
2. **拒绝符号链接**：目标是软链接时直接跳过，避免顺着链接删到别处。
3. **拒绝逃逸**：路径会做 `Clean` + `EvalSymlinks`，`~/Library/Caches/../../.ssh` 这类会被拦下。
4. **风险分级 + 二次确认**：

   | 级别 | 含义 | 默认 |
   | :--- | :--- | :--- |
   | ✓ 安全 | 缓存 / 日志，系统会自动重建 | 需要 `--apply` |
   | ! 谨慎 | 可重建，但会丢窗口状态、需重新下载 | 需要 `--all` |
   | ‼ 危险 | 可能删用户数据（Docker 卷、iOS 备份） | 需显式指定，并输入 `DELETE` |

清理结果用「清理前后重新测量」计算，只报告真实释放量。

## 权限与 TCC

| 场景 | 需要的权限 |
| :--- | :--- |
| `/var/log`、`/var/db/diagnostics`、`/Library/Logs` | **sudo**，程序在需要时提示一次密码 |
| `~/Library/Mail`、`~/Library/Messages`、微信 / 飞书、废纸篓、Chrome 数据 | **完全磁盘访问权限** |
| 桌面版访问上述目录 | 需单独给 `Osclean.app` 勾选，终端的授权不会继承 |

授予完全磁盘访问权限：

1. 系统设置 → 隐私与安全性 → **完全磁盘访问权限**
2. 勾选你使用的终端（Terminal / iTerm / VS Code / OpenCode），或 `Osclean.app`
3. **完全退出并重开终端 / App**（TCC 变更需要重启进程）
4. `osclean doctor` 中对应目录显示「可读」即成功

没有授权时工具会明确显示「无权限」并给出提示，不会误报成 0 B。临时替代方案：`sudo ./osclean wechat --clean-cache`；root 进程会通过 `SUDO_USER` 使用你的真实家目录，不会去动 `/var/root`。授权仍是更稳妥的长期方案。

## 架构

```text
osclean (Go CLI)  ──或──  Osclean.app (SwiftUI)
                              │  Process / AsyncThrowingStream
                              ▼
                    Contents/Resources/osclean
                              │
   ┌──────────────┬───────────┼───────────┬──────────────┐
   ▼              ▼           ▼           ▼              ▼
 catalog       scan        clean       im/dupes      schedule
 目标清单      并发扫描     安全校验    专项能力       launchd
   │              │           │           │              │
   └──────────────┴───────────┴───────────┴──────────────┘
                              ▼
                    model / sysinfo / ui
```

`internal/catalog/catalog.go` 是可清理项目的唯一事实来源：新增清理项只需在那里加一个 `model.Target`，安全层会自动接管。

```text
main.go                  CLI 入口与输出
internal/catalog/        可清理项目清单（唯一事实来源）
internal/scan/           并发目录扫描（块大小、硬链接去重）
internal/clean/          安全校验 + 实际清理动作
internal/im/             微信 / 飞书：目录探测、分类、清理、机制拆解
internal/dupes/          重复文件检测 + 硬链接回收
internal/schedule/       launchd LaunchAgent 生成 / 安装 / 卸载
internal/sysinfo/        磁盘、SIP、快照等系统信息
internal/ui/             颜色、中文宽度对齐、进度条
desktop/Sources/         SwiftUI 界面与 Go CLI 调用层
```

## 最大限度释放空间的推荐顺序

```bash
osclean doctor                      # 先看 sudo / 快照 / 磁盘
osclean logs --apply                # 1. 系统日志（通常 2–10 GB）
osclean clean caches --apply        # 2. 应用缓存
osclean clean dev --apply           # 3. Xcode / 包管理器
osclean clean system --apply        # 4. 本地快照 + 休眠镜像
osclean clean trash --apply         # 5. 废纸篓
osclean wechat --explore            # 6. 微信（先看清再动手）
osclean wechat --dupes              # 7. 微信重复文件 + 存储机制
osclean wechat --clean-hd           # 8. 高清副本（可重新下载）
osclean wechat --clean-cache        # 9. 微信缓存 + 日志
osclean feishu --explore            # 10. 飞书
osclean dupes ~/Downloads           # 11. 个人目录里的重复文件
osclean analyze ~ --files           # 12. 再看个人大文件
```

进一步（谨慎）：

```bash
osclean clean --all --apply               # 谨慎级一起清
osclean clean docker-prune --apply        # Docker 未使用镜像/卷
osclean clean ios-backup --apply          # iOS 备份（不可恢复）
```

> Time Machine 本地快照经常占用几十 GB，且在「储存空间」里被算作「系统数据」。`osclean clean system` 用 `tmutil thinlocalsnapshots` 处理，只删本地快照，不影响备份盘。

## 开发

```bash
make fmt        # gofmt
make vet        # go vet
make test       # go test ./...
make build      # 构建 CLI
make app        # 构建桌面版
```

## 常见问题

**Q：扫描出来微信 / 飞书 / 废纸篓是 0 B？**
A：没有授予完全磁盘访问权限，或授予后没重启进程。见[权限与 TCC](#权限与-tcc)。

**Q：桌面版和 CLI 的定时任务状态不同步？**
A：两者读写同一份 `~/.osclean/schedule.json`，状态是互通的；若仍不一致，用 `osclean schedule status` 查看权威状态。

**Q：为什么有些项显示「危险」却不能勾选？**
A：危险项默认永不选中，必须在终端显式指定 ID 并输入 `DELETE`，或在桌面版里手动确认。这是刻意设计。

**Q：清理后空间没变大？**
A：可能是硬链接回收（路径还在，只是共享数据），或有进程仍在写入缓存。先退出相关应用再试；也可用 `osclean doctor` 复核。

## 许可证

[MIT](LICENSE) © davidyang013
