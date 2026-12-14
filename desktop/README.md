# Osclean Desktop

`osclean` 的 macOS 原生桌面版：SwiftUI 界面 + 同一个 Go 清理引擎。项目总览见 [README.md](../README.md)。

- SwiftPM 构建，无 Electron / Tauri，无第三方 Swift 依赖
- 清理逻辑、安全白名单、风险分级全部复用 CLI
- 扫描使用 NDJSON 流式输出，边扫边显示
- 需要 sudo 的项目通过 macOS 管理员授权窗口执行
- 支持重复文件硬链接回收（不删除路径）、空间分析、微信 / 飞书专项清理

## 构建

要求：macOS 14+、Xcode（含 Swift 工具链）、Go 1.22+。默认产出 **Universal** 二进制（x86_64 + arm64），一个 App 同时支持 Intel 与 Apple Silicon。

```bash
# 在项目根目录（git clone 后）
make app            # 构建 CLI + SwiftUI + 图标 + ad-hoc 签名
make run-app        # 构建并打开
```

产物：

```
desktop/build/Osclean.app
```

也可以直接运行：

```bash
./desktop/build.sh
```

构建脚本会依次：

1. 用 `go build` 分别编译 arm64 / amd64，再 `lipo -create` 合成 `desktop/build/osclean-backend`
2. 用 `swift build -c release --triple` 分别编译 arm64 / x86_64，再 `lipo -create` 合成 SwiftUI 可执行文件
3. 生成 `AppIcon.icns`
4. 把 CLI 复制到 `Osclean.app/Contents/Resources/osclean`
5. 用 ad-hoc 签名（`codesign --sign -`）

## 运行 / 安装

```bash
open desktop/build/Osclean.app

# 安装到「应用程序」
make install-desktop
# 或
ditto desktop/build/Osclean.app /Applications/Osclean.app
```

打包 DMG：

```bash
make dmg
# 产物：desktop/build/Osclean-<version>.dmg
```

> app 使用 ad-hoc 签名，适合本机使用。若要分发给别人，需要 Developer ID 签名并公证。

## 首次使用：完全磁盘访问权限

桌面版是独立进程，终端已有的「完全磁盘访问权限」不会自动继承。

如果微信 / 飞书 / 废纸篓显示为 0：

1. 打开「系统设置 → 隐私与安全性 → 完全磁盘访问权限」
2. 点 `+`，选择 `Osclean.app`（`/Applications` 或 `desktop/build` 里的那个）
3. 打开开关，退出并重新启动 Osclean

## 功能

- **清理**：按分组展示全部项目，支持安全 / 谨慎 / 危险标签、体积排序、逐项勾选
- **流式扫描**：`scan --json --stream --all`，每扫完一项立即刷新
- **管理员项目**：选中的 sudo 项目通过 `osascript ... with administrator privileges` 执行，并在命令里显式传入 `SUDO_USER` / `HOME`，避免 root 下解析到 `/var/root`
- **重复文件**：`dupes --json` 扫描，`dupes --dedupe` 用硬链接回收，不删除任何路径
- **空间分析**：`analyze --json` 查看目录占用
- **微信 / 飞书**：`im --json` 查看分类与可清理项，单项执行 `wechat` / `feishu` 专项清理
- **定时清理**：底层已封装 `schedule` 调用（与 CLI 共用 `~/.osclean/schedule.json`），界面入口待接入
- **关于**：显示 CLI 版本、路径，可手动指定其他 `osclean` 二进制

快捷键：`⌘R` 重新扫描，`⌘⇧A` 全选安全项，`⌘↩` 清理所选。

## 工作方式

```
SwiftUI (AppStore)
   │  Process / AsyncThrowingStream
   ▼
Osclean.app/Contents/Resources/osclean
   │
   ├─ scan --json --stream --all     # NDJSON 流式扫描
   ├─ clean <ids> --apply -y --json  # 显式 ID 清理
   ├─ dupes ... --json / --dedupe
   ├─ im --json / wechat / feishu
   └─ analyze ... --json
```

二进制查找顺序：

1. 「关于」里手动指定的路径（保存在 UserDefaults）
2. app 内置的 `Contents/Resources/osclean`
3. `/usr/local/bin/osclean`
4. `~/Desktop/osclean/osclean`
5. `/opt/homebrew/bin/osclean`
6. `~/.local/bin/osclean`

## 更新 CLI 后

app 内置的是构建时的 CLI 副本。修改 Go 代码后必须重新打包：

```bash
make app
```

否则桌面版仍会使用旧引擎。

## 文件结构

```
desktop/
  Package.swift                     SwiftPM 清单（macOS 14+）
  Sources/OscleanDesktop/
    OscleanApp.swift                @main 入口、菜单快捷键
    AppStore.swift                  状态、选择、清理编排
    CoreClient.swift                CLI 调用、NDJSON、管理员执行
    Models.swift                    JSON 模型（ScanEvent / CleanOutcome …）
    RootView.swift                  侧边栏与主界面
    Components.swift                风险标签、卡片等
    DupesView.swift                 重复文件
    IMView.swift                    微信 / 飞书
    AboutView.swift                 关于与 CLI 路径
  Resources/Info.plist              bundle id com.osclean.desktop
  Scripts/make-icon.swift           生成图标
  build.sh                          构建、打包、签名
  make-dmg.sh                       DMG 打包
```
