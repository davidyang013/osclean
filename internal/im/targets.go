package im

import (
	"context"

	"osclean/internal/model"
)

// Targets 把每个应用的缓存 / 媒体 / 文件包装成标准的清理项目。
func Targets() []*model.Target {
	var out []*model.Target
	for _, a := range Apps() {
		app := a
		out = append(out, cacheTarget(app), mediaTarget(app), fileTarget(app))
	}
	return out
}

func scanCats(ctx context.Context, a *App, cats ...Category) (int64, int64, error) {
	rep, err := LoadReport(ctx, a)
	if err != nil {
		return 0, 0, err
	}
	var bytes, files int64
	for _, c := range cats {
		s := rep.Stat(c)
		bytes += s.Bytes
		files += s.Files
	}
	if bytes == 0 && rep.PermDenied {
		return 0, 0, ErrPermission
	}
	return bytes, files, nil
}

func cacheTarget(a *App) *model.Target {
	return &model.Target{
		ID:     a.Key + "-cache",
		Name:   a.Name + "缓存与日志",
		Desc:   "渲染缓存、HTTP 缓存、代码缓存与日志，删除后自动重建",
		Group:  model.GroupIM,
		Action: model.ClearDir,
		Risk:   model.Safe,
		Note:   "不包含聊天记录、图片和文件。",
		ScanFn: func(ctx context.Context) (int64, int64, error) {
			return scanCats(ctx, a, CatCache, CatLog)
		},
		CleanFn: func(ctx context.Context) error {
			return Clean(ctx, a, CatCache, CatLog)
		},
	}
}

func mediaTarget(a *App) *model.Target {
	return &model.Target{
		ID:     a.Key + "-media",
		Name:   a.Name + "图片/视频缓存",
		Desc:   "聊天中收到的图片、视频、语音与表情的本地缓存",
		Group:  model.GroupIM,
		Action: model.ClearDir,
		Risk:   model.Caution,
		Note:   "删除后可在应用内重新下载；超出服务器保留期的旧文件将无法恢复。",
		ScanFn: func(ctx context.Context) (int64, int64, error) {
			return scanCats(ctx, a, CatMedia)
		},
		CleanFn: func(ctx context.Context) error {
			return Clean(ctx, a, CatMedia)
		},
	}
}

func fileTarget(a *App) *model.Target {
	return &model.Target{
		ID:     a.Key + "-files",
		Name:   a.Name + "接收的文件",
		Desc:   "聊天中接收的文档、压缩包等文件",
		Group:  model.GroupIM,
		Action: model.ClearDir,
		Risk:   model.Dangerous,
		Note:   "本地可能是唯一副本，删除前请确认已在别处备份。",
		ScanFn: func(ctx context.Context) (int64, int64, error) {
			return scanCats(ctx, a, CatFile)
		},
		CleanFn: func(ctx context.Context) error {
			return Clean(ctx, a, CatFile)
		},
	}
}
