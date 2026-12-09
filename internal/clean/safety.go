package clean

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"osclean/internal/model"
)

// allowedRoots 是允许执行破坏性操作的根路径白名单。
// 只有这些路径本身及其后代可以被清空；其余一律拒绝。
var allowedRoots []string

func init() {
	home := model.HomeDir()
	j := func(parts ...string) string { return filepath.Join(parts...) }

	raw := []string{
		j(home, "Library/Caches"),
		j(home, "Library/Logs"),
		j(home, "Library/Developer"),
		j(home, "Library/Containers"),
		j(home, "Library/Group Containers"),
		j(home, "Library/Saved Application State"),
		j(home, "Library/Application Support/CrashReporter"),
		j(home, "Library/Application Support/MobileSync/Backup"),
		j(home, "Library/Application Support/Steam"),
		j(home, "Library/pnpm"),
		j(home, ".npm"),
		j(home, ".cargo"),
		j(home, ".gradle"),
		j(home, ".m2"),
		j(home, "go"),
		j(home, ".Trash"),
		j(home, "Downloads"),
		j(home, "Pictures/Photos Library.photoslibrary"),
		"/var/log",
		"/var/db/diagnostics",
		"/var/db/uuidtext",
		"/var/db/systemdiagnostics",
		"/var/db/powerlog",
		"/Library/Logs",
		"/Library/Caches",
		"/Library/Application Support/CrashReporter",
		"/private/var/folders",
		"/private/var/vm",
		"/private/var/tmp",
		"/private/tmp",
		"/Volumes",
	}

	// 应用缓存：Electron / Chromium 系应用把缓存放在 Application Support 里，
	// 只放行具体的缓存子目录，避免误碰同一目录下的用户配置与数据。
	appSupport := j(home, "Library/Application Support")
	chrome := j(appSupport, "Google/Chrome")

	raw = append(raw,
		j(chrome, "Default/Service Worker"),
		j(chrome, "Profile 1/Service Worker"),
		j(chrome, "component_crx_cache"),
		j(chrome, "SODALanguagePacks"),
		j(chrome, "screen_ai"),
		j(chrome, "optimization_guide_model_store"),
		j(chrome, "OptGuideOnDeviceClassifierModel"),
		j(chrome, "OptGuideOnDeviceModel"),
		j(home, ".bun/install/cache"),
	)
	// 其余 Chrome profile 的名称不固定，运行时展开。
	if ms, err := filepath.Glob(j(chrome, "Profile */Service Worker")); err == nil {
		raw = append(raw, ms...)
	}

	appCaches := map[string][]string{
		"Code":   {"Cache", "CachedExtensionVSIXs", "CachedData", "Code Cache", "GPUCache"},
		"Trae":   {"Partitions", "CachedData", "Cache", "Code Cache", "GPUCache"},
		"Doubao": {"gecko_cache", "hot_fix", "GPUCache", "Code Cache"},
		"QClaw":  {"Cache"},
	}
	for app, subs := range appCaches {
		for _, sub := range subs {
			raw = append(raw, j(appSupport, app, sub))
		}
	}

	for _, r := range raw {
		r = filepath.Clean(r)
		resolved := r
		if real, err := filepath.EvalSymlinks(r); err == nil {
			resolved = real
		}
		allowedRoots = append(allowedRoots, r)
		if resolved != r {
			allowedRoots = append(allowedRoots, resolved)
		}
	}
}

// forbidden 是不允许作为操作对象的精确路径（防止把家目录、系统目录整个端掉）。
var forbidden = map[string]bool{
	"/": true, "/System": true, "/Library": true, "/Applications": true,
	"/Users": true, "/private": true, "/private/var": true, "/var": true,
	"/bin": true, "/sbin": true, "/usr": true, "/etc": true, "/dev": true,
	"/opt": true, "/tmp": true, "/private/tmp": true, "/Volumes": true,
	"/Network": true, "/cores": true, "/home": true,
}

// Check 校验一个路径是否允许被清理。
func Check(p string, act model.Action) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("空路径")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)

	if forbidden[abs] {
		// /private/tmp 只允许按时间清理旧文件，不允许直接清空或删除。
		pruneOnly := act == model.PruneFiles && (abs == "/private/tmp" || abs == "/tmp")
		if !pruneOnly {
			return fmt.Errorf("拒绝操作受保护路径：%s", abs)
		}
	}
	if home := model.HomeDir(); abs == home {
		return errors.New("拒绝操作家目录")
	}

	// 目标本身是符号链接时拒绝（避免删到链接指向的位置）
	if fi, lerr := os.Lstat(abs); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝操作符号链接：%s", abs)
	}

	real := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		real = r
	}

	root, ok := matchedRoot(abs, real)
	if !ok {
		return fmt.Errorf("路径不在清理白名单内：%s", abs)
	}

	if act == model.RemoveDir {
		if abs == root || real == root {
			return fmt.Errorf("拒绝删除白名单根目录本身：%s", abs)
		}
	}

	// /private/var/vm 下只允许 sleepimage
	if strings.HasPrefix(real, "/private/var/vm") {
		if filepath.Base(real) != "sleepimage" {
			return fmt.Errorf("拒绝操作交换文件：%s", abs)
		}
	}

	// /Volumes 下只允许废纸篓
	if strings.HasPrefix(real, "/Volumes"+string(os.PathSeparator)) {
		if !strings.Contains(real, string(os.PathSeparator)+".Trashes") {
			return fmt.Errorf("外置卷只允许清理 .Trashes：%s", abs)
		}
	}

	return nil
}

func matchedRoot(abs, real string) (string, bool) {
	for _, r := range allowedRoots {
		if isUnder(abs, r) || isUnder(real, r) {
			return r, true
		}
	}
	return "", false
}

func isUnder(p, root string) bool {
	if p == root {
		return true
	}
	if root == "/" {
		return true
	}
	return strings.HasPrefix(p, root+string(os.PathSeparator))
}

// EnsureSudo 确保后续的 sudo -n 可用（必要时提示一次密码）。
//
// 后台 / 定时任务（环境变量 OSCLEAN_SCHEDULED=1，例如 launchd 触发）没有 TTY，
// 不应尝试交互式输入密码；此时直接要求已缓存的免密 sudo。
func EnsureSudo() error {
	if os.Getenv("OSCLEAN_SCHEDULED") == "1" {
		if !HasSudo() {
			return fmt.Errorf("定时任务：无法使用 sudo（请先执行 sudo -v 或手动清理一次以缓存时间戳）")
		}
		return nil
	}
	if os.Geteuid() == 0 {
		return nil
	}
	if exec.Command("sudo", "-n", "true").Run() == nil {
		return nil
	}
	cmd := exec.Command("sudo", "-v")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.New("需要管理员权限：sudo 验证失败")
	}
	return nil
}

// HasSudo 判断当前是否已经能无密码使用 sudo（或已是 root）。
func HasSudo() bool {
	if os.Geteuid() == 0 {
		return true
	}
	return exec.Command("sudo", "-n", "true").Run() == nil
}
