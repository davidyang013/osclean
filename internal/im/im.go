// Package im 负责微信 / 飞书的磁盘占用分析与瘦身。
//
// 这两个应用的数据都在受 TCC 保护的容器里，路径也随版本变化，
// 因此这里采用「探测候选目录 + 按目录名分类 + 显式展示」的方式，
// 只清理能确认是缓存的内容，聊天数据库一律不动。
package im

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	"osclean/internal/model"
)

// ErrPermission 表示目录存在但当前进程无权读取（通常是缺少完全磁盘访问权限）。
var ErrPermission = errors.New("无权读取：请在「系统设置 → 隐私与安全性 → 完全磁盘访问权限」中勾选你的终端")

// Force 由 CLI 的 --force 设置：允许在应用运行时清理。
var Force bool

// ───────────────────────────── 应用与分类 ─────────────────────────────

type App struct {
	Key   string   // wechat / feishu
	Name  string   // 显示名
	Roots []string // 已存在的数据根目录
	Procs []string // 进程名，用于判断是否在运行
}

func (a *App) Running() (bool, string) {
	for _, p := range a.Procs {
		if err := exec.Command("pgrep", "-x", p).Run(); err == nil {
			return true, p
		}
	}
	return false, ""
}

// Category 是可清理内容的类别。
type Category string

const (
	CatCache Category = "cache"
	CatLog   Category = "log"
	CatMedia Category = "media"
	CatFile  Category = "file"
)

func (c Category) Label() string {
	switch c {
	case CatCache:
		return "缓存"
	case CatLog:
		return "日志"
	case CatMedia:
		return "图片 / 视频 / 表情"
	case CatFile:
		return "接收的文件"
	}
	return string(c)
}

func (c Category) Risk() model.Risk {
	switch c {
	case CatCache, CatLog:
		return model.Safe
	case CatMedia:
		return model.Caution
	default:
		return model.Dangerous
	}
}

// DirHit 是一个被识别出来的、可清理的目录。
type DirHit struct {
	Category Category
	Path     string
	Bytes    int64
	Files    int64
}

// CatStat 是某一类内容的小计。
type CatStat struct {
	Bytes int64
	Files int64
	Dirs  []DirHit
}

// Report 是一个应用的数据占用报告。
type Report struct {
	App        *App
	Total      int64
	Files      int64
	ByCat      map[Category]*CatStat
	DB         int64 // 聊天记录 / 数据库 / 备份，受保护
	Other      int64
	PermDenied bool

	seen map[inode]struct{}
}

func (r *Report) Stat(c Category) CatStat {
	if s, ok := r.ByCat[c]; ok && s != nil {
		return *s
	}
	return CatStat{}
}

// Bytes 返回若干类别的合计。
func (r *Report) Bytes(cats ...Category) int64 {
	var n int64
	for _, c := range cats {
		n += r.Stat(c).Bytes
	}
	return n
}

