package sysinfo

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func userHome() (string, error) { return os.UserHomeDir() }

// Disk 返回指定挂载点的总容量、已用容量与用户可用容量（字节）。
//
// APFS 会为系统卷保留一部分块，Blocks-Bfree 才是真实占用；
// 用 total-Bavail 会把保留区也算成已用，导致虚高约 30 GB。
func Disk(path string) (total, used, free uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, 0
	}
	bs := uint64(st.Bsize)
	return st.Blocks * bs, (st.Blocks - st.Bfree) * bs, st.Bavail * bs
}

// MacOSVersion 返回如 "27.0.1"。
func MacOSVersion() string {
	out, err := exec.Command("sw_vers", "-productVersion").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// Arch 返回 CPU 架构。
func Arch() string { return runtime.GOARCH }

// SIPStatus 返回 "enabled" / "disabled" / "unknown"。
func SIPStatus() string {
	out, err := exec.Command("csrutil", "status").Output()
	if err != nil {
		return "unknown"
	}
	s := strings.ToLower(string(out))
	if strings.Contains(s, "enabled") && !strings.Contains(s, "disabled") {
		return "enabled"
	}
	if strings.Contains(s, "disabled") {
		return "disabled"
	}
	return "unknown"
}

// SnapshotCount 返回本地 APFS 快照数量。
func SnapshotCount() int {
	out, err := exec.Command("tmutil", "listlocalsnapshots", "/").Output()
	if err != nil {
		return -1
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "com.apple.TimeMachine.") || strings.HasPrefix(line, "com.apple.os.update") {
			n++
		}
	}
	return n
}

// TimeMachineDestinations 返回已配置的备份目标数量。
func TimeMachineDestinations() int {
	out, err := exec.Command("tmutil", "destinationinfo").Output()
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "Name :") {
			n++
		}
	}
	return n
}

// ProcessCount 粗略统计进程数。
func ProcessCount() int {
	out, err := exec.Command("ps", "-axo", "pid=").Output()
	if err != nil {
		return -1
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if _, err := strconv.Atoi(strings.TrimSpace(line)); err == nil {
			n++
		}
	}
	return n
}

// FullDiskAccessHint 粗略判断当前进程是否可能缺少「完全磁盘访问权限」。
func FullDiskAccessHint() bool {
	home, err := userHome()
	if err != nil {
		return false
	}
	// 受 TCC 保护的目录：能列出内容说明大概率已授权
	paths := []string{
		home + "/Library/Mail",
		home + "/Library/Messages",
		home + "/Library/Safari",
	}
	for _, p := range paths {
		if _, err := exec.Command("/bin/ls", p).Output(); err == nil {
			return true
		}
	}
	return false
}
