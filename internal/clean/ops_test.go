package clean

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"osclean/internal/model"
	"osclean/internal/scan"
)

func timeNowAddDays(d int) time.Time {
	return time.Now().Add(time.Duration(d) * 24 * time.Hour)
}

// 在真实的白名单目录（~/Library/Caches）里建一个自测目录，
// 验证 clearDir 会删除内容但保留目录本身。
func TestClearDirKeepsDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Library/Caches", "osclean-selftest")
	_ = os.RemoveAll(dir)
	defer os.RemoveAll(dir)

	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.bin"), make([]byte, 8192), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := clearDir(dir, false); err != nil {
		t.Fatalf("clearDir: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("目录应当仍然存在: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("目录应为空，实际还有 %d 项", len(entries))
	}
}

func TestPruneFilesRespectsAge(t *testing.T) {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Library/Caches", "osclean-prunetest")
	_ = os.RemoveAll(dir)
	defer os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	oldFile := filepath.Join(dir, "old.tmp")
	newFile := filepath.Join(dir, "new.tmp")
	_ = os.WriteFile(oldFile, []byte("old"), 0o644)
	_ = os.WriteFile(newFile, []byte("new"), 0o644)

	past := timeNowAddDays(-30)
	if err := os.Chtimes(oldFile, past, past); err != nil {
		t.Fatal(err)
	}

	if err := pruneFiles(dir, 7, false); err != nil {
		t.Fatalf("pruneFiles: %v", err)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatal("旧文件应被删除")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatal("新文件不应被删除")
	}
}

// 端到端：在真实白名单目录里造一点数据，走完整的 scan -> clean -> 复测 流程。
func TestRunEndToEnd(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Library/Caches", "osclean-e2e")
	_ = os.RemoveAll(dir)
	defer os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.bin"), make([]byte, 1<<20), 0o644); err != nil {
		t.Fatal(err)
	}

	target := &model.Target{
		ID:     "e2e",
		Name:   "e2e",
		Action: model.ClearDir,
		Paths:  []string{dir},
		Risk:   model.Safe,
	}
	results := scan.Run(context.Background(), []*model.Target{target}, scan.Options{Workers: 1})
	if results[0].Bytes <= 0 {
		t.Fatalf("扫描应得到正的大小，实际 %d", results[0].Bytes)
	}

	outs := Run(context.Background(), results, Options{Apply: true, Force: true})
	if len(outs) != 1 {
		t.Fatalf("期望 1 个结果，实际 %d", len(outs))
	}
	if outs[0].Err != nil {
		t.Fatalf("清理失败: %v", outs[0].Err)
	}
	if outs[0].Freed <= 0 {
		t.Fatalf("期望释放 > 0，实际 %d", outs[0].Freed)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("目录应被清空，实际还有 %d 项", len(entries))
	}
}
