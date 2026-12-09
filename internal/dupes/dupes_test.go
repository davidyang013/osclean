package dupes

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanFindsCopiesButNotHardlinks(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("wx"), 100*1024) // 200KB

	a := filepath.Join(root, "a.dat")
	b := filepath.Join(root, "sub", "b.dat")
	c := filepath.Join(root, "other", "c.dat")
	write(t, a, data)
	write(t, b, data)
	write(t, c, data)

	// d 是 a 的硬链接：不算浪费
	d := filepath.Join(root, "d.dat")
	if err := os.Link(a, d); err != nil {
		t.Fatal(err)
	}
	// 明确 a 最早，保证被选为保留项
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(a, old, old)

	// 不同内容不应成组
	write(t, filepath.Join(root, "unique.dat"), bytes.Repeat([]byte("zz"), 100*1024))

	rep := Scan(context.Background(), []string{root}, Options{MinSize: 1})
	if len(rep.Groups) != 1 {
		t.Fatalf("重复组应为 1，实际 %d", len(rep.Groups))
	}
	g := rep.Groups[0]
	if len(g.Files) != 3 {
		t.Fatalf("同 inode 应合并，期望 3 个不同 inode，实际 %d", len(g.Files))
	}
	if g.Files[0].Path != a {
		t.Errorf("应保留最早的 a，实际 %s", g.Files[0].Path)
	}
	if g.Wasted <= 0 {
		t.Errorf("wasted 应大于 0")
	}
	if rep.Wasted != g.Wasted {
		t.Errorf("report.wasted=%d 与组不一致 %d", rep.Wasted, g.Wasted)
	}
}

func TestDedupeKeepsEveryPath(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("dup"), 80*1024)

	a := filepath.Join(root, "keep.dat")
	b := filepath.Join(root, "copy1.dat")
	c := filepath.Join(root, "copy2.dat")
	write(t, a, data)
	write(t, b, data)
	write(t, c, data)

	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(a, old, old)

	rep := Scan(context.Background(), []string{root}, Options{MinSize: 1})
	res := Dedupe(context.Background(), rep, DedupeOptions{})
	if res.Linked != 2 {
		t.Fatalf("应硬链接 2 个文件，实际 %d（errors=%v）", res.Linked, res.Errors)
	}
	if res.Freed <= 0 {
		t.Error("应回收大于 0 的字节")
	}

	// 所有路径都还在，内容不变
	for _, p := range []string{a, b, c} {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s 应仍存在: %v", p, err)
		}
		if !bytes.Equal(got, data) {
			t.Fatalf("%s 内容被破坏", p)
		}
	}
	// 三个路径应共享同一个 inode
	ino := func(p string) uint64 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Sys().(*syscall.Stat_t).Ino
	}
	if ino(a) != ino(b) || ino(a) != ino(c) {
		t.Error("去重后应共享同一 inode")
	}
}

func TestDedupeNeverTouchesDatabases(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("db"), 100*1024)

	x := filepath.Join(root, "msg", "message_0.db")
	y := filepath.Join(root, "msg", "copy.db")
	write(t, x, data)
	write(t, y, data)

	rep := Scan(context.Background(), []string{root}, Options{MinSize: 1})
	if len(rep.Groups) != 1 {
		t.Fatalf("数据库也应能被检测出重复，实际 %d 组", len(rep.Groups))
	}
	res := Dedupe(context.Background(), rep, DedupeOptions{})
	if res.Linked != 0 {
		t.Fatalf("不应硬链接数据库，实际 %d", res.Linked)
	}
	if res.Skipped == 0 {
		t.Error("应记录跳过")
	}

	fi1, _ := os.Stat(x)
	fi2, _ := os.Stat(y)
	if fi1.Sys().(*syscall.Stat_t).Ino == fi2.Sys().(*syscall.Stat_t).Ino {
		t.Error("数据库不应共享 inode")
	}
}

func TestSkipDatabase(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("x"), 100*1024)
	write(t, filepath.Join(root, "a.db"), data)
	write(t, filepath.Join(root, "b.db"), data)

	rep := Scan(context.Background(), []string{root}, Options{MinSize: 1, Skip: SkipDatabase})
	if len(rep.Groups) != 0 {
		t.Errorf("SkipDatabase 后不应有重复组，实际 %d", len(rep.Groups))
	}
}

func TestMinSizeFilters(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("y"), 1024)
	write(t, filepath.Join(root, "a"), data)
	write(t, filepath.Join(root, "b"), data)

	if rep := Scan(context.Background(), []string{root}, Options{MinSize: DefaultMinSize}); len(rep.Groups) != 0 {
		t.Error("小于阈值不应参与比对")
	}
	if rep := Scan(context.Background(), []string{root}, Options{MinSize: 1}); len(rep.Groups) != 1 {
		t.Error("阈值放低后应能发现重复")
	}
}
