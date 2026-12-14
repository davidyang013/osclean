// Package schedule 实现「每日定时自动清理」的能力。
//
// 机制：为用户生成并安装一个 macOS launchd LaunchAgent
// （~/Library/LaunchAgents/com.osclean.clean.plist），使用 StartCalendarInterval
// 每天在指定时间触发一次，ProgramArguments 指向内置的 osclean 二进制：
//
//	osclean clean --apply -y --json [--group <csv>]
//
// 后台运行时通过环境变量 OSCLEAN_SCHEDULED=1 通知 Go 侧进入「定时模式」
// （例如 EnsureSudo 在无 TTY 的环境下不做交互式密码输入）。
//
// 清理本身始终复用 internal/clean 的安全分级、白名单与检查逻辑，
// 定时任务只会被调度到「安全」级目标（见 catalog.SafeSelect）。
package schedule

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"osclean/internal/model"
)

const (
	// Label 是 launchd 的 job label。
	Label = "com.osclean.clean"
	// ConfigDirName / ConfigFile 是 schedule 配置文件的位置（~/.osclean/schedule.json）。
	ConfigDirName = ".osclean"
	ConfigFile    = "schedule.json"
	// LogDirName / CleanLogName 是定时清理的日志文件路径。
	LogDirName   = "Library/Logs/osclean"
	CleanLogName = "clean.log"
	// CleanErrorLogName 是定时清理的 stderr 日志文件路径。
	CleanErrorLogName = "clean-error.log"
	// AgentsDir 是 launchd 用户域的 plist 存放目录。
	AgentsDir = "Library/LaunchAgents"
)

// Config 是定时清理的配置（持久化到 ~/.osclean/schedule.json）。
type Config struct {
	Enabled   bool     `json:"enabled"`
	Time      string   `json:"time"`
	Groups    []string `json:"groups"`
	LastRunAt string   `json:"lastRunAt,omitempty"`
	LastFreed int64    `json:"lastFreed"`
}

// Status 是 `osclean schedule status` 的输出结构（同时支持 --json）。
type Status struct {
	Enabled   bool     `json:"enabled"`
	Time      string   `json:"time"`
	Groups    []string `json:"groups"`
	Installed bool     `json:"installed"`
	State     string   `json:"state"`
	PlistPath string   `json:"plistPath"`
	LogPath   string   `json:"logPath"`
	LastRunAt string   `json:"lastRunAt,omitempty"`
	LastFreed int64    `json:"lastFreed"`
	NextRunAt string   `json:"nextRunAt,omitempty"`
	Stale     bool     `json:"stale"`
}

// 常量：agent 状态。
const (
	StateEnabled      = "enabled"
	StateDisabled     = "disabled"
	StateNotInstalled = "not-installed"
)

// DefaultTime 是未配置时的默认每天执行时间。
func DefaultTime() string { return "03:30" }

func DefaultConfig() *Config {
	return &Config{
		Enabled: false,
		Time:    DefaultTime(),
		Groups:  []string{},
	}
}

// ConfigPath 是 schedule 配置文件的路径。
func ConfigPath() string {
	return filepath.Join(model.HomeDir(), ConfigDirName, ConfigFile)
}

// LogPath 是定时清理的 stdout 日志路径（launchd StandardOutPath 指向这里）。
func LogPath() string {
	return filepath.Join(model.HomeDir(), "Library", "Logs", "osclean", CleanLogName)
}

// CleanErrorLogPath 是定时清理的 stderr 日志路径（launchd StandardErrorPath 指向这里）。
func CleanErrorLogPath() string {
	return filepath.Join(model.HomeDir(), "Library", "Logs", "osclean", CleanErrorLogName)
}

// PlistPath 是 launchd job 的 plist 路径。
func PlistPath() string {
	return filepath.Join(model.HomeDir(), "Library", "LaunchAgents", Label+".plist")
}

// Load 读取 ~/.osclean/schedule.json；文件不存在时返回默认值。
func Load() (*Config, error) {
	c := DefaultConfig()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("解析 schedule 配置失败: %v", err)
	}
	if c.Time == "" {
		c.Time = DefaultTime()
	}
	c.Time = NormalizeTime(c.Time)
	c.Groups = NormalizeGroups(c.Groups)
	return c, nil
}

