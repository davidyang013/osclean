// Package dupes 查找内容完全相同的文件，并支持用硬链接回收空间。
//
// 策略：
//  1. 按文件大小分组，大小唯一的直接排除；
//  2. 对同尺寸文件取前 128KB 的部分哈希，进一步缩小范围；
//  3. 只有部分哈希也相同的，才做完整 SHA-256；
//  4. 同一 inode 的多条路径是硬链接，不产生额外占用，单独统计。
package dupes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// DefaultMinSize 低于该大小的文件不参与比对（意义不大且数量巨大）。
const DefaultMinSize int64 = 64 << 10

// Options 控制扫描范围。
type Options struct {
	MinSize int64
	// Skip 返回 true 的文件会被忽略（例如数据库）。
	Skip func(path string) bool
}

// File 是参与比对的一个文件。
type File struct {
	Path  string
	Size  int64
	Alloc int64 // 实际占用（块大小），用于计算真实可回收空间
	Dev   uint64
	Ino   uint64
	Nlink uint64
	Mtime time.Time
	Mode  fs.FileMode
}

// Group 是一组内容完全相同的文件。
type Group struct {
	Size   int64
	Hash   string
	Files  []File // 按「保留优先级」排序，第一个是建议保留的
	Wasted int64  // 除保留项外，可回收的字节
}

// Report 是一次重复扫描的结果。
type Report struct {
	Roots      []string
	Files      int   // 参与比对的候选文件数
	Bytes      int64 // 候选文件总大小
	Groups     []Group
	Wasted     int64 // 可回收
	Hardlinked int64 // 已通过硬链接共享、不重复计算的字节
	Elapsed    time.Duration
}

// Scan 在 roots 下查找重复文件。
func Scan(ctx context.Context, roots []string, opt Options) *Report {
	start := time.Now()
	if opt.MinSize <= 0 {
		opt.MinSize = DefaultMinSize
	}

	bySize := make(map[int64][]File)
	var candidates int
	var bytes int64

	for _, root := range roots {
		root := root
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil || !info.Mode().IsRegular() {
				return nil
			}
			if opt.Skip != nil && opt.Skip(p) {
				return nil
			}
			size := info.Size()
			if size < opt.MinSize {
				return nil
			}
			st, ok := info.Sys().(*syscall.Stat_t)
			if !ok {
				return nil
			}
			f := File{
				Path:  p,
				Size:  size,
				Alloc: allocSize(st, size),
				Dev:   uint64(st.Dev),
				Ino:   uint64(st.Ino),
				Nlink: uint64(st.Nlink),
				Mtime: info.ModTime(),
				Mode:  info.Mode(),
			}
			candidates++
			bytes += size
			bySize[size] = append(bySize[size], f)
			return nil
		})
	}

	rep := &Report{Roots: roots, Files: candidates, Bytes: bytes}

	// 只保留同尺寸出现多次的文件
	var pool []File
	for _, files := range bySize {
		if len(files) > 1 {
			pool = append(pool, files...)
		}
	}
	if len(pool) == 0 {
		rep.Elapsed = time.Since(start)
		return rep
	}

	parts := hashAll(ctx, pool, 128<<10)
	byPart := make(map[string][]int)
	for i, h := range parts {
		if h == "" {
			continue
		}
		key := fmt.Sprintf("%d:%s", pool[i].Size, h)
		byPart[key] = append(byPart[key], i)
	}

	var need []File
	for _, idxs := range byPart {
		if len(idxs) < 2 {
			continue
		}
		for _, i := range idxs {
			need = append(need, pool[i])
		}
	}
	if len(need) == 0 {
		rep.Elapsed = time.Since(start)
		return rep
	}

	fulls := hashAll(ctx, need, 0)
	byFull := make(map[string][]File)
	for i, h := range fulls {
		if h == "" {
			continue
		}
		key := fmt.Sprintf("%d:%s", need[i].Size, h)
		byFull[key] = append(byFull[key], need[i])
	}

	for key, files := range byFull {
		if len(files) < 2 {
			continue
		}
		g := buildGroup(key, files)
		if g == nil {
			continue
		}
		if g.Wasted > 0 {
			rep.Groups = append(rep.Groups, *g)
		}
	}

	sort.Slice(rep.Groups, func(i, j int) bool {
		if rep.Groups[i].Wasted != rep.Groups[j].Wasted {
			return rep.Groups[i].Wasted > rep.Groups[j].Wasted
		}
		return rep.Groups[i].Size > rep.Groups[j].Size
	})
	for _, g := range rep.Groups {
		rep.Wasted += g.Wasted
		for _, f := range g.Files {
			if f.Nlink > 1 {
				rep.Hardlinked += f.Alloc
			}
		}
	}
	rep.Elapsed = time.Since(start)
	return rep
}