// Hits 返回若干类别下的具体目录。
func (r *Report) Hits(cats ...Category) []DirHit {
	var out []DirHit
	for _, c := range cats {
		if s, ok := r.ByCat[c]; ok && s != nil {
			out = append(out, s.Dirs...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	return out
}

// ───────────────────────────── 探测 ─────────────────────────────

var (
	appsOnce sync.Once
	appsList []*App
)

// Apps 返回检测到的应用（只保留数据目录存在的）。
func Apps() []*App {
	appsOnce.Do(func() { appsList = detect() })
	return appsList
}

// Find 按 key 查找应用。
func Find(key string) *App {
	for _, a := range Apps() {
		if a.Key == key {
			return a
		}
	}
	return nil
}

func detect() []*App {
	home := model.HomeDir()
	gc := filepath.Join(home, "Library/Group Containers")
	j := func(parts ...string) string { return filepath.Join(parts...) }

	wechat := globExisting(
		filepath.Join(gc, "*.com.tencent.xinWeChat"),
		j(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents"),
		j(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files"),
		j(home, "Library/Containers/com.tencent.xinWeChat/Data/Library/Application Support/com.tencent.xinWeChat"),
		j(home, "Library/Application Support/com.tencent.xinWeChat"),
	)
	feishu := globExisting(
		filepath.Join(gc, "*.com.bytedance.macos.feishu"),
		filepath.Join(gc, "*.feishu"),
		j(home, "Library/Containers/com.bytedance.macos.feishu/Data"),
		j(home, "Library/Application Support/Lark"),
		j(home, "Library/Application Support/Feishu"),
		j(home, "Library/Containers/com.bytedance.macos.feishu/Data/Library/Application Support/Lark"),
	)

	var out []*App
	if len(wechat) > 0 {
		out = append(out, &App{Key: "wechat", Name: "微信", Roots: pruneNested(wechat), Procs: []string{"WeChat"}})
	}
	if len(feishu) > 0 {
		out = append(out, &App{Key: "feishu", Name: "飞书", Roots: pruneNested(feishu), Procs: []string{"Feishu", "Lark"}})
	}
	return out
}

// pruneNested 去掉被其它根目录包含的路径，避免重复统计。
func pruneNested(roots []string) []string {
	sort.Slice(roots, func(i, j int) bool { return len(roots[i]) < len(roots[j]) })
	var out []string
	for _, p := range roots {
		nested := false
		for _, kept := range out {
			if p == kept || strings.HasPrefix(p, kept+string(os.PathSeparator)) {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, p)
		}
	}
	return out
}

func globExisting(patterns ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, pat := range patterns {
		matches, err := filepath.Glob(pat)
		if err != nil {
			continue
		}
		for _, p := range matches {
			p = filepath.Clean(p)
			if seen[p] {
				continue
			}
			fi, err := os.Stat(p)
			if err != nil || !fi.IsDir() {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// NewApp 用于测试：直接用给定目录构造一个应用。
func NewApp(key, name string, roots []string) *App {
	return &App{Key: key, Name: name, Roots: roots}
}

// ───────────────────────────── 扫描 ─────────────────────────────

var (
	reportMu sync.Mutex
	reports  = map[string]*Report{}
)

// Report 返回应用的数据报告（同一进程内缓存；清理后需 invalidate）。
func LoadReport(ctx context.Context, a *App) (*Report, error) {
	reportMu.Lock()
	defer reportMu.Unlock()
	if r, ok := reports[a.Key]; ok {
		return r, nil
	}
	r := scanApp(ctx, a)
	reports[a.Key] = r
	return r, nil
}

func invalidate(key string) {
	reportMu.Lock()
	delete(reports, key)
	reportMu.Unlock()
}

const maxDepth = 12

func scanApp(ctx context.Context, a *App) *Report {
	r := &Report{App: a, ByCat: map[Category]*CatStat{}, seen: map[inode]struct{}{}}
	if len(a.Roots) == 0 {
		return r
	}
	for _, root := range a.Roots {
		r.walk(ctx, root, 0, false)
	}
	return r
}

type inode struct {
	dev int32
	ino uint64
}

func (r *Report) walk(ctx context.Context, dir string, depth int, inDB bool) {
	if depth > maxDepth {
		return
	}
	if ctx.Err() != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsPermission(err) {
			r.PermDenied = true
		}
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		p := filepath.Join(dir, e.Name())
		name := strings.ToLower(e.Name())

		if e.IsDir() {
			if cat, ok := classifyDir(name); ok {
				b, f := r.dirSize(ctx, p)
				s := r.stat(cat)
				s.Bytes += b
				s.Files += f
				s.Dirs = append(s.Dirs, DirHit{Category: cat, Path: p, Bytes: b, Files: f})
				r.Total += b
				r.Files += f
				continue
			}
			// 数据库目录：不下手，但继续往下找缓存/媒体子目录
			r.walk(ctx, p, depth+1, inDB || isDBDir(name))
			continue
		}

		info, ierr := e.Info()
		if ierr != nil || !info.Mode().IsRegular() {
			continue
		}
		b := allocSize(info)
		r.Total += b
		r.Files++
		if inDB || isDBFile(name) {
			r.DB += b
		} else {
			r.Other += b
		}
	}
}

func (r *Report) stat(c Category) *CatStat {
	if s, ok := r.ByCat[c]; ok {
		return s
	}
	s := &CatStat{}
	r.ByCat[c] = s
	return s
}

func (r *Report) dirSize(ctx context.Context, root string) (int64, int64) {
	var bytes, files int64
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsPermission(err) {
				r.PermDenied = true
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
			k := inode{dev: st.Dev, ino: st.Ino}
			if _, dup := r.seen[k]; dup {
				return nil
			}
			r.seen[k] = struct{}{}
		}
		bytes += allocSize(info)
		files++
		return nil
	})
	return bytes, files
}

func allocSize(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if b := int64(st.Blocks) * 512; b > 0 {
			return b
		}
	}
	return fi.Size()
}

// ───────────────────────────── 分类规则 ─────────────────────────────

var cacheNames = set(
	"cache", "caches", "gpucache", "code cache", "dawnwebgpucache",
	"dawnwebgpu", "shadercache", "grshadercache", "service worker",
	"blob_storage", "crashpad", "aha", "webcache", "httpcache",
	"cache_data", "cachestorage", "cache-storage", "cache files",
	"imagecache", "videocache", "filecache",
)

var logNames = set("log", "logs", "crash reports", "diagnosticreports")

var mediaNames = set(
	"messagetemp", "imagetemp", "videotemp", "audiotemp",
	"attach", "attachment", "attachments",
	"image", "images", "img", "video", "videos", "voice", "voice2",
	"audio", "audios", "emoticon", "emoticons", "sticker", "stickers",
	"thumb", "thumbs", "thumbnail", "thumbnails", "preview", "previews",
	"media",
)

var fileNames = set("file", "files", "download", "downloads", "received", "recv")

var dbNames = set(
	"db", "database", "databases", "sdk_storage", "msg", "message", "messages",
	"contact", "contacts", "session", "sessions", "favorite", "favorites",
	"storage", "sqlite", "backup", "backups",
)

var dbExts = set(".db", ".sqlite", ".sqlite3", ".db-wal", ".db-shm", ".db-journal")

func classifyDir(name string) (Category, bool) {
	switch {
	case cacheNames[name]:
		return CatCache, true
	case logNames[name]:
		return CatLog, true
	// 媒体优先于其他：MessageTemp 同时也像 temp，但必须按媒体处理
	case mediaNames[name]:
		return CatMedia, true
	case fileNames[name]:
		return CatFile, true
	}
	return "", false
}

func isDBDir(name string) bool { return dbNames[name] }

func isDBFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return dbExts[ext]
}

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

// ───────────────────────────── 清理 ─────────────────────────────

// Clean 删除指定类别的全部目录内容（保留目录本身）。
func Clean(ctx context.Context, a *App, cats ...Category) error {
	rep, err := LoadReport(ctx, a)
	if err != nil {
		return err
	}
	if len(rep.Hits(cats...)) == 0 {
		if rep.PermDenied {
			return ErrPermission
		}
		return nil
	}
	if running, proc := a.Running(); running && !Force {
		return fmt.Errorf("%s 正在运行（%s），请先退出应用再清理（或加 --force）", a.Name, proc)
	}

	for _, h := range rep.Hits(cats...) {
		if !underRoots(h.Path, a.Roots) {
			continue
		}
		fi, err := os.Lstat(h.Path)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if err := removeContents(h.Path); err != nil {
			return err
		}
	}
	invalidate(a.Key)
	return nil
}

// CleanPath 清理应用数据目录内的一个相对路径（用于布局无法识别时的手动指定）。
func CleanPath(ctx context.Context, a *App, rel string) error {
	target, err := resolveRel(a, rel)
	if err != nil {
		return err
	}
	if running, proc := a.Running(); running && !Force {
		return fmt.Errorf("%s 正在运行（%s），请先退出应用再清理（或加 --force）", a.Name, proc)
	}
	if err := removeContents(target); err != nil {
		return err
	}
	invalidate(a.Key)
	return nil
}

func resolveRel(a *App, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("路径为空")
	}
	rel = filepath.FromSlash(rel)
	for _, root := range a.Roots {
		p := filepath.Join(root, rel)
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		cleanRoot, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if abs != cleanRoot && !strings.HasPrefix(abs, cleanRoot+string(os.PathSeparator)) {
			continue
		}
		fi, err := os.Lstat(abs)
		if err != nil || !fi.IsDir() {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("拒绝操作符号链接")
		}
		return abs, nil
	}
	return "", fmt.Errorf("在应用数据目录中找不到：%s", rel)
}

func underRoots(p string, roots []string) bool {
	for _, r := range roots {
		if p == r {
			return false // 不允许删根目录本身
		}
		if strings.HasPrefix(p, r+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func removeContents(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var failed int
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d 项无法删除（可能被占用或受保护）", failed)
	}
	return nil
}

// ───────────────────────────── 探索 ─────────────────────────────

// DirSize 是探索模式下的一行。
type DirSize struct {
	Path  string
	Bytes int64
	Files int64
}

// Explore 返回数据目录内最大的若干子目录（深度不超过 depth）。
func Explore(ctx context.Context, a *App, depth, top int) []DirSize {
	if depth <= 0 {
		depth = 3
	}
	var out []DirSize
	for _, root := range a.Roots {
		walkSizes(ctx, root, 0, depth, &out)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	if top > 0 && len(out) > top {
		out = out[:top]
	}
	return out
}

func walkSizes(ctx context.Context, p string, depth, maxDepth int, out *[]DirSize) (int64, int64) {
	if ctx.Err() != nil {
		return 0, 0
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return 0, 0
	}
	var total, files int64
	for _, e := range entries {
		full := filepath.Join(p, e.Name())
		if e.IsDir() {
			if e.Type()&fs.ModeSymlink != 0 {
				continue
			}
			b, f := walkSizes(ctx, full, depth+1, maxDepth, out)
			total += b
			files += f
			continue
		}
		info, ierr := e.Info()
		if ierr != nil || !info.Mode().IsRegular() {
			continue
		}
		total += allocSize(info)
		files++
	}
	if depth <= maxDepth {
		*out = append(*out, DirSize{Path: p, Bytes: total, Files: files})
	}
	return total, files
}