// Save 持久化 schedule 配置。
func Save(c *Config) error {
	if c == nil {
		c = DefaultConfig()
	}
	if c.Time == "" {
		c.Time = DefaultTime()
	}
	if c.Groups == nil {
		c.Groups = []string{}
	}
	if err := os.MkdirAll(filepath.Dir(ConfigPath()), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigPath(), append(data, '\n'), 0o644)
}

// UpdateLastRun 更新最近一次执行的时间与释放量。
func UpdateLastRun(freed int64) error {
	c, err := Load()
	if err != nil {
		return err
	}
	c.LastRunAt = time.Now().Format("2006-01-02 15:04:05")
	c.LastFreed = freed
	return Save(c)
}

// NormalizeGroups 清理分组白名单：去空格、小写、去重、丢弃空项。
func NormalizeGroups(groups []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range groups {
		g = strings.ToLower(strings.TrimSpace(g))
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		out = append(out, g)
	}
	return out
}

var timePattern = regexp.MustCompile(`^\d{1,2}:\d{1,2}$`)

// NormalizeTime 把 "3:5" / "24:00" / "" 等输入归一化为合法的 "HH:MM"。
// 非法或缺省时返回默认时间。
func NormalizeTime(t string) string {
	t = strings.TrimSpace(t)
	if !timePattern.MatchString(t) {
		return DefaultTime()
	}
	parts := strings.Split(t, ":")
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return DefaultTime()
	}
	return fmt.Sprintf("%02d:%02d", h, m)
}

// NextRunAt 返回下一个执行时刻（按本地时区每日一次）。
func NextRunAt(t string) time.Time {
	t = NormalizeTime(t)
	h := 0
	m := 0
	if len(t) >= 3 {
		h, _ = strconv.Atoi(t[0:2])
	}
	if len(t) >= 5 {
		m, _ = strconv.Atoi(t[3:5])
	}
	for i := 0; i < 2; i++ {
		day := time.Now().Add(time.Duration(i) * 24 * time.Hour)
		candidate := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, time.Local)
		if candidate.After(time.Now()) {
			return candidate
		}
	}
	return time.Time{}
}

// BuildPlist 生成 launchd job 的 plist XML 内容。
func BuildPlist(cfg Config, programPath string) string {
	t := NormalizeTime(cfg.Time)
	h, m := 0, 0
	parts := strings.Split(t, ":")
	if len(parts) == 2 {
		h, _ = strconv.Atoi(parts[0])
		m, _ = strconv.Atoi(parts[1])
	}
	groups := NormalizeGroups(cfg.Groups)
	argv := []string{programPath, "clean", "--apply", "-y", "--json"}
	if len(groups) > 0 {
		argv = append(argv, "--group", strings.Join(groups, ","))
	}

	var sb strings.Builder
	sb.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	sb.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	sb.WriteString("<plist version=\"1.0\">\n<dict>\n")
	sb.WriteString("\t<key>Label</key>\n\t<string>" + xmlEscape(Label) + "</string>\n")
	sb.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, a := range argv {
		sb.WriteString("\t\t<string>" + xmlEscape(a) + "</string>\n")
	}
	sb.WriteString("\t</array>\n")
	sb.WriteString("\t<key>StartCalendarInterval</key>\n\t<dict>\n")
	sb.WriteString("\t\t<key>Hour</key>\n\t\t<integer>" + strconv.Itoa(h) + "</integer>\n")
	sb.WriteString("\t\t<key>Minute</key>\n\t\t<integer>" + strconv.Itoa(m) + "</integer>\n")
	sb.WriteString("\t</dict>\n")
	sb.WriteString("\t<key>RunAtLoad</key>\n\t<false/>\n")
	sb.WriteString("\t<key>KeepAlive</key>\n\t<false/>\n")
	sb.WriteString("\t<key>StandardOutPath</key>\n\t<string>" + xmlEscape(LogPath()) + "</string>\n")
	sb.WriteString("\t<key>StandardErrorPath</key>\n\t<string>" + xmlEscape(CleanErrorLogPath()) + "</string>\n")
	sb.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
	sb.WriteString("\t\t<key>OSCLEAN_SCHEDULED</key>\n\t\t<string>1</string>\n")
	sb.WriteString("\t</dict>\n")
	sb.WriteString("</dict>\n</plist>\n")
	return sb.String()
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func launchdDomain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }
func launchdJob() string    { return fmt.Sprintf("gui/%d/%s", os.Getuid(), Label) }