func buildGroup(key string, files []File) *Group {
	// 保留优先级：修改时间最早（通常是最早收到的原始文件），其次路径最短
	sort.Slice(files, func(i, j int) bool {
		if !files[i].Mtime.Equal(files[j].Mtime) {
			return files[i].Mtime.Before(files[j].Mtime)
		}
		return len(files[i].Path) < len(files[j].Path)
	})

	seen := make(map[uint64]bool, len(files))
	var uniq []File
	var waste int64
	for _, f := range files {
		if seen[f.Ino] {
			continue
		}
		seen[f.Ino] = true
		if len(uniq) > 0 {
			waste += f.Alloc
		}
		uniq = append(uniq, f)
	}
	if len(uniq) < 2 {
		return nil
	}
	parts := strings.SplitN(key, ":", 2)
	return &Group{
		Size:   uniq[0].Size,
		Hash:   parts[len(parts)-1],
		Files:  uniq,
		Wasted: waste,
	}
}

func hashAll(ctx context.Context, files []File, limit int64) []string {
	out := make([]string, len(files))
	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	ch := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 256<<10)
			for idx := range ch {
				if ctx.Err() != nil {
					continue
				}
				h, err := hashFile(files[idx].Path, limit, buf)
				if err != nil {
					h = ""
				}
				out[idx] = h
			}
		}()
	}
	for i := range files {
		ch <- i
	}
	close(ch)
	wg.Wait()
	return out
}

func hashFile(p string, limit int64, buf []byte) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	var r io.Reader = f
	if limit > 0 {
		r = io.LimitReader(f, limit)
	}
	if _, err := io.CopyBuffer(h, r, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func allocSize(st *syscall.Stat_t, fallback int64) int64 {
	if b := int64(st.Blocks) * 512; b > 0 {
		return b
	}
	return fallback
}

// ───────────────────────────── 硬链接回收 ─────────────────────────────

// DedupeOptions 控制回收行为。
type DedupeOptions struct {
	// Keep 选择保留哪一个：earliest（默认，最早修改）、newest、shortest。
	Keep string
}

// DedupeResult 是回收结果。
type DedupeResult struct {
	Linked  int
	Freed   int64
	Errors  []string
	Skipped int
}

// Dedupe 把重复文件替换成指向保留项的硬链接。
//
// 所有路径都继续存在，内容不变，只是共享同一份磁盘数据，
// 因此不会破坏微信等应用里保存的文件引用。
func Dedupe(ctx context.Context, rep *Report, opt DedupeOptions) *DedupeResult {
	res := &DedupeResult{}
	for _, g := range rep.Groups {
		if ctx.Err() != nil {
			break
		}
		files := append([]File(nil), g.Files...)
		sortFiles(files, opt.Keep)
		if len(files) < 2 {
			continue
		}
		keep := files[0]
		for _, f := range files[1:] {
			if f.Dev != keep.Dev {
				res.Skipped++
				continue
			}
			if f.Nlink > 1 {
				res.Skipped++ // 已经是硬链接，无需处理
				continue
			}
			if isDatabase(f.Path) {
				res.Skipped++
				continue
			}
			if err := linkOver(keep.Path, f.Path); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", f.Path, err))
				continue
			}
			res.Linked++
			res.Freed += f.Alloc
		}
	}
	return res
}

func sortFiles(files []File, keep string) {
	switch keep {
	case "newest":
		sort.Slice(files, func(i, j int) bool { return files[i].Mtime.After(files[j].Mtime) })
	case "shortest":
		sort.Slice(files, func(i, j int) bool { return len(files[i].Path) < len(files[j].Path) })
	default:
		sort.Slice(files, func(i, j int) bool {
			if !files[i].Mtime.Equal(files[j].Mtime) {
				return files[i].Mtime.Before(files[j].Mtime)
			}
			return len(files[i].Path) < len(files[j].Path)
		})
	}
}

// linkOver 先建立临时硬链接，再原子替换目标，任何一步失败都不会丢数据。
func linkOver(src, dst string) error {
	tmp := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".osclean-link")
	_ = os.Remove(tmp)
	if err := os.Link(src, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

var dbExts = map[string]bool{
	".db": true, ".sqlite": true, ".sqlite3": true,
	".db-wal": true, ".db-shm": true, ".db-journal": true,
}

func isDatabase(p string) bool {
	return dbExts[strings.ToLower(filepath.Ext(p))]
}

// SkipDatabase 是给 Options.Skip 用的默认过滤器。
func SkipDatabase(path string) bool { return isDatabase(path) }
