package im

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Derived 描述微信「一份内容存多份」的机制：
// 同一张图会有缩略图(_t)、原图(.dat)、高清(_h) 三个文件；
// 同一个视频会有原始档(_raw.mp4) 和转码版(.mp4)。
type Derived struct {
	// 图片三件套
	ThumbFiles, ThumbBytes int64
	HDFiles, HDBytes       int64
	OrigFiles, OrigBytes   int64

	// 可以安全删除的副本（删除后仍能由另一份重建 / 重新下载）
	SafeThumbFiles, SafeThumbBytes int64
	SafeHDFiles, SafeHDBytes       int64
	SafeRawFiles, SafeRawBytes     int64

	// 视频
	RawFiles, RawBytes int64
	VidFiles, VidBytes int64

	// 缓存
	CacheFiles, CacheBytes int64

	thumbPaths []string
	hdPaths    []string
	rawPaths   []string
}

// DerivedKind 是要清理的副本类型。
type DerivedKind string

const (
	KindThumb DerivedKind = "thumb" // _t.dat 缩略图，且存在原图或高清
	KindHD    DerivedKind = "hd"    // _h.dat 高清，且存在原图
	KindRaw   DerivedKind = "raw"   // _raw.mp4 原始档，且存在转码版
)

type attachSet struct {
	thumb, hd, orig             string
	thumbSize, hdSize, origSize int64
}

type videoSet struct {
	raw, norm         string
	rawSize, normSize int64
}

// Analyze 扫描微信的数据目录，统计机制性重复。
func Analyze(ctx context.Context, a *App) *Derived {
	d := &Derived{}
	attaches := make(map[string]*attachSet)
	videos := make(map[string]*videoSet)

	for _, root := range a.Roots {
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return nil
			}
			if e.IsDir() || e.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			info, ierr := e.Info()
			if ierr != nil || !info.Mode().IsRegular() {
				return nil
			}
			size := info.Size()

			if inPath(p, "msg", "attach") {
				dir, base := filepath.Split(p)
				key, kind := "", ""
				switch {
				case strings.HasSuffix(base, "_t.dat"):
					key, kind = strings.TrimSuffix(base, "_t.dat"), "t"
				case strings.HasSuffix(base, "_h.dat"):
					key, kind = strings.TrimSuffix(base, "_h.dat"), "h"
				case strings.HasSuffix(base, ".dat"):
					key, kind = strings.TrimSuffix(base, ".dat"), "o"
				}
				if kind == "" {
					return nil
				}
				set := attaches[dir+key]
				if set == nil {
					set = &attachSet{}
					attaches[dir+key] = set
				}
				switch kind {
				case "t":
					set.thumb, set.thumbSize = p, size
					d.ThumbFiles++
					d.ThumbBytes += size
				case "h":
					set.hd, set.hdSize = p, size
					d.HDFiles++
					d.HDBytes += size
				case "o":
					set.orig, set.origSize = p, size
					d.OrigFiles++
					d.OrigBytes += size
				}
				return nil
			}

			if inPath(p, "msg", "video") {
				dir, base := filepath.Split(p)
				key, kind := "", ""
				switch {
				case strings.HasSuffix(base, "_raw.mp4"):
					key, kind = strings.TrimSuffix(base, "_raw.mp4"), "raw"
				case strings.HasSuffix(base, ".mp4"):
					key, kind = strings.TrimSuffix(base, ".mp4"), "norm"
				}
				if kind == "" {
					return nil
				}
				set := videos[dir+key]
				if set == nil {
					set = &videoSet{}
					videos[dir+key] = set
				}
				if kind == "raw" {
					set.raw, set.rawSize = p, size
					d.RawFiles++
					d.RawBytes += size
				} else {
					set.norm, set.normSize = p, size
					d.VidFiles++
					d.VidBytes += size
				}
				return nil
			}

			if strings.Contains(p, string(os.PathSeparator)+"cache"+string(os.PathSeparator)) {
				d.CacheFiles++
				d.CacheBytes += size
			}
			return nil
		})
	}

	for _, s := range attaches {
		if s.thumb != "" && (s.orig != "" || s.hd != "") {
			d.SafeThumbFiles++
			d.SafeThumbBytes += s.thumbSize
			d.thumbPaths = append(d.thumbPaths, s.thumb)
		}
		if s.hd != "" && s.orig != "" {
			d.SafeHDFiles++
			d.SafeHDBytes += s.hdSize
			d.hdPaths = append(d.hdPaths, s.hd)
		}
	}
	for _, v := range videos {
		if v.raw != "" && v.norm != "" {
			d.SafeRawFiles++
			d.SafeRawBytes += v.rawSize
			d.rawPaths = append(d.rawPaths, v.raw)
		}
	}
	return d
}

func inPath(p string, parts ...string) bool {
	sep := string(os.PathSeparator)
	needle := sep + strings.Join(parts, sep) + sep
	return strings.Contains(p, needle)
}

// CleanDerived 删除指定的冗余副本，返回释放的字节数。
func CleanDerived(ctx context.Context, a *App, kinds ...DerivedKind) (int64, error) {
	if running, proc := a.Running(); running && !Force {
		return 0, fmt.Errorf("%s 正在运行（%s），请先退出应用再清理（或加 --force）", a.Name, proc)
	}
	d := Analyze(ctx, a)

	var paths []string
	for _, k := range kinds {
		switch k {
		case KindThumb:
			paths = append(paths, d.thumbPaths...)
		case KindHD:
			paths = append(paths, d.hdPaths...)
		case KindRaw:
			paths = append(paths, d.rawPaths...)
		}
	}

	var freed int64
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		if !underRoots(p, a.Roots) {
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		size := fi.Size()
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Blocks > 0 {
			size = st.Blocks * 512
		}
		if err := os.Remove(p); err != nil {
			continue
		}
		freed += size
	}
	invalidate(a.Key)
	return freed, nil
}

// DerivedLabel 返回类型的中文名。
func DerivedLabel(k DerivedKind) string {
	switch k {
	case KindThumb:
		return "缩略图"
	case KindHD:
		return "高清副本"
	case KindRaw:
		return "视频原始档"
	}
	return string(k)
}
