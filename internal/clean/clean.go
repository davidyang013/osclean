package clean

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"osclean/internal/model"
	"osclean/internal/scan"
)

type Options struct {
	Apply   bool
	Verbose bool
	Force   bool // 即使扫描结果为 0 也执行（用于命令型项目）
}

type Outcome struct {
	Result *model.Result
	Before int64
	After  int64
	Freed  int64
	Skip   string
	Err    error
	Output string
}

// Run 依次执行清理。Apply 为 false 时只做演练。
func Run(ctx context.Context, results []*model.Result, opt Options) []*Outcome {
	outs := make([]*Outcome, 0, len(results))
	sudoReady := false

	for _, r := range results {
		o := &Outcome{Result: r, Before: r.Bytes}
		if r.Target == nil {
			o.Skip = "无效目标"
			outs = append(outs, o)
			continue
		}
		if r.Target.Action == model.ReportOnly {
			o.Skip = "仅统计，不做清理"
			outs = append(outs, o)
			continue
		}
		if !opt.Apply {
			o.Skip = "演练模式（加 --apply 才会真正执行）"
			outs = append(outs, o)
			continue
		}
		if r.Bytes == 0 && !opt.Force && r.Target.Action != model.RunCommand {
			o.Skip = "没有可清理的内容"
			outs = append(outs, o)
			continue
		}

		if r.Target.Sudo && os.Geteuid() != 0 && !sudoReady {
			if err := EnsureSudo(); err != nil {
				o.Err = err
				outs = append(outs, o)
				continue
			}
			sudoReady = true
		}

		out, err := apply(ctx, r.Target, opt)
		o.Err = err
		o.Output = out
		// 即使部分文件删不掉，也要复测，给用户真实的释放量
		o.After = scan.Measure(ctx, r.Target)
		o.Freed = o.Before - o.After
		if o.Freed < 0 {
			o.Freed = 0
		}
		outs = append(outs, o)
	}
	return outs
}

