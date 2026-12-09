package schedule

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeTime(t *testing.T) {
	cases := map[string]string{
		"":      "03:30",
		"   ":   "03:30",
		"3:5":   "03:05",
		"03:30": "03:30",
		"09:07": "09:07",
		"24:00": "03:30",
		"12:60": "03:30",
		"abc":   "03:30",
	}
	for in, want := range cases {
		if got := NormalizeTime(in); got != want {
			t.Errorf("NormalizeTime(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNextRunAt(t *testing.T) {
	// 23:59：应推进到下一个自然日的 23:59。
	next := NextRunAt("23:59")
	if next.Hour() != 23 || next.Minute() != 59 {
		t.Fatalf("NextRunAt(23:59) = %v", next)
	}
	if !next.After(time.Now()) {
		t.Fatalf("NextRunAt 应返回未来的时间：%v", next)
	}
}

func TestBuildPlist(t *testing.T) {
	cfg := Config{Enabled: true, Time: "04:15", Groups: []string{"logs", "caches"}}
	plist := BuildPlist(cfg, "/usr/local/bin/osclean")
	for _, want := range []string{
		"<string>com.osclean.clean</string>",
		"<string>/usr/local/bin/osclean</string>",
		"<string>clean</string>",
		"<string>--apply</string>",
		"<string>-y</string>",
		"<string>--json</string>",
		"<string>--group</string>",
		"<string>logs,caches</string>",
		"<key>StartCalendarInterval</key>",
		"<key>Hour</key>",
		"<key>Minute</key>",
		"<key>OSCLEAN_SCHEDULED</key>",
		"<key>KeepAlive</key>",
		"<key>RunAtLoad</key>",
		"<key>StandardOutPath</key>",
		"<key>StandardErrorPath</key>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist 缺少 %q\n%s", want, plist)
		}
	}
	if !strings.Contains(plist, "<integer>4</integer>") || !strings.Contains(plist, "<integer>15</integer>") {
		t.Errorf("plist 的 StartCalendarInterval 应为 04:15:\n%s", plist)
	}
	if !strings.Contains(plist, "<false/>") {
		t.Errorf("plist 应包含 RunAtLoad/KeepAlive 的 false:\n%s", plist)
	}
}

func TestBuildPlistNoGroups(t *testing.T) {
	plist := BuildPlist(Config{Time: "03:30"}, "/usr/local/bin/osclean")
	if strings.Contains(plist, "--group") {
		t.Errorf("未配置白名单时不应包含 --group:\n%s", plist)
	}
}

func TestConfigRoundtrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg := DefaultConfig()
	if cfg.Time != "03:30" {
		t.Fatalf("默认时间 = %q", cfg.Time)
	}
	cfg.Enabled = true
	cfg.Time = "05:45"
	cfg.Groups = []string{"logs", "caches"}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Time != "05:45" {
		t.Fatalf("roundtrip 配置错了：%+v", got)
	}
	if len(got.Groups) != 2 || got.Groups[0] != "logs" || got.Groups[1] != "caches" {
		t.Fatalf("roundtrip groups 错了：%v", got.Groups)
	}

	// 配置目录应自动创建。
	if _, err := os.Stat(filepath.Join(home, ".osclean")); err != nil {
		t.Fatalf("~/.osclean 应已创建：%v", err)
	}
}

func TestUpdateLastRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := UpdateLastRun(2048); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.LastFreed != 2048 || got.LastRunAt == "" {
		t.Fatalf("UpdateLastRun 后状态不对：%+v", got)
	}
}
