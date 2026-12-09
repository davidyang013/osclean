package clean

import (
	"os"
	"path/filepath"
	"testing"

	"osclean/internal/model"
)

func TestCheckRejectsDangerousPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	cases := []string{
		"/",
		"/System",
		"/Library",
		"/Applications",
		"/Users",
		home,
		home + "/Library",
		"/private/var/vm/swapfile0",
		"/Volumes/MyDisk/important.txt",
		"/etc/passwd",
	}
	for _, p := range cases {
		if err := Check(p, model.ClearDir); err == nil {
			t.Errorf("expected Check(%q) to fail", p)
		}
	}
}

func TestCheckAllowsKnownCaches(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	cases := []string{
		filepath.Join(home, "Library/Caches"),
		filepath.Join(home, "Library/Caches/com.apple.Safari"),
		filepath.Join(home, "Library/Logs"),
		filepath.Join(home, ".Trash"),
		filepath.Join(home, "Library/Application Support/Code/Cache"),
		filepath.Join(home, "Library/Application Support/Trae/Partitions"),
		filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker"),
		filepath.Join(home, "Library/Application Support/Doubao/gecko_cache"),
		"/var/log",
		"/var/db/diagnostics",
		"/private/var/folders/ab/cdefghijkl/C",
		"/Library/Logs/DiagnosticReports",
	}
	for _, p := range cases {
		if err := Check(p, model.ClearDir); err != nil {
			t.Errorf("expected Check(%q) to pass, got %v", p, err)
		}
	}
}

func TestCheckRejectsAppUserData(t *testing.T) {
	home, _ := os.UserHomeDir()
	cases := []string{
		filepath.Join(home, "Library/Application Support/Code/User"),
		filepath.Join(home, "Library/Application Support/Google/Chrome/Default/History"),
		filepath.Join(home, "Library/Application Support/Doubao/sandbox_runtime"),
	}
	for _, p := range cases {
		if err := Check(p, model.ClearDir); err == nil {
			t.Errorf("expected Check(%q) to be rejected", p)
		}
	}
}

func TestCheckTmpOnlyAllowsPrune(t *testing.T) {
	if err := Check("/private/tmp", model.ClearDir); err == nil {
		t.Fatal("expected clearing /private/tmp to be rejected")
	}
	if err := Check("/private/tmp", model.PruneFiles); err != nil {
		t.Fatalf("expected pruning /private/tmp to pass, got %v", err)
	}
}

func TestCheckRejectsRootItselfForRemove(t *testing.T) {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, "Library/Caches")
	if err := Check(root, model.RemoveDir); err == nil {
		t.Fatal("expected removing the whitelist root to be rejected")
	}
}

func TestCheckRejectsEscape(t *testing.T) {
	home, _ := os.UserHomeDir()
	escaped := filepath.Join(home, "Library/Caches", "..", "..", ".ssh")
	if err := Check(escaped, model.ClearDir); err == nil {
		t.Fatalf("expected %q to be rejected", escaped)
	}
}

func TestCheckRejectsSymlink(t *testing.T) {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Library/Caches")
	link := filepath.Join(dir, "osclean-test-link")

	_ = os.MkdirAll(dir, 0o755)
	_ = os.Remove(link)
	if err := os.Symlink("/etc", link); err != nil {
		t.Skip("cannot create symlink:", err)
	}
	defer os.Remove(link)

	if err := Check(link, model.ClearDir); err == nil {
		t.Fatal("expected symlink to be rejected")
	}
}
