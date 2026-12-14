// Package history 记录每一次实际清理的结果，并汇总至今累计节省的空间。
//
// 存储格式为 ~/.osclean/history.jsonl：每行一条 JSON，追加写入，不使用数据库。
// 单行损坏（例如进程在写入中被中断）只跳过该行，不影响其余记录。
// 只记录分组名、项目数量与释放量，不记录具体文件路径。
package history

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"osclean/internal/model"
)

// Version 是记录格式版本。
const Version = 1

// Entry 是一次实际清理的结果。
type Entry struct {
	V          int      `json:"v"`
	At         string   `json:"at"`
	Kind       string   `json:"kind"`
	Trigger    string   `json:"trigger"`
	Groups     []string `json:"groups,omitempty"`
	Targets    int      `json:"targets,omitempty"`
	Freed      int64    `json:"freed"`
	OK         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
	DurationMs int64    `json:"durationMs,omitempty"`
}

// Summary 是所有记录的汇总。
type Summary struct {
	TotalFreed int64  `json:"totalFreed"`
	Runs       int    `json:"runs"`
	OKRuns     int    `json:"okRuns"`
	FailedRuns int    `json:"failedRuns"`
	LastRunAt  string `json:"lastRunAt,omitempty"`
	Since      string `json:"since,omitempty"`
}

// Path 返回历史文件路径。
func Path() string {
	return filepath.Join(model.HomeDir(), ".osclean", "history.jsonl")
}

// Record 追加一条记录。
func Record(e Entry) error {
	if e.V == 0 {
		e.V = Version
	}
	if e.At == "" {
		e.At = time.Now().Format(time.RFC3339)
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	_, err = f.Write(append(data, '\n'))
	return err
}

// Load 读取全部记录，跳过空行和无法解析的行。
func Load() ([]Entry, error) {
	f, err := os.Open(Path())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	var entries []Entry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		if e.At == "" {
			continue
		}
		entries = append(entries, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取清理历史失败: %v", err)
	}
	return entries, nil
}

// Summarize 汇总全部记录。
func Summarize(entries []Entry) Summary {
	var s Summary
	for _, e := range entries {
		s.Runs++
		if e.OK {
			s.OKRuns++
		} else {
			s.FailedRuns++
		}
		s.TotalFreed += e.Freed
		if s.LastRunAt == "" || e.At > s.LastRunAt {
			s.LastRunAt = e.At
		}
		if s.Since == "" || e.At < s.Since {
			s.Since = e.At
		}
	}
	return s
}

// Recent 返回按时间倒序排列的最近 limit 条记录；limit <= 0 表示全部。
func Recent(entries []Entry, limit int) []Entry {
	out := append([]Entry(nil), entries...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
