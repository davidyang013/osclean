package clean_test

import (
	"testing"

	"osclean/internal/catalog"
	"osclean/internal/clean"
	"osclean/internal/model"
	"osclean/internal/scan"
)

// TestCatalogPathsAllowed 确保每个静态目标的具体路径都能通过安全白名单，
// 避免新增缓存目标后清理时被 Check 静默拒绝。
func TestCatalogPathsAllowed(t *testing.T) {
	for _, tg := range catalog.All() {
		if tg.ScanFn != nil {
			continue
		}
		switch tg.Action {
		case model.RunCommand, model.ReportOnly:
			continue
		}

		for _, p := range tg.Paths {
			if err := clean.Check(p, tg.Action); err != nil {
				t.Errorf("%s: %v", tg.ID, err)
			}
		}
		// 通配符只能校验当前能展开出来的路径。
		for _, p := range scan.Expand(tg) {
			if err := clean.Check(p, tg.Action); err != nil {
				t.Errorf("%s: %v", tg.ID, err)
			}
		}
	}
}