// AgentState 返回定时任务状态：
//   - enabled      : plist 存在且已通过 launchctl 加载
//   - disabled     : plist 存在但未加载
//   - not-installed: plist 不存在
func AgentState() string {
	if _, err := os.Stat(PlistPath()); err != nil {
		return StateNotInstalled
	}
	if err := exec.Command("launchctl", "print", launchdJob()).Run(); err != nil {
		return StateDisabled
	}
	return StateEnabled
}

// Install 把 schedule 配置写入 launchd LaunchAgent 并加载。
// programPath 是触发清理的 osclean 可执行文件路径。
func Install(cfg Config, programPath string) error {
	plist := BuildPlist(cfg, programPath)
	if err := os.MkdirAll(filepath.Dir(PlistPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(PlistPath(), []byte(plist), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(LogPath()), 0o755); err != nil {
		return err
	}
	if err := exec.Command("launchctl", "bootstrap", launchdDomain(), PlistPath()).Run(); err != nil {
		// bootstrap 对已存在加载的 job 会失败，此时直接 kick 一次即可。
		if err := exec.Command("launchctl", "kickstart", "-k", launchdJob()).Run(); err != nil {
			return fmt.Errorf("launchctl bootstrap 失败: %v", err)
		}
	}
	return nil
}

// Uninstall 卸载 launchd job 并移除 plist。
func Uninstall() error {
	_ = exec.Command("launchctl", "bootout", launchdJob()).Run()
	if err := os.Remove(PlistPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// KickStart 立即触发一次清理（用于「立即执行」）。
func KickStart() error {
	return exec.Command("launchctl", "kickstart", "-k", launchdJob()).Run()
}

// ProgramPath 从已安装的 plist 中读出定时任务实际调用的 CLI 路径。
func ProgramPath() string {
	data, err := os.ReadFile(PlistPath())
	if err != nil {
		return ""
	}
	s := string(data)
	i := strings.Index(s, "<key>ProgramArguments</key>")
	if i < 0 {
		return ""
	}
	rest := s[i:]
	j := strings.Index(rest, "<string>")
	if j < 0 {
		return ""
	}
	rest = rest[j+len("<string>"):]
	k := strings.Index(rest, "</string>")
	if k < 0 {
		return ""
	}
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", "\"", "&apos;", "'").Replace(rest[:k])
}

// IsStale 判断 plist 指向的 CLI 是否已不存在（例如 App 被移动或重装）。
func IsStale() bool {
	p := ProgramPath()
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err != nil
}

// GetStatus 汇总 schedule 配置与 launchd 状态。
func GetStatus() (*Status, error) {
	c, err := Load()
	if err != nil {
		return nil, err
	}
	st := &Status{
		Enabled:   c.Enabled,
		Time:      c.Time,
		Groups:    c.Groups,
		Installed: AgentState() != StateNotInstalled,
		State:     AgentState(),
		PlistPath: PlistPath(),
		LogPath:   LogPath(),
		LastRunAt: c.LastRunAt,
		LastFreed: c.LastFreed,
		Stale:     IsStale(),
	}
	if nr := NextRunAt(c.Time); !nr.IsZero() {
		st.NextRunAt = nr.Format("2006-01-02 15:04")
	}
	return st, nil
}

// GetStatusJSON 返回 schedule 状态（JSON）。
func GetStatusJSON() (string, error) {
	st, err := GetStatus()
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}

// AppendLog 把一行人类可读的日志追加写入清理日志文件。
func AppendLog(line string) error {
	if dir := filepath.Dir(LogPath()); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(LogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line + "\n")
	return err
}
