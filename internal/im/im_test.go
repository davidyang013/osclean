package im

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// buildFixture 造一个接近真实布局的目录树：
//
//	Cache/            -> 缓存（安全）
//	logs/             -> 日志（安全）
//	Message/MessageTemp/ -> 图片视频（谨慎）
//	msg/message_0.db  -> 数据库（受保护）
//	file/             -> 接收的文件（危险）
func buildFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]int{
		"Cache/blob.bin":                128 * 1024,
		"Cache/sub/data.bin":            64 * 1024,
		"logs/app.log":                  32 * 1024,
		"Message/MessageTemp/img.jpg":   256 * 1024,
		"Message/MessageTemp/clip.mp4":  512 * 1024,
		"msg/message_0.db":              320 * 1024,
		"msg/message_0.db-wal":          16 * 1024,
		"file/report.pdf":               400 * 1024,
		"Library/Application Support/x": 8 * 1024,
	}
	for rel, size := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestScanFixture(t *testing.T) {
	root := buildFixture(t)
	app := NewApp("fixture-scan", "Fixture", []string{root})

	rep, err := LoadReport(context.Background(), app)
	if err != nil {
		t.Fatal(err)
	}
	if rep.PermDenied {
		t.Fatal("fixture 不应被判定为无权限")
	}

	cases := []struct {
		name string
		got  int64
		min  int64
	}{
		{"cache", rep.Stat(CatCache).Bytes, 192 * 1024},
		{"log", rep.Stat(CatLog).Bytes, 32 * 1024},
		{"media", rep.Stat(CatMedia).Bytes, 768 * 1024},
		{"file", rep.Stat(CatFile).Bytes, 400 * 1024},
		{"db", rep.DB, 336 * 1024},
	}
	for _, c := range cases {
		if c.got < c.min {
			t.Errorf("%s: got %d, want >= %d", c.name, c.got, c.min)
		}
	}
	if rep.Total < 1000*1024 {
		t.Errorf("total 偏小: %d", rep.Total)
	}
	if got := rep.Bytes(CatCache, CatLog); got < 224*1024 {
		t.Errorf("cache+log 合计偏小: %d", got)
	}
}

func TestCleanKeepsDatabase(t *testing.T) {
	root := buildFixture(t)
	app := NewApp("fixture-clean", "Fixture", []string{root})

	if err := Clean(context.Background(), app, CatCache, CatLog, CatMedia, CatFile); err != nil {
		t.Fatalf("Clean: %v", err)
	}

	// 可清理目录应为空
	for _, rel := range []string{"Cache", "logs", "Message/MessageTemp", "file"} {
		entries, err := os.ReadDir(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("%s 应仍存在: %v", rel, err)
		}
		if len(entries) != 0 {
			t.Errorf("%s 应为空，实际还有 %d 项", rel, len(entries))
		}
	}

	// 数据库必须原封不动
	for _, rel := range []string{"msg/message_0.db", "msg/message_0.db-wal"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("数据库文件不应被删除: %s", rel)
		}
	}
	// 未分类目录也不应被动
	if _, err := os.Stat(filepath.Join(root, "Library/Application Support/x")); err != nil {
		t.Error("未分类目录不应被删除")
	}
}

func TestCleanRespectsRunningApp(t *testing.T) {
	root := buildFixture(t)
	app := NewApp("fixture-running", "Fixture", []string{root})

	// 起一个真实进程，验证「应用运行中」的检测链路
	cmd := exec.Command("/bin/sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("无法启动测试进程:", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	app.Procs = []string{"sleep"}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if ok, _ := app.Running(); ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	Force = false
	defer func() { Force = false }()

	if running, _ := app.Running(); !running {
		t.Skip("测试进程未被 pgrep 识别，跳过")
	}

	err := Clean(context.Background(), app, CatCache)
	if err == nil {
		t.Fatal("应用运行时应拒绝清理")
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "Cache")); len(entries) == 0 {
		t.Fatal("拒绝清理时不应删除任何内容")
	}
}

func TestCleanPathStaysInsideRoot(t *testing.T) {
	root := buildFixture(t)
	app := NewApp("fixture-path", "Fixture", []string{root})

	if err := CleanPath(context.Background(), app, "../outside"); err == nil {
		t.Fatal("应拒绝逃逸到根目录之外")
	}
	if err := CleanPath(context.Background(), app, "Message/MessageTemp"); err != nil {
		t.Fatalf("合法路径应被接受: %v", err)
	}
}

func TestExplore(t *testing.T) {
	root := buildFixture(t)
	app := NewApp("fixture-explore", "Fixture", []string{root})

	list := Explore(context.Background(), app, 3, 10)
	if len(list) == 0 {
		t.Fatal("explore 应返回结果")
	}
	// 第一项应当是整棵树（根目录）
	if list[0].Bytes < 1000*1024 {
		t.Errorf("根目录大小异常: %d", list[0].Bytes)
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]Category{
		"Cache":       CatCache,
		"GPUCache":    CatCache,
		"Code Cache":  CatCache,
		"logs":        CatLog,
		"MessageTemp": CatMedia,
		"Message":     "", // 数据库目录，不直接清理
		"image":       CatMedia,
		"file":        CatFile,
		"Download":    CatFile,
	}
	for name, want := range cases {
		got, ok := classifyDir(toLower(name))
		if want == "" {
			if ok {
				t.Errorf("%s 不应被分类为可清理目录，实际 %s", name, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("%s: got (%s,%v), want %s", name, got, ok, want)
		}
	}
}

func toLower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
