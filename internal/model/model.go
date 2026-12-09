package model

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// ErrNotFound 表示目标确实不存在（区别于「存在但无权限」）。
var ErrNotFound = errors.New("未找到")

// Risk 表示清理某项的风险等级。
type Risk int

const (
	Safe Risk = iota
	Caution
	Dangerous
)

func (r Risk) String() string {
	switch r {
	case Safe:
		return "safe"
	case Caution:
		return "caution"
	default:
		return "danger"
	}
}

func (r Risk) Label() string {
	switch r {
	case Safe:
		return "安全"
	case Caution:
		return "谨慎"
	default:
		return "危险"
	}
}

// Action 是清理动作的类型。
type Action int

const (
	ClearDir   Action = iota // 删除目录内容，保留目录本身
	RemoveDir                // 删除目录/文件本身
	RunCommand               // 执行系统命令
	PruneFiles               // 按文件年龄删除
	TrashFiles               // 移入废纸篓
	ReportOnly               // 只统计，不动手
)

func (a Action) String() string {
	switch a {
	case ClearDir:
		return "清空目录内容"
	case RemoveDir:
		return "删除路径"
	case RunCommand:
		return "执行命令"
	case PruneFiles:
		return "按时间清理文件"
	case TrashFiles:
		return "移入废纸篓"
	default:
		return "仅统计"
	}
}

// Group 是展示分组。
type Group string

const (
	GroupLogs   Group = "logs"
	GroupCaches Group = "caches"
	GroupDev    Group = "dev"
	GroupSystem Group = "system"
	GroupTrash  Group = "trash"
	GroupMedia  Group = "media"
	GroupIM     Group = "im"
)

func (g Group) Label() string {
	switch g {
	case GroupLogs:
		return "系统日志"
	case GroupCaches:
		return "应用缓存"
	case GroupDev:
		return "开发者缓存"
	case GroupSystem:
		return "系统与快照"
	case GroupTrash:
		return "废纸篓"
	case GroupMedia:
		return "媒体与大文件"
	case GroupIM:
		return "微信 / 飞书"
	}
	return string(g)
}

// Target 是一个可扫描 / 可清理的项目。
type Target struct {
	ID       string
	Name     string
	Desc     string
	Group    Group
	Paths    []string
	Patterns []string

	Action        Action
	Cmd           []string
	FallbackClear bool // 命令失败时退化为清空 Paths

	Risk       Risk
	Sudo       bool
	MinAgeDays int
	Note       string
	OptIn      bool // 仅在 --all 或显式指定时出现

	// 动态项目：微信/飞书等路径不固定的应用，用回调完成扫描与清理。
	ScanFn  func(ctx context.Context) (bytes int64, files int64, err error)
	CleanFn func(ctx context.Context) error
}

// HumanPaths 返回用于展示的路径列表（最多 n 个）。
func (t *Target) HumanPaths(n int) string {
	ps := t.Paths
	if len(ps) == 0 {
		ps = t.Patterns
	}
	if n <= 0 || n > len(ps) {
		n = len(ps)
	}
	out := make([]string, 0, n)
	for _, p := range ps[:n] {
		out = append(out, homeShort(p))
	}
	s := strings.Join(out, "  ")
	if len(ps) > n {
		s += " …"
	}
	return s
}

func homeShort(p string) string {
	if h := HomeDir(); strings.HasPrefix(p, h) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

// CommandString 返回可展示的命令行。
func (t *Target) CommandString() string {
	if len(t.Cmd) == 0 {
		return ""
	}
	s := strings.Join(t.Cmd, " ")
	if t.Sudo {
		s = "sudo " + s
	}
	return s
}

// PathSize 是单个路径的统计结果。
type PathSize struct {
	Path     string
	Bytes    int64 // 实际占用（块）
	Apparent int64 // 表观大小
	Files    int64
	Dirs     int64
	Errs     int64
	ErrMsg   string // 首个可读性错误的说明（通常是权限不足）
}

// Result 是一个 Target 的扫描结果。
type Result struct {
	Target   *Target
	Bytes    int64
	Apparent int64
	Files    int64
	Dirs     int64
	Errs     int64
	ErrMsg   string
	PerPath  []PathSize
	Missing  bool
}

// Basename 便于展示。
func Basename(p string) string { return filepath.Base(p) }
