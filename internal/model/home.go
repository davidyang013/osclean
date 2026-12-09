package model

import (
	"os"
	"os/user"
)

// HomeDir 返回当前操作应使用的家目录。
//
// 用 sudo 运行时，os.UserHomeDir() 会变成 /var/root，
// 这里改为使用 SUDO_USER 的真实家目录，保证清理的仍然是用户的数据。
func HomeDir() string {
	if os.Geteuid() == 0 {
		if name := os.Getenv("SUDO_USER"); name != "" && name != "root" {
			if u, err := user.Lookup(name); err == nil && u.HomeDir != "" {
				return u.HomeDir
			}
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "/"
}

// RunningAsRoot 表示是通过 sudo 提权运行的。
func RunningAsRoot() bool { return os.Geteuid() == 0 }
