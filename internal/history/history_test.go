package history

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecordLoadSummarize(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	entries := []Entry{
		{At: "2026-12-09T03:30:00+08:00", Kind: "clean", Trigger: "schedule", Groups: []string{"logs"}, Targets: 2, Freed: 100, OK: true},
		{At: "2026-12-10T21:00:00+08:00", Kind: "im", Trigger: "manual", Groups: []string{"wechat"}, Freed: 250, OK: true},
		{At: "2026-12-11T03:30:00+08:00", Kind: "clean", Trigger: "schedule", Freed: 10, OK: false, Error: "部分失败"},
	}
	for _, e := range entries {
		if err := Record(e); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != len(entries) {
		t.Fatalf("记录数 = %d, want %d", len(got), len(entries))
	}
	if got[0].V != Version {
		t.Errorf("版本 = %d, want %d", got[0].V, Version)
	}

	s := Summarize(got)
	if s.Runs != 3 || s.OKRuns != 2 || s.FailedRuns != 1 {
		t.Errorf("次数 = %+v, want 3/2/1", s)
	}
	if s.TotalFreed != 360 {
		t.Errorf("累计释放 = %d, want 360", s.TotalFreed)
	}
	if s.Since != entries[0].At || s.LastRunAt != entries[2].At {
		t.Errorf("时间范围 = %s ~ %s", s.Since, s.LastRunAt)
	}

	recent := Recent(got, 2)
	if len(recent) != 2 || recent[0].At != entries[2].At {
		t.Errorf("Recent = %+v, want 最新两条倒序", recent)
	}
}

func TestLoadSkipsCorruptLines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".osclean", "history.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `{"v":1,"at":"2026-12-01T00:00:00Z","freed":42,"ok":true}
not json

{"at":"","freed":99,"ok":true}
{"v":1,"at":"2026-12-02T00:00:00Z","freed":1,"ok":false}
`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("有效记录数 = %d, want 2", len(got))
	}
	if s := Summarize(got); s.TotalFreed != 43 || s.Runs != 2 {
		t.Errorf("汇总 = %+v, want 43/2", s)
	}
}

func TestLoadMissingFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("记录数 = %d, want 0", len(got))
	}
}
