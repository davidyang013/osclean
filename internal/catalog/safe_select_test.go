package catalog

import (
	"testing"

	"osclean/internal/model"
)

// TestSafeSelectOnlySafe 确保「定时自动清理」只会拿到安全级目标：
// 不含谨慎 / 危险 / 仅统计 / OptIn 之外的个人数据目标。
func TestSafeSelectOnlySafe(t *testing.T) {
	all := SafeSelect(nil)
	if len(all) == 0 {
		t.Fatal("未配置白名单时应返回全部安全级目标")
	}
	for _, tg := range all {
		if tg.Risk != model.Safe {
			t.Errorf("安全白名单不应包含风险项 %s（%s）", tg.ID, tg.Risk)
		}
		if tg.Action == model.ReportOnly {
			t.Errorf("安全白名单不应包含仅统计项 %s", tg.ID)
		}
	}

	idSet := map[string]bool{}
	for _, tg := range all {
		idSet[tg.ID] = true
	}
	for _, id := range []string{
		"docker-prune",  // Dangerous + OptIn
		"ios-backup",    // Dangerous + OptIn
		"downloads-old", // Caution + OptIn
		"steam-games",   // Dangerous + OptIn + ReportOnly
		"swap",          // Dangerous + ReportOnly
		"spm-media",     // im Dangerous? 保持通用：验证危险项不出现
	} {
		if idSet[id] {
			t.Errorf("安全白名单不应包含危险项 %s", id)
		}
	}
}

func TestSafeSelectGroupWhitelist(t *testing.T) {
	logs := SafeSelect([]string{"logs"})
	if len(logs) == 0 {
		t.Fatal("logs 白名单下不应没有任何安全目标")
	}
	for _, tg := range logs {
		if tg.Group != model.GroupLogs {
			t.Errorf("白名单过滤后混入其他分组：%s（%s）", tg.ID, tg.Group)
		}
		if tg.Risk != model.Safe {
			t.Errorf("白名单过滤后混入非安全项：%s（%s）", tg.ID, tg.Risk)
		}
	}
	for _, id := range []string{"var-folders-temp", "private-tmp", "tm-snapshots"} {
		if containsID(logs, id) {
			t.Errorf("白名单应只含安全级：%s 不应出现在 logs 结果中", id)
		}
	}
}

func TestSafeSelectExplicitDangerExcluded(t *testing.T) {
	if got := SafeSelect([]string{"docker-prune"}); len(got) != 0 {
		t.Fatalf("危险级显式指定后不应进入自动清理，实际 %d 项", len(got))
	}
	if got := SafeSelect([]string{"user-logs", "docker-prune"}); len(got) != 1 {
		t.Fatalf("docker-prune 应被安全闸门排除，user-logs 应保留，实际 %d 项", len(got))
	}
}

func containsID(targets []*model.Target, id string) bool {
	for _, tg := range targets {
		if tg.ID == id {
			return true
		}
	}
	return false
}
