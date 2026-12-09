package scan

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"

	"osclean/internal/model"
)

type Options struct {
	Workers int
	OnDone  func(*model.Result)
}

// Expand 展开 Target 的所有具体路径（含通配符）。
func Expand(t *model.Target) []string {
	seen := make(map[string]struct{}, len(t.Paths)+len(t.Patterns))
	out := make([]string, 0, len(t.Paths)+len(t.Patterns))
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	for _, p := range t.Paths {
		add(p)
	}
	for _, g := range t.Patterns {
		matches, err := filepath.Glob(g)
		if err != nil {
			continue
		}
		for _, p := range matches {
			add(p)
		}
	}
	return out
}

// Run 并发扫描所有 Target。
func Run(ctx context.Context, targets []*model.Target, opt Options) []*model.Result {
	results := make([]*model.Result, len(targets))
	if len(targets) == 0 {
		return results
	}
	workers := opt.Workers
	if workers <= 0 {
		workers = 4
	}
	if workers > len(targets) {
		workers = len(targets)
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for i, t := range targets {
		wg.Add(1)
		go func(i int, t *model.Target) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			r := scanOne(ctx, t)
			mu.Lock()
			results[i] = r
			mu.Unlock()
			if opt.OnDone != nil {
				opt.OnDone(r)
			}
		}(i, t)
	}
	wg.Wait()

	// 清理掉被取消导致的 nil
	for i := range results {
		if results[i] == nil {
			results[i] = &model.Result{Target: targets[i], Missing: true}
		}
	}
	return results
}

func scanOne(ctx context.Context, t *model.Target) *model.Result {
	r := &model.Result{Target: t}

	// 动态项目（微信 / 飞书）：由回调完成扫描
	if t.ScanFn != nil {
		b, f, err := t.ScanFn(ctx)
		r.Bytes = b
		r.Apparent = b
		r.Files = f
		if err != nil {
			r.Errs++
			r.ErrMsg = err.Error()
			if errors.Is(err, model.ErrNotFound) {
				r.Missing = true
			}
		}
		return r
	}

	paths := Expand(t)
	if len(paths) == 0 {
		// 命令型项目没有静态路径，不能判定为「不存在」
		r.Missing = t.Action != model.RunCommand
		return r
	}
	seen := make(map[inode]struct{})
	for _, p := range paths {
		ps := model.PathSize{Path: p}
		walk(ctx, p, seen, &ps)
		r.Bytes += ps.Bytes
		r.Apparent += ps.Apparent
		r.Files += ps.Files
		r.Dirs += ps.Dirs
		r.Errs += ps.Errs
		if ps.ErrMsg != "" && r.ErrMsg == "" {
			r.ErrMsg = ps.ErrMsg
		}
		r.PerPath = append(r.PerPath, ps)
	}
	if r.Files == 0 && r.Dirs == 0 && r.Bytes == 0 {
		// 路径存在但为空，或全部不可读
		exists := false
		for _, p := range paths {
			if _, err := os.Lstat(p); err == nil {
				exists = true
				break
			}
		}
		r.Missing = !exists
	}
	return r
}

type inode struct {
	dev int32
	ino uint64
}

// walk 统计单个路径的占用。不跟随符号链接，硬链接去重。
func walk(ctx context.Context, root string, seen map[inode]struct{}, ps *model.PathSize) {
	fi, err := os.Lstat(root)
	if err != nil {
		ps.Errs++
		return
	}
	if !fi.IsDir() {
		if fi.Mode().IsRegular() {
			b, a := sizeOf(fi)
			ps.Bytes += b
			ps.Apparent += a
			ps.Files++
		}
		return
	}

	n := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			ps.Errs++
			// 目录不可读时跳过，但不要中止整次遍历
			return nil
		}
		n++
		if n&255 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			ps.Dirs++
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			ps.Errs++
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
			k := inode{dev: st.Dev, ino: st.Ino}
			if _, dup := seen[k]; dup {
				return nil
			}
			seen[k] = struct{}{}
		}
		b, a := sizeOf(info)
		ps.Bytes += b
		ps.Apparent += a
		ps.Files++
		return nil
	})

	// 一个文件都没读到却出现错误，通常是 TCC / 权限不足。
	// 探测一下根目录，把真实原因留给上层展示，避免误报成 0 B。
	if ps.Errs > 0 && ps.Files == 0 && ps.Bytes == 0 && ps.ErrMsg == "" {
		if _, err := os.ReadDir(root); err != nil {
			ps.ErrMsg = err.Error()
		}
	}
}

func sizeOf(fi fs.FileInfo) (alloc, apparent int64) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		alloc = int64(st.Blocks) * 512
	}
	if alloc <= 0 {
		alloc = fi.Size()
	}
	return alloc, fi.Size()
}

// Measure 重新测量单个 Target 的当前大小。
func Measure(ctx context.Context, t *model.Target) int64 {
	r := scanOne(ctx, t)
	return r.Bytes
}

// LargestFiles 找出 root 下最大的 n 个文件（只统计 >= minSize 的文件）。
type FileEntry struct {
	Path  string
	Bytes int64
}

func LargestFiles(ctx context.Context, root string, n int, minSize int64) []FileEntry {
	if n <= 0 {
		n = 20
	}
	var out []FileEntry
	add := func(p string, b int64) {
		if b < minSize {
			return
		}
		out = append(out, FileEntry{Path: p, Bytes: b})
		if len(out) > n*4 {
			sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
			out = out[:n]
		}
	}
	cnt := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		cnt++
		if cnt&255 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		b, _ := sizeOf(info)
		add(p, b)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// NewTarget 创建一个临时 Target，用于 analyze。
func NewTarget(id string, paths ...string) *model.Target {
	return &model.Target{ID: id, Paths: paths, Action: model.ReportOnly}
}