func apply(ctx context.Context, t *model.Target, opt Options) (string, error) {
	// 动态项目（微信 / 飞书）：由回调完成清理
	if t.CleanFn != nil {
		return "", t.CleanFn(ctx)
	}

	paths := scan.Expand(t)

	switch t.Action {
	case model.RunCommand:
		msg, err := runCmd(ctx, t)
		if err != nil && t.FallbackClear && len(paths) > 0 {
			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("命令失败（%v），退化为清空目录\n", err))
			for _, p := range paths {
				if cerr := Check(p, model.ClearDir); cerr != nil {
					sb.WriteString("跳过 " + p + ": " + cerr.Error() + "\n")
					continue
				}
				if cerr := clearDir(p, t.Sudo); cerr != nil {
					sb.WriteString("清空失败 " + p + ": " + cerr.Error() + "\n")
				} else {
					sb.WriteString("已清空 " + p + "\n")
				}
			}
			return sb.String(), nil
		}
		return msg, err

	case model.ClearDir:
		var firstErr error
		var sb strings.Builder
		for _, p := range paths {
			if err := Check(p, t.Action); err != nil {
				sb.WriteString("拒绝 " + p + ": " + err.Error() + "\n")
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if err := clearDir(p, t.Sudo); err != nil {
				sb.WriteString("部分失败 " + p + ": " + err.Error() + "\n")
				if firstErr == nil {
					firstErr = err
				}
			} else if opt.Verbose {
				sb.WriteString("已清空 " + p + "\n")
			}
		}
		if firstErr != nil {
			return sb.String(), firstErr
		}
		return sb.String(), nil

	case model.RemoveDir:
		var firstErr error
		for _, p := range paths {
			if err := Check(p, t.Action); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if _, err := os.Lstat(p); err != nil {
				continue // 不存在，无需处理
			}
			if err := removePath(p, t.Sudo); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return "", firstErr

	case model.PruneFiles:
		var firstErr error
		for _, p := range paths {
			if err := Check(p, t.Action); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if err := pruneFiles(p, t.MinAgeDays, t.Sudo); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return "", firstErr

	case model.TrashFiles:
		var firstErr error
		var n int
		for _, p := range paths {
			if err := Check(p, t.Action); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			c, err := trashOldFiles(p, t.MinAgeDays)
			n += c
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return fmt.Sprintf("已移入废纸篓 %d 个文件", n), firstErr
	}
	return "", nil
}

// ───────────────────────────── 基础操作 ─────────────────────────────

func clearDir(p string, sudo bool) error {
	fi, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !fi.IsDir() {
		return removePath(p, sudo)
	}

	if sudo && os.Geteuid() != 0 {
		// find -delete 可以处理权限混杂的目录树，且不会删除根目录本身
		cmd := exec.Command("sudo", "-n", "/usr/bin/find", p, "-mindepth", "1", "-depth", "-delete")
		out, err := cmd.CombinedOutput()
		if err != nil {
			// find 在部分文件删除失败时也返回非零，这里只提示
			return fmt.Errorf("%v: %s", err, compact(string(out)))
		}
		return nil
	}

	entries, err := os.ReadDir(p)
	if err != nil {
		return err
	}
	var errs []string
	for _, e := range entries {
		full := filepath.Join(p, e.Name())
		if err := os.RemoveAll(full); err != nil {
			errs = append(errs, filepath.Base(full))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("有 %d 项无法删除（可能受系统保护）", len(errs))
	}
	return nil
}

func removePath(p string, sudo bool) error {
	if sudo && os.Geteuid() != 0 {
		cmd := exec.Command("sudo", "-n", "/bin/rm", "-rf", "--", p)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, compact(string(out)))
		}
		return nil
	}
	return os.RemoveAll(p)
}

func runCmd(ctx context.Context, t *model.Target) (string, error) {
	if len(t.Cmd) == 0 {
		return "", nil
	}
	look := t.Cmd[0]
	if _, err := exec.LookPath(look); err != nil {
		return "", fmt.Errorf("找不到命令 %s", look)
	}

	var cmd *exec.Cmd
	if t.Sudo && os.Geteuid() != 0 {
		args := append([]string{"-n"}, t.Cmd...)
		cmd = exec.CommandContext(ctx, "sudo", args...)
	} else {
		cmd = exec.CommandContext(ctx, t.Cmd[0], t.Cmd[1:]...)
	}
	out, err := cmd.CombinedOutput()
	msg := compact(string(out))
	if err != nil {
		return msg, fmt.Errorf("%s 执行失败: %v", strings.Join(t.Cmd, " "), err)
	}
	return msg, nil
}

func pruneFiles(root string, days int, sudo bool) error {
	if days < 0 {
		days = 0
	}
	if sudo && os.Geteuid() != 0 {
		args := []string{"-n", "/usr/bin/find", root, "-type", "f", "-mtime", fmt.Sprintf("+%d", days), "-delete"}
		cmd := exec.Command("sudo", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, compact(string(out)))
		}
		return nil
	}

	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(p)
		}
		return nil
	})
}

func trashOldFiles(root string, days int) (int, error) {
	home := model.HomeDir()
	trashDir := filepath.Join(home, ".Trash")
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	n := 0

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		if !info.ModTime().Before(cutoff) {
			return nil
		}
		if moveToTrash(p, trashDir) == nil {
			n++
		}
		return nil
	})
	return n, err
}

func moveToTrash(src, trashDir string) error {
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(src)
	dst := filepath.Join(trashDir, base)
	for i := 1; ; i++ {
		if _, err := os.Lstat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(trashDir, fmt.Sprintf("%s %d", base, i))
		if i > 9999 {
			return fmt.Errorf("废纸篓重名过多")
		}
	}
	return os.Rename(src, dst)
}

func compact(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 800 {
		s = s[:800] + "…"
	}
	return s
}
