package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"osclean/internal/catalog"
	"osclean/internal/clean"
	"osclean/internal/dupes"
	"osclean/internal/history"
	"osclean/internal/im"
	"osclean/internal/model"
	"osclean/internal/scan"
	"osclean/internal/schedule"
	"osclean/internal/sysinfo"
	"osclean/internal/ui"
)

const version = "0.1.0"

func main() {
	ui.Init()
	args := os.Args[1:]
	if len(args) == 0 {
		cmdScan(nil)
		return
	}
	switch args[0] {
	case "scan", "s", "list":
		cmdScan(args[1:])
	case "clean", "c":
		cmdClean(args[1:])
	case "logs", "log":
		cmdLogs(args[1:])
	case "analyze", "a":
		cmdAnalyze(args[1:])
	case "dupes", "dup":
		cmdDupes(args[1:])
	case "wechat", "wx":
		cmdIM("wechat", args[1:])
	case "feishu", "lark":
		cmdIM("feishu", args[1:])
	case "im":
		cmdIM("", args[1:])
	case "doctor":
		cmdDoctor()
	case "schedule", "sched":
		cmdSchedule(args[1:])
	case "history", "hist":
		cmdHistory(args[1:])
	case "version", "--version", "-V":
		fmt.Printf("osclean %s\n", version)
	case "help", "-h", "--help":
		usage()
	default:
		cmdScan(args)
	}
}

// ───────────────────────────── scan ─────────────────────────────

func cmdScan(args []string) {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	group := fs.String("group", "", "只扫描指定分组，逗号分隔：logs,caches,dev,system,trash,media")
	all := fs.Bool("all", false, "包含需要显式启用的项目（Docker、iOS 备份、旧下载等）")
	asJSON := fs.Bool("json", false, "以 JSON 输出，便于脚本处理")
	stream := fs.Bool("stream", false, "与 --json 连用：逐条输出 NDJSON，桌面端用于实时进度")
	detail := fs.Bool("d", false, "显示每个具体路径的占用")
	fs.Usage = func() { usage() }
	fargs, pos := splitArgs(args)
	_ = fs.Parse(fargs)

	groups := splitCSV(*group)
	groups = append(groups, pos...)
	if len(groups) > 0 {
		validateGroups(groups)
	}

	targets := catalog.Select(groups, *all)
	if len(targets) == 0 {
		fail("没有匹配的项目，用 osclean scan --all 查看全部")
	}

	if *stream && *asJSON {
		streamScan(targets)
		return
	}

	results := doScan(targets)
	if *asJSON {
		printJSON(results)
		return
	}
	printResults(results, *detail)
	printSummary(results)
	printDisk()
}

// ───────────────────────────── clean ─────────────────────────────

func cmdClean(args []string) {
	start := time.Now()
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	apply := fs.Bool("apply", false, "真正执行清理（默认只演练）")
	dryRun := fs.Bool("dry-run", false, "只演练，不删除（默认行为）")
	yes := fs.Bool("y", false, "跳过确认")
	fs.BoolVar(yes, "yes", false, "跳过确认")
	all := fs.Bool("all", false, "包含「谨慎」级项目")
	danger := fs.Bool("dangerous", false, "包含「危险」级项目（会删除用户数据）")
	group := fs.String("group", "", "只处理指定分组")
	verbose := fs.Bool("v", false, "显示详细过程")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	fs.Usage = func() { usage() }
	fargs, pos := splitArgs(args)
	_ = fs.Parse(fargs)
	if *dryRun {
		*apply = false
	}

	groups := splitCSV(*group)
	groups = append(groups, pos...)
	if len(groups) > 0 {
		validateGroups(groups)
	}

	// --all 只抬高「风险等级」，不会自动把 OptIn 项目（iOS 备份、旧下载等）带进来；
	// 这些必须显式写 ID。
	targets := pickClean(groups, false, *all || *danger, *danger)
	if len(targets) == 0 {
		fail("没有匹配的项目")
	}

	results := doScan(targets)
	results = filterScanned(results)

	// JSON 模式：不输出人类可读的计划，便于脚本消费
	if *asJSON {
		if !*apply {
			printJSON(results)
			return
		}
		outs := clean.Run(context.Background(), results, clean.Options{Apply: true, Verbose: false, Force: true})
		printCleanJSON(outs)
		var freed int64
		for _, o := range outs {
			freed += o.Freed
		}
		recordCleanup("clean", groups, len(outs), freed, start, outcomeErrors(outs))
		// 后台 / 定时任务（launchd 触发，环境变量 OSCLEAN_SCHEDULED=1）时回写最近一次执行状态。
		if os.Getenv("OSCLEAN_SCHEDULED") == "1" {
			_ = schedule.UpdateLastRun(freed)
		}
		return
	}

	printPlan(results)

	var total int64
	var needSudo, hasDanger bool
	for _, r := range results {
		if r.Target.Action == model.ReportOnly {
			continue
		}
		total += r.Bytes
		if r.Target.Sudo {
			needSudo = true
		}
		if r.Target.Risk == model.Dangerous {
			hasDanger = true
		}
	}

	cleanable := 0
	for _, r := range results {
		if r.Target.Action != model.ReportOnly {
			cleanable++
		}
	}
	if cleanable == 0 {
		fmt.Println(ui.Dim("\n没有可清理的项目。"))
		return
	}

	fmt.Println()
	fmt.Printf("  %s %s\n", ui.Bold("预计释放"), ui.Bold(ui.Green(ui.FormatBytes(total))))
	if needSudo {
		fmt.Printf("  %s\n", ui.Dim("部分项目需要管理员权限，会提示输入密码。"))
	}

	if !*apply {
		fmt.Println()
		fmt.Println(ui.Yellow("演练模式：没有删除任何文件。"))
		fmt.Println(ui.Dim("确认无误后执行：同一条命令加 --apply"))
		fmt.Println(ui.Dim("  例如：osclean clean logs caches --apply"))
		return
	}

	if !*yes {
		if hasDanger {
			if !confirmDanger() {
				fmt.Println("已取消。")
				return
			}
		} else if !confirm("继续清理？[y/N] ") {
			fmt.Println("已取消。")
			return
		}
	}

	fmt.Println()
	outs := clean.Run(context.Background(), results, clean.Options{Apply: true, Verbose: *verbose, Force: true})

	var freed int64
	for _, o := range outs {
		name := o.Result.Target.Name
		switch {
		case o.Err != nil:
			fmt.Printf("  %s %s %s\n", ui.Red("✗"), ui.Pad(name, 28), ui.Red(o.Err.Error()))
		case o.Skip != "":
			fmt.Printf("  %s %s %s\n", ui.Dim("–"), ui.Pad(name, 28), ui.Dim(o.Skip))
		default:
			freed += o.Freed
			fmt.Printf("  %s %s %s\n", ui.Green("✓"), ui.Pad(name, 28), ui.Green("释放 "+ui.FormatBytes(o.Freed)))
			if *verbose && o.Output != "" {
				fmt.Println(ui.Dim(indent(o.Output, 6)))
			}
		}
	}

	fmt.Println()
	fmt.Printf("  %s %s\n", ui.Bold("本次释放"), ui.Bold(ui.Green(ui.FormatBytes(freed))))
	recordCleanup("clean", groups, len(outs), freed, start, outcomeErrors(outs))
	printDisk()
}

// ───────────────────────────── logs ─────────────────────────────

func cmdLogs(args []string) {
	start := time.Now()
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	apply := fs.Bool("apply", false, "执行清理")
	yes := fs.Bool("y", false, "跳过确认")
	fargs, _ := splitArgs(args)
	_ = fs.Parse(fargs)

	fmt.Println()
	fmt.Println(ui.Bold("系统日志专项"))
	fmt.Println(ui.Dim("macOS 的统一日志（unified log）由 logd 管理，写入 /var/db/diagnostics。"))
	fmt.Println(ui.Dim("它按滚动窗口保留，但高日志量的机器上常年占用数 GB，且「关于本机」里看不到。"))
	fmt.Println(ui.Dim("官方清理方式是 sudo log erase --all，本工具会优先使用它。"))

	targets := catalog.SelectIDs(
		"unified-log",
		"system-diagnostics",
		"var-log",
		"library-logs",
		"user-logs",
		"crash-reporter-system",
		"crash-reporter-user",
	)
	results := doScan(targets)
	printResults(results, true)
	printSummary(results)

	if !*apply {
		fmt.Println()
		fmt.Println(ui.Yellow("演练模式：没有删除任何文件。"))
		fmt.Println(ui.Dim("执行清理：osclean logs --apply"))
		return
	}
	if !*yes && !confirm("清理以上系统日志？[y/N] ") {
		fmt.Println("已取消。")
		return
	}
	outs := clean.Run(context.Background(), results, clean.Options{Apply: true, Force: true})
	var freed int64
	for _, o := range outs {
		if o.Err != nil {
			fmt.Printf("  %s %s %s\n", ui.Red("✗"), ui.Pad(o.Result.Target.Name, 24), ui.Red(o.Err.Error()))
			continue
		}
		if o.Skip != "" {
			continue
		}
		freed += o.Freed
		fmt.Printf("  %s %s %s\n", ui.Green("✓"), ui.Pad(o.Result.Target.Name, 24), ui.Green("释放 "+ui.FormatBytes(o.Freed)))
	}
	fmt.Println()
	fmt.Printf("  %s %s\n", ui.Bold("本次释放"), ui.Bold(ui.Green(ui.FormatBytes(freed))))
	recordCleanup("logs", []string{"logs"}, len(outs), freed, start, outcomeErrors(outs))
	printDisk()
}

// ───────────────────────────── analyze ─────────────────────────────

func cmdAnalyze(args []string) {
	fs := flag.NewFlagSet("analyze", flag.ExitOnError)
	top := fs.Int("top", 15, "显示前 N 项")
	files := fs.Bool("files", false, "同时列出最大的文件")
	minMB := fs.Int64("min", 200, "文件至少多大才列出（MB）")
	depth := fs.Int("depth", 1, "目录展开层数")
	asJSON := fs.Bool("json", false, "以 JSON 输出，便于桌面端使用")
	fargs, pos := splitArgs(args)
	_ = fs.Parse(fargs)

	root := ""
	if len(pos) > 0 {
		root = pos[0]
	}
	if root == "" {
		root = model.HomeDir()
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		fail(err.Error())
	}
	fi, err := os.Stat(abs)
	if err != nil {
		fail("无法访问 " + abs + "：" + err.Error())
	}
	if !fi.IsDir() {
		fail(abs + " 不是目录")
	}

	if !*asJSON {
		fmt.Println()
		fmt.Printf("%s %s\n", ui.Bold("分析"), ui.Bold(abs))
		fmt.Println(ui.Dim("正在统计目录占用…"))
	}

	entries, err := os.ReadDir(abs)
	if err != nil {
		fail(err.Error())
	}

	var targets []*model.Target
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), ".") && e.Name() != ".Trash" {
			continue
		}
		p := filepath.Join(abs, e.Name())
		targets = append(targets, scan.NewTarget(e.Name(), p))
		names = append(names, e.Name())
	}
	if len(targets) == 0 {
		fail("没有可分析的子目录")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	results := scan.Run(ctx, targets, scan.Options{Workers: 6})
	sort.Slice(results, func(i, j int) bool { return results[i].Bytes > results[j].Bytes })

	if *top > 0 && len(results) > *top {
		results = results[:*top]
	}
	var max, total int64
	for _, r := range results {
		if r.Bytes > max {
			max = r.Bytes
		}
		total += r.Bytes
	}

	if *asJSON {
		type dirEntry struct {
			Path  string `json:"path"`
			Name  string `json:"name"`
			Bytes int64  `json:"bytes"`
		}
		type fileEntry struct {
			Path  string `json:"path"`
			Name  string `json:"name"`
			Bytes int64  `json:"bytes"`
		}
		dirs := make([]dirEntry, 0, len(results))
		for _, r := range results {
			dirs = append(dirs, dirEntry{
				Path:  r.Target.Paths[0],
				Name:  filepath.Base(r.Target.Paths[0]),
				Bytes: r.Bytes,
			})
		}
		filesOut := []fileEntry{}
		if *files {
			minSize := *minMB * 1024 * 1024
			for _, f := range scan.LargestFiles(ctx, abs, *top, minSize) {
				filesOut = append(filesOut, fileEntry{Path: f.Path, Name: filepath.Base(f.Path), Bytes: f.Bytes})
			}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"root":    abs,
			"total":   total,
			"dirs":    dirs,
			"files":   filesOut,
			"version": version,
		})
		return
	}

	fmt.Println()
	for _, r := range results {
		name := filepath.Base(r.Target.Paths[0])
		fmt.Printf("  %s  %s  %s\n",
			ui.PadLeft(ui.FormatBytesShort(r.Bytes), 9),
			ui.Blue(ui.Bar(r.Bytes, max, 24)),
			name)
	}
	fmt.Println()
	fmt.Printf("  %s %s（%d 个目录）\n", ui.Bold("合计"), ui.Bold(ui.FormatBytes(total)), len(results))

	if *depth > 1 {
		fmt.Println()
		fmt.Println(ui.Dim("提示：加 depth 参数可递归分析，当前版本只展示第一层。"))
	}

	if *files {
		fmt.Println()
		fmt.Println(ui.Bold("最大的文件"))
		minSize := *minMB * 1024 * 1024
		list := scan.LargestFiles(ctx, abs, *top, minSize)
		if len(list) == 0 {
			fmt.Println(ui.Dim("  没有超过阈值的文件"))
		}
		for _, f := range list {
			rel := strings.TrimPrefix(f.Path, abs+string(os.PathSeparator))
			fmt.Printf("  %s  %s\n", ui.PadLeft(ui.FormatBytesShort(f.Bytes), 9), rel)
		}
	}
}

// ───────────────────────────── doctor ─────────────────────────────

func cmdDoctor() {
	fmt.Println()
	fmt.Println(ui.Bold("osclean doctor"))
	fmt.Println(ui.Rule(56))

	line := func(k, v string) { fmt.Printf("  %s %s\n", ui.Pad(k, 22), v) }

	line("macOS", sysinfo.MacOSVersion())
	line("架构", sysinfo.Arch())
	line("运行身份", fmt.Sprintf("uid=%d root=%v", os.Geteuid(), os.Geteuid() == 0))
	if model.RunningAsRoot() {
		line("家目录", model.HomeDir()+"（来自 SUDO_USER）")
	}

	total, used, free := sysinfo.Disk("/")
	if total > 0 {
		line("磁盘总量", ui.FormatBytes(int64(total)))
		line("已用", fmt.Sprintf("%s (%.0f%%)", ui.FormatBytes(int64(used)), float64(used)/float64(total)*100))
		line("可用", ui.Green(ui.FormatBytes(int64(free))))
	}

	line("SIP", sysinfo.SIPStatus())
	if clean.HasSudo() {
		line("sudo", ui.Green("可用（已缓存或免密）"))
	} else {
		line("sudo", ui.Yellow("需要密码（清理系统日志时会提示）"))
	}
	if sysinfo.FullDiskAccessHint() {
		line("完全磁盘访问", ui.Green("已授权"))
	} else {
		line("完全磁盘访问", ui.Yellow("未确认（建议在系统设置中授权终端）"))
	}

	n := sysinfo.SnapshotCount()
	if n >= 0 {
		if n > 0 {
			line("本地快照", fmt.Sprintf("%d 个（可用 tm-snapshots 清理）", n))
		} else {
			line("本地快照", "0 个")
		}
	}
	line("Time Machine", fmt.Sprintf("%d 个备份目标", sysinfo.TimeMachineDestinations()))
	line("进程数", fmt.Sprintf("%d", sysinfo.ProcessCount()))

	for _, a := range im.Apps() {
		rep, _ := im.LoadReport(context.Background(), a)
		switch {
		case rep.PermDenied:
			line(a.Name+" 数据目录", ui.Red("无权限（需要完全磁盘访问）"))
		default:
			line(a.Name+" 数据目录", ui.Green("可读 · "+ui.FormatBytes(rep.Total)))
		}
	}

	fmt.Println()
	fmt.Println(ui.Dim("提示：系统日志清理需要 sudo；若扫描结果异常偏小，请给终端开启「完全磁盘访问」。"))
}

// ───────────────────────────── schedule ─────────────────────────────

// cmdSchedule 是「每日定时清理」的子命令：
//
//	osclean schedule install [--time 03:30] [--groups logs,caches]
//	osclean schedule uninstall
//	osclean schedule status [--json]
//	osclean schedule run
func cmdSchedule(args []string) {
	fs := flag.NewFlagSet("schedule", flag.ExitOnError)
	timeF := fs.String("time", "", "每天执行时间，格式 HH:MM（默认 03:30）")
	groupsF := fs.String("groups", "", "清理类别白名单，逗号分隔，如 logs,caches；空表示全部安全类别")
	asJSON := fs.Bool("json", false, "以 JSON 输出状态")
	fs.Usage = func() { usage() }
	fargs, pos := splitArgs(args)
	_ = fs.Parse(fargs)

	sub := "status"
	if len(pos) > 0 {
		sub = pos[0]
		pos = pos[1:]
	}
	switch strings.TrimSpace(sub) {
	case "install":
		cmdScheduleInstall(*timeF, *groupsF)
	case "uninstall":
		cmdScheduleUninstall()
	case "status":
		cmdScheduleStatus(*asJSON)
	case "run":
		cmdScheduleRun()
	case "help", "-h", "--help":
		usage()
	default:
		fail("未知的 schedule 子命令：" + sub)
	}
}

func cmdScheduleInstall(timeF string, groupsF string) {
	cfg, err := schedule.Load()
	if err != nil {
		fail("读取 schedule 配置失败：" + err.Error())
	}
	if timeF != "" {
		cfg.Time = schedule.NormalizeTime(timeF)
	}
	if groupsF != "" {
		cfg.Groups = schedule.NormalizeGroups(splitCSV(groupsF))
	}
	cfg.Enabled = true
	if err := schedule.Save(cfg); err != nil {
		fail("写入 schedule 配置失败：" + err.Error())
	}

	programPath, err := os.Executable()
	if err != nil {
		fail("无法定位当前可执行文件：" + err.Error())
	}
	if resolved, err := filepath.EvalSymlinks(programPath); err == nil {
		programPath = resolved
	}
	if abs, err := filepath.Abs(programPath); err == nil {
		programPath = abs
	}
	if err := schedule.Install(*cfg, programPath); err != nil {
		fail("安装定时任务失败：" + err.Error() + "；可执行文件：" + programPath)
	}

	st, err := schedule.GetStatus()
	if err != nil {
		fail("读取 schedule 状态失败：" + err.Error())
	}
	fmt.Println(ui.Bold("已安装每日定时清理"))
	fmt.Printf("  %s %s\n", ui.Dim("触发时间"), ui.Bold(cfg.Time))
	if len(cfg.Groups) > 0 {
		fmt.Printf("  %s %s\n", ui.Dim("清理类别白名单"), ui.Bold(strings.Join(cfg.Groups, ",")))
	} else {
		fmt.Printf("  %s %s\n", ui.Dim("清理类别白名单"), ui.Bold("全部安全级"))
	}
	fmt.Printf("  %s %s\n", ui.Dim("日志"), ui.Dim(schedule.LogPath()))
	fmt.Printf("  %s %s\n", ui.Dim("下次执行"), ui.Dim(st.NextRunAt))
}

func cmdScheduleUninstall() {
	if _, err := os.Stat(schedule.PlistPath()); err == nil {
		if err := schedule.Uninstall(); err != nil {
			fail("卸载定时任务失败：" + err.Error())
		}
	}
	cfg, err := schedule.Load()
	if err != nil {
		fail("读取 schedule 配置失败：" + err.Error())
	}
	cfg.Enabled = false
	if err := schedule.Save(cfg); err != nil {
		fail("写入 schedule 配置失败：" + err.Error())
	}
	fmt.Println(ui.Bold("已卸载每日定时清理"))
}

func cmdScheduleStatus(asJSON bool) {
	st, err := schedule.GetStatus()
	if err != nil {
		fail("读取 schedule 状态失败：" + err.Error())
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(st)
		return
	}
	fmt.Println(ui.Bold("osclean schedule 状态"))
	fmt.Println(ui.Rule(56))
	line := func(k, v string) { fmt.Printf("  %s %s\n", ui.Pad(k, 12), v) }
	line("状态", st.State)
	if st.Stale {
		line("路径", ui.Yellow("已失效（App 可能已移动），请重新安装"))
	}
	line("启用", strconv.FormatBool(st.Enabled))
	line("触发时间", st.Time)
	if len(st.Groups) > 0 {
		line("白名单", strings.Join(st.Groups, ","))
	} else {
		line("白名单", "全部安全级")
	}
	line("安装", ui.Dim(st.PlistPath))
	line("日志", ui.Dim(st.LogPath))
	if st.LastRunAt != "" {
		line("上次执行", st.LastRunAt)
	} else {
		line("上次执行", ui.Dim("从未执行"))
	}
	line("上次释放", ui.FormatBytes(st.LastFreed))
	if st.NextRunAt != "" {
		line("下次执行", st.NextRunAt)
	}
}

func cmdScheduleRun() {
	cfg, err := schedule.Load()
	if err != nil {
		fail("读取 schedule 配置失败：" + err.Error())
	}
	if !cfg.Enabled {
		fail("定时清理未启用，请先执行：osclean schedule install")
	}

	args := []string{"clean", "--apply", "-y", "--json"}
	if len(cfg.Groups) > 0 {
		args = append(args, "--group", strings.Join(cfg.Groups, ","))
	}
	exe, err := os.Executable()
	if err != nil {
		fail("无法定位当前可执行文件：" + err.Error())
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "OSCLEAN_SCHEDULED=1")
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	runErr := cmd.Run()
	if runErr != nil {
		_ = schedule.AppendLog(fmt.Sprintf("定时清理执行失败（%v）：%s", runErr, strings.TrimSpace(stderrBuf.String())))
		fail("定时清理执行失败：" + runErr.Error())
	}

	var outcomes []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Freed int64  `json:"freed"`
		Error string `json:"error"`
		Skip  string `json:"skip"`
	}
	if err := json.Unmarshal(stdoutBuf.Bytes(), &outcomes); err != nil {
		_ = schedule.AppendLog(fmt.Sprintf("定时清理输出解析失败：%v；输出：%s", err, strings.TrimSpace(stdoutBuf.String())))
		fail("定时清理输出解析失败：" + err.Error())
	}

	var freed int64
	lines := make([]string, 0, len(outcomes))
	for _, o := range outcomes {
		switch {
		case o.Error != "":
			lines = append(lines, fmt.Sprintf("%s %s", ui.Red("✗"), o.Name+" "+o.Error))
		case o.Skip != "":
			lines = append(lines, fmt.Sprintf("%s %s", ui.Dim("–"), o.Name+" "+o.Skip))
		default:
			freed += o.Freed
			lines = append(lines, fmt.Sprintf("%s %s", ui.Green("✓"), o.Name+" 释放 "+ui.FormatBytes(o.Freed)))
		}
	}
	if len(lines) == 0 {
		lines = append(lines, ui.Dim("– 没有可清理的项目"))
	}
	if err := schedule.AppendLog(fmt.Sprintf("定时清理完成：释放 %s", ui.FormatBytes(freed)) + "\n" + strings.Join(lines, "\n")); err != nil {
		fmt.Println(ui.Yellow("警告：写入清理日志失败：") + err.Error())
	}
	fmt.Println()
	fmt.Printf("  %s %s\n", ui.Bold("本次释放"), ui.Bold(ui.Green(ui.FormatBytes(freed))))
	for _, l := range lines {
		fmt.Println("  " + l)
	}
}

// ───────────────────────────── 微信 / 飞书 ─────────────────────────────

func cmdIM(key string, args []string) {
	start := time.Now()
	fs := flag.NewFlagSet("im", flag.ExitOnError)
	cleanCache := fs.Bool("clean-cache", false, "清理缓存与日志（安全）")
	cleanMedia := fs.Bool("clean-media", false, "清理图片/视频/表情缓存（谨慎）")
	cleanFiles := fs.Bool("clean-files", false, "清理接收的文件（危险）")
	all := fs.Bool("all", false, "清理缓存 + 媒体缓存")
	explore := fs.Bool("explore", false, "列出最大的子目录，便于定位")
	cleanPath := fs.String("clean-path", "", "清理数据目录内的指定相对路径")
	yes := fs.Bool("y", false, "跳过确认")
	force := fs.Bool("force", false, "应用运行时也强制清理")
	depth := fs.Int("depth", 3, "explore 的目录深度")
	top := fs.Int("top", 20, "explore / 重复组的显示条数")
	dupReport := fs.Bool("dupes", false, "查找内容重复的文件")
	doDedupe := fs.Bool("dedupe", false, "把重复文件替换为硬链接（保留所有路径）")
	cleanHD := fs.Bool("clean-hd", false, "删除可重建的高清副本 _h.dat")
	cleanThumbs := fs.Bool("clean-thumbs", false, "删除可重建的缩略图 _t.dat")
	cleanRaw := fs.Bool("clean-raw", false, "删除有转码版的视频原始档 _raw.mp4")
	minSize := fs.String("min-size", "64K", "重复检测的最小文件大小")
	keep := fs.String("keep", "earliest", "重复时保留哪个：earliest|newest|shortest")
	asJSON := fs.Bool("json", false, "以 JSON 输出报告，便于桌面端使用")
	withDerived := fs.Bool("derived", false, "JSON 模式下附带「一份内容存多份」的机制拆解（较慢）")
	fargs, _ := splitArgs(args)
	_ = fs.Parse(fargs)
	im.Force = *force

	var apps []*im.App
	switch {
	case key == "":
		apps = im.Apps()
	case im.Find(key) != nil:
		apps = []*im.App{im.Find(key)}
	}
	if len(apps) == 0 {
		fail("没有检测到微信或飞书的数据目录")
	}

	if *asJSON {
		printIMJSON(apps, *withDerived)
		return
	}

	doClean := *cleanCache || *cleanMedia || *cleanFiles || *all || *cleanPath != ""
	if doClean && key == "" {
		fail("请指定要清理的应用：osclean wechat 或 osclean feishu")
	}

	for _, a := range apps {
		rep, _ := im.LoadReport(context.Background(), a)
		printIMReport(a, rep)

		if *explore && !rep.PermDenied {
			fmt.Println()
			fmt.Println(ui.Bold("最大的子目录"))
			list := im.Explore(context.Background(), a, *depth, *top)
			var max int64
			for _, d := range list {
				if d.Bytes > max {
					max = d.Bytes
				}
			}
			for _, d := range list {
				fmt.Printf("  %s  %s  %s\n",
					ui.PadLeft(ui.FormatBytesShort(d.Bytes), 9),
					ui.Blue(ui.Bar(d.Bytes, max, 18)),
					shortPath(d.Path))
			}
			fmt.Println(ui.Dim("  提示：确认目录内容后，可用 --clean-path <相对路径> 精确清理。"))
		}

		// ── 重复文件分析 ──
		if *dupReport || *doDedupe {
			ms, perr := parseSize(*minSize)
			if perr != nil {
				fail("--min-size 格式错误：" + perr.Error())
			}
			drep := dupes.Scan(context.Background(), a.Roots, dupes.Options{
				MinSize: ms,
				Skip:    dupes.SkipDatabase,
			})
			printDupesReport(drep, *top)
			printDerived(im.Analyze(context.Background(), a))

			if *doDedupe {
				if drep.Wasted == 0 {
					fmt.Println(ui.Dim("\n没有需要回收的重复文件。"))
				} else if running, proc := a.Running(); running && !*force {
					fmt.Println()
					fmt.Println(ui.Yellow(fmt.Sprintf("%s 正在运行（%s），建议退出后再回收（或加 --force）", a.Name, proc)))
				} else if *yes || confirm(fmt.Sprintf("把这 %d 组重复文件替换为硬链接，回收约 %s？所有路径都会保留。 [y/N] ",
					len(drep.Groups), ui.FormatBytes(drep.Wasted))) {
					res := dupes.Dedupe(context.Background(), drep, dupes.DedupeOptions{Keep: *keep})
					fmt.Println()
					fmt.Printf("  %s 硬链接 %s 个文件，回收 %s\n",
						ui.Green("✓"), ui.Bold(formatCount(res.Linked)), ui.Bold(ui.Green(ui.FormatBytes(res.Freed))))
					if res.Skipped > 0 {
						fmt.Println(ui.Dim(fmt.Sprintf("  跳过 %d 个（已是硬链接、数据库或跨卷）", res.Skipped)))
					}
					for i, e := range res.Errors {
						if i >= 5 {
							fmt.Println(ui.Dim(fmt.Sprintf("  … 还有 %d 个错误", len(res.Errors)-5)))
							break
						}
						fmt.Printf("  %s %s\n", ui.Red("✗"), e)
					}
					recordCleanup("dedupe", []string{key}, res.Linked, res.Freed, start, strings.Join(res.Errors, "；"))
				} else {
					fmt.Println("已取消。")
				}
			}
		}

		// ── 机制性冗余副本 ──
		var kinds []im.DerivedKind
		if *cleanThumbs {
			kinds = append(kinds, im.KindThumb)
		}
		if *cleanHD {
			kinds = append(kinds, im.KindHD)
		}
		if *cleanRaw {
			kinds = append(kinds, im.KindRaw)
		}
		if len(kinds) > 0 {
			var labels []string
			for _, k := range kinds {
				labels = append(labels, im.DerivedLabel(k))
			}
			d := im.Analyze(context.Background(), a)
			est := int64(0)
			for _, k := range kinds {
				switch k {
				case im.KindThumb:
					est += d.SafeThumbBytes
				case im.KindHD:
					est += d.SafeHDBytes
				case im.KindRaw:
					est += d.SafeRawBytes
				}
			}
			if *cleanRaw && !*yes {
				fmt.Println(ui.Yellow("\n注意：删除视频原始档会永久失去原始画质，只能保留转码版。"))
			}
			if !*yes && !confirm(fmt.Sprintf("删除%s（约 %s）？ [y/N] ", strings.Join(labels, " + "), ui.FormatBytes(est))) {
				fmt.Println("已取消。")
			} else {
				freed, err := im.CleanDerived(context.Background(), a, kinds...)
				if err != nil {
					fmt.Printf("  %s %s\n", ui.Red("✗"), ui.Red(err.Error()))
				} else {
					fmt.Printf("\n  %s 删除%s，回收 %s\n", ui.Green("✓"),
						strings.Join(labels, " + "), ui.Bold(ui.Green(ui.FormatBytes(freed))))
				}
				errText := ""
				if err != nil {
					errText = err.Error()
				}
				recordCleanup("im", []string{key}, len(kinds), freed, start, errText)
			}
		}

		if !doClean {
			continue
		}

		if rep.PermDenied {
			// 具体原因已在报告中打印
			continue
		}

		var cats []im.Category
		if *cleanCache || *all {
			cats = append(cats, im.CatCache, im.CatLog)
		}
		if *cleanMedia || *all {
			cats = append(cats, im.CatMedia)
		}
		if *cleanFiles {
			cats = append(cats, im.CatFile)
		}

		before := rep.Bytes(cats...)
		if *cleanPath == "" && before == 0 && len(cats) > 0 {
			fmt.Println(ui.Dim("\n没有可清理的内容。"))
			continue
		}

		if !*yes {
			if *cleanFiles {
				if !confirmDanger() {
					fmt.Println("已取消。")
					continue
				}
			} else if !confirm(fmt.Sprintf("清理 %s 的 %s？[y/N] ", a.Name, catsLabel(cats))) {
				fmt.Println("已取消。")
				continue
			}
		}

		var err error
		if *cleanPath != "" {
			err = im.CleanPath(context.Background(), a, *cleanPath)
		} else {
			err = im.Clean(context.Background(), a, cats...)
		}
		if err != nil {
			fmt.Printf("  %s %s\n", ui.Red("✗"), ui.Red(err.Error()))
			recordCleanup("im", []string{key}, len(cats), 0, start, err.Error())
			continue
		}

		newRep, _ := im.LoadReport(context.Background(), a)
		freed := before - newRep.Bytes(cats...)
		if freed < 0 {
			freed = 0
		}
		fmt.Println()
		fmt.Printf("  %s %s\n", ui.Green("✓ 已释放"), ui.Bold(ui.Green(ui.FormatBytes(freed))))
		fmt.Println(ui.Dim("  应用下次启动会自动重建缓存。"))
		recordCleanup("im", []string{key}, len(cats), freed, start, "")
	}
}

func catsLabel(cats []im.Category) string {
	seen := map[im.Category]bool{}
	var parts []string
	for _, c := range cats {
		if seen[c] {
			continue
		}
		seen[c] = true
		parts = append(parts, c.Label())
	}
	return strings.Join(parts, " + ")
}

// printIMJSON 输出微信 / 飞书的磁盘占用报告，桌面端直接消费。
func printIMJSON(apps []*im.App, withDerived bool) {
	type dirJSON struct {
		Path  string `json:"path"`
		Bytes int64  `json:"bytes"`
		Files int64  `json:"files"`
	}
	type catJSON struct {
		Key   string    `json:"key"`
		Label string    `json:"label"`
		Risk  string    `json:"risk"`
		Bytes int64     `json:"bytes"`
		Files int64     `json:"files"`
		Dirs  []dirJSON `json:"dirs"`
	}
	type derivedJSON struct {
		ThumbBytes     int64 `json:"thumbBytes"`
		ThumbFiles     int64 `json:"thumbFiles"`
		SafeThumbBytes int64 `json:"safeThumbBytes"`
		SafeThumbFiles int64 `json:"safeThumbFiles"`
		HDBytes        int64 `json:"hdBytes"`
		HDFiles        int64 `json:"hdFiles"`
		SafeHDBytes    int64 `json:"safeHDBytes"`
		SafeHDFiles    int64 `json:"safeHDFiles"`
		RawBytes       int64 `json:"rawBytes"`
		RawFiles       int64 `json:"rawFiles"`
		SafeRawBytes   int64 `json:"safeRawBytes"`
		SafeRawFiles   int64 `json:"safeRawFiles"`
		OrigBytes      int64 `json:"origBytes"`
		OrigFiles      int64 `json:"origFiles"`
	}
	type appJSON struct {
		Key              string       `json:"key"`
		Name             string       `json:"name"`
		Roots            []string     `json:"roots"`
		Running          bool         `json:"running"`
		Process          string       `json:"process,omitempty"`
		PermissionDenied bool         `json:"permissionDenied"`
		Total            int64        `json:"total"`
		Files            int64        `json:"files"`
		DB               int64        `json:"db"`
		Other            int64        `json:"other"`
		Categories       []catJSON    `json:"categories"`
		Derived          *derivedJSON `json:"derived,omitempty"`
	}

	out := make([]appJSON, 0, len(apps))
	for _, a := range apps {
		rep, _ := im.LoadReport(context.Background(), a)
		running, proc := a.Running()
		item := appJSON{
			Key:              a.Key,
			Name:             a.Name,
			Roots:            a.Roots,
			Running:          running,
			Process:          proc,
			PermissionDenied: rep.PermDenied,
			Total:            rep.Total,
			Files:            rep.Files,
			DB:               rep.DB,
			Other:            rep.Other,
			Categories:       make([]catJSON, 0, 4),
		}
		for _, c := range []im.Category{im.CatCache, im.CatLog, im.CatMedia, im.CatFile} {
			st := rep.Stat(c)
			cj := catJSON{
				Key:   string(c),
				Label: c.Label(),
				Risk:  c.Risk().String(),
				Bytes: st.Bytes,
				Files: st.Files,
				Dirs:  make([]dirJSON, 0, len(st.Dirs)),
			}
			for _, d := range st.Dirs {
				cj.Dirs = append(cj.Dirs, dirJSON{Path: d.Path, Bytes: d.Bytes, Files: d.Files})
			}
			item.Categories = append(item.Categories, cj)
		}
		if withDerived {
			d := im.Analyze(context.Background(), a)
			item.Derived = &derivedJSON{
				ThumbBytes: d.ThumbBytes, ThumbFiles: d.ThumbFiles,
				SafeThumbBytes: d.SafeThumbBytes, SafeThumbFiles: d.SafeThumbFiles,
				HDBytes: d.HDBytes, HDFiles: d.HDFiles,
				SafeHDBytes: d.SafeHDBytes, SafeHDFiles: d.SafeHDFiles,
				RawBytes: d.RawBytes, RawFiles: d.RawFiles,
				SafeRawBytes: d.SafeRawBytes, SafeRawFiles: d.SafeRawFiles,
				OrigBytes: d.OrigBytes, OrigFiles: d.OrigFiles,
			}
		}
		out = append(out, item)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{"version": version, "apps": out})
}

func printIMReport(a *im.App, rep *im.Report) {
	running, proc := a.Running()
	status := ui.Green("未运行")
	if running {
		status = ui.Yellow("运行中（" + proc + "），建议先退出")
	}

	fmt.Println()
	fmt.Printf("%s  %s\n", ui.Bold(a.Name), status)
	for _, root := range a.Roots {
		fmt.Printf("  %s %s\n", ui.Dim("数据目录"), shortPath(root))
	}

	if rep.PermDenied {
		fmt.Println()
		fmt.Println(ui.Red("无法读取数据目录：") + im.ErrPermission.Error())
		return
	}

	fmt.Println()
	row := func(label string, b int64, risk model.Risk) {
		mark := badge(risk)
		fmt.Printf("  %s %s %s\n", mark, ui.Pad(label, 22), ui.PadLeft(ui.FormatBytes(b), 10))
	}

	row("缓存", rep.Stat(im.CatCache).Bytes, model.Safe)
	row("日志", rep.Stat(im.CatLog).Bytes, model.Safe)
	row("图片 / 视频 / 表情", rep.Stat(im.CatMedia).Bytes, model.Caution)
	row("接收的文件", rep.Stat(im.CatFile).Bytes, model.Dangerous)

	fmt.Println("  " + ui.Rule(44))
	fmt.Printf("  %s %s %s\n", ui.Dim("·"), ui.Pad("聊天记录 / 数据库（受保护）", 22), ui.PadLeft(ui.FormatBytes(rep.DB), 10))
	fmt.Printf("  %s %s %s\n", ui.Dim("·"), ui.Pad("其他", 22), ui.PadLeft(ui.FormatBytes(rep.Other), 10))
	fmt.Println("  " + ui.Rule(44))
	fmt.Printf("  %s %s %s\n", ui.Bold(" "), ui.Bold(ui.Pad("合计", 22)), ui.Bold(ui.PadLeft(ui.FormatBytes(rep.Total), 10)))

	fmt.Println()
	fmt.Println(ui.Dim("  osclean " + a.Key + " --clean-cache          # 安全，只删缓存/日志"))
	fmt.Println(ui.Dim("  osclean " + a.Key + " --all                  # 再加图片/视频缓存"))
	fmt.Println(ui.Dim("  osclean " + a.Key + " --explore              # 看清 20GB 到底在哪"))
}

// ───────────────────────────── 重复文件 ─────────────────────────────

func cmdDupes(args []string) {
	start := time.Now()
	fs := flag.NewFlagSet("dupes", flag.ExitOnError)
	minSize := fs.String("min-size", "64K", "最小文件大小，小于该值不比对")
	top := fs.Int("top", 10, "显示前 N 组")
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	doDedupe := fs.Bool("dedupe", false, "把重复文件替换为硬链接")
	keep := fs.String("keep", "earliest", "保留哪个：earliest|newest|shortest")
	yes := fs.Bool("y", false, "跳过确认")

	fargs, paths := splitArgs(args)
	_ = fs.Parse(fargs)
	if len(paths) == 0 {
		paths = []string{"."}
	}
	for i := range paths {
		paths[i] = expandPath(paths[i])
	}

	ms, err := parseSize(*minSize)
	if err != nil {
		fail("--min-size 格式错误：" + err.Error())
	}

	rep := dupes.Scan(context.Background(), paths, dupes.Options{
		MinSize: ms,
		Skip:    dupes.SkipDatabase,
	})

	if *asJSON {
		out, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(out))
		return
	}

	for _, p := range paths {
		fmt.Println(ui.Dim("  " + shortPath(p)))
	}
	printDupesReport(rep, *top)

	if !*doDedupe {
		if rep.Wasted > 0 {
			fmt.Println()
			fmt.Println(ui.Dim("  回收：osclean dupes <路径> --dedupe    # 替换为硬链接，所有路径都保留"))
		}
		return
	}
	if rep.Wasted == 0 {
		fmt.Println(ui.Dim("\n没有需要回收的重复文件。"))
		return
	}
	if !*yes && !confirm(fmt.Sprintf("把这 %d 组重复文件替换为硬链接，回收约 %s？所有路径都会保留。 [y/N] ",
		len(rep.Groups), ui.FormatBytes(rep.Wasted))) {
		fmt.Println("已取消。")
		return
	}

	res := dupes.Dedupe(context.Background(), rep, dupes.DedupeOptions{Keep: *keep})
	fmt.Println()
	fmt.Printf("  %s 硬链接 %s 个文件，回收 %s\n",
		ui.Green("✓"), ui.Bold(formatCount(res.Linked)), ui.Bold(ui.Green(ui.FormatBytes(res.Freed))))
	if res.Skipped > 0 {
		fmt.Println(ui.Dim(fmt.Sprintf("  跳过 %d 个（已是硬链接、数据库或跨卷）", res.Skipped)))
	}
	for i, e := range res.Errors {
		if i >= 5 {
			fmt.Println(ui.Dim(fmt.Sprintf("  … 还有 %d 个错误", len(res.Errors)-5)))
			break
		}
		fmt.Printf("  %s %s\n", ui.Red("✗"), e)
	}
	recordCleanup("dedupe", nil, res.Linked, res.Freed, start, strings.Join(res.Errors, "；"))
}

func printDupesReport(rep *dupes.Report, top int) {
	fmt.Println()
	fmt.Println(ui.Bold("重复文件分析"))
	if rep.Files == 0 {
		fmt.Println(ui.Dim("  没有找到可比较的文件。"))
		return
	}
	fmt.Printf("  %-6s %s 个候选文件 / %s · 用时 %s\n",
		ui.Dim("扫描"), formatCount(rep.Files), ui.FormatBytes(rep.Bytes), rep.Elapsed.Round(time.Millisecond))

	if len(rep.Groups) == 0 {
		fmt.Printf("  %s 没有发现内容重复的文件\n", ui.Green("✓"))
	} else {
		fmt.Printf("  %-6s %s 组  %s\n",
			ui.Dim("重复"), ui.Bold(formatCount(len(rep.Groups))),
			ui.Yellow("可回收 "+ui.FormatBytes(rep.Wasted)))
	}
	if rep.Hardlinked > 0 {
		fmt.Println(ui.Dim("  已硬链接 " + ui.FormatBytes(rep.Hardlinked) + "，共享同一份数据，不重复计算"))
	}

	if top <= 0 || len(rep.Groups) == 0 {
		return
	}
	fmt.Println()
	fmt.Println(ui.Bold("  最大的重复组"))
	for i, g := range rep.Groups {
		if i >= top {
			break
		}
		fmt.Printf("    %s  %s\n",
			ui.PadLeft(ui.FormatBytes(g.Wasted), 9),
			ui.Dim(fmt.Sprintf("%d 份 × %s", len(g.Files), ui.FormatBytes(g.Size))))
		limit := 3
		for j, f := range g.Files {
			if j >= limit {
				break
			}
			fmt.Printf("      %s\n", shortPath(f.Path))
		}
		if len(g.Files) > limit {
			fmt.Printf("      %s\n", ui.Dim(fmt.Sprintf("… 还有 %d 份", len(g.Files)-limit)))
		}
	}
}

// printDerived 展示微信「一份内容存多份」的机制占用。
func printDerived(d *im.Derived) {
	if d == nil || (d.ThumbFiles == 0 && d.HDFiles == 0 && d.RawFiles == 0) {
		return
	}
	fmt.Println()
	fmt.Println(ui.Bold("微信的存储机制"))
	row := func(mark, label string, files, bytes int64, hint string) {
		fmt.Printf("  %s %s %s  %s\n",
			mark, ui.Pad(label, 18), ui.PadLeft(ui.FormatBytes(bytes), 9), ui.Dim(hint))
	}
	row(ui.Green("✓"), "缓存 cache/", d.CacheFiles, d.CacheBytes, "可重建")
	row(ui.Dim("·"), "原图 .dat", d.OrigFiles, d.OrigBytes, "聊天记录依赖，保留")
	row(ui.Yellow("!"), "缩略图 _t.dat", d.ThumbFiles, d.ThumbBytes,
		fmt.Sprintf("%s 个有原图，可删 %s", formatCount(int(d.SafeThumbFiles)), ui.FormatBytes(d.SafeThumbBytes)))
	row(ui.Yellow("!"), "高清 _h.dat", d.HDFiles, d.HDBytes,
		fmt.Sprintf("%s 个有原图，可删 %s", formatCount(int(d.SafeHDFiles)), ui.FormatBytes(d.SafeHDBytes)))
	row(ui.Red("!"), "视频原始档 _raw.mp4", d.RawFiles, d.RawBytes,
		fmt.Sprintf("%s 个有转码版，可删 %s", formatCount(int(d.SafeRawFiles)), ui.FormatBytes(d.SafeRawBytes)))
}

func parseSize(s string) (int64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	t = strings.TrimSuffix(t, "B")
	mult := int64(1)
	switch {
	case strings.HasSuffix(t, "K"):
		mult, t = 1<<10, strings.TrimSuffix(t, "K")
	case strings.HasSuffix(t, "M"):
		mult, t = 1<<20, strings.TrimSuffix(t, "M")
	case strings.HasSuffix(t, "G"):
		mult, t = 1<<30, strings.TrimSuffix(t, "G")
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
	if err != nil {
		return 0, err
	}
	return int64(f * float64(mult)), nil
}

func formatCount(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	out := make([]byte, 0, len(s)+len(s)/3)
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}

func expandPath(p string) string {
	if p == "~" {
		return model.HomeDir()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(model.HomeDir(), p[2:])
	}
	return p
}

// ───────────────────────────── 输出辅助 ─────────────────────────────

func printResults(results []*model.Result, detail bool) {
	byGroup := map[model.Group][]*model.Result{}
	for _, r := range results {
		byGroup[r.Target.Group] = append(byGroup[r.Target.Group], r)
	}

	for _, g := range catalog.Groups() {
		rs := byGroup[g]
		if len(rs) == 0 {
			continue
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].Bytes > rs[j].Bytes })

		var visible []*model.Result
		for _, r := range rs {
			if r.Missing && !detail {
				continue
			}
			visible = append(visible, r)
		}
		if len(visible) == 0 {
			continue
		}

		fmt.Println(ui.Section(g.Label()))
		shownErr := map[string]bool{}
		for _, r := range visible {
			if r.Missing {
				fmt.Printf("  %s %s %s\n", ui.Dim("–"), ui.Dim(ui.Pad(r.Target.Name, 26)), ui.Dim("未找到"))
				continue
			}
			mark := badge(r.Target.Risk)
			size := ui.FormatBytes(r.Bytes)
			if r.Target.Action == model.RunCommand && r.Bytes == 0 {
				size = "命令"
			}
			if r.Bytes == 0 && r.ErrMsg != "" {
				size = "无权限"
			}
			line := fmt.Sprintf("  %s %s %s", mark, ui.Pad(r.Target.Name, 26), ui.PadLeft(size, 9))
			if r.Target.Action == model.ReportOnly {
				line += ui.Dim("  仅统计")
			}
			fmt.Println(line)
			if r.ErrMsg != "" && !shownErr[r.ErrMsg] {
				fmt.Printf("      %s\n", ui.Red(r.ErrMsg))
				shownErr[r.ErrMsg] = true
			}
			desc := r.Target.Desc
			if detail {
				desc = r.Target.HumanPaths(2)
				if r.Target.Note != "" {
					desc += " · " + r.Target.Note
				}
			}
			if desc != "" {
				fmt.Printf("      %s\n", ui.Dim(desc))
			}
			if detail {
				for _, ps := range r.PerPath {
					if ps.Bytes == 0 {
						continue
					}
					fmt.Printf("      %s %s\n", ui.PadLeft(ui.FormatBytes(ps.Bytes), 9), ui.Gray(shortPath(ps.Path)))
				}
			}
		}
	}
}

func printPlan(results []*model.Result) {
	fmt.Println()
	fmt.Println(ui.Bold("清理计划"))
	fmt.Println(ui.Rule(56))
	byGroup := map[model.Group][]*model.Result{}
	for _, r := range results {
		byGroup[r.Target.Group] = append(byGroup[r.Target.Group], r)
	}
	for _, g := range catalog.Groups() {
		rs := byGroup[g]
		if len(rs) == 0 {
			continue
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].Bytes > rs[j].Bytes })
		fmt.Println(ui.Section(g.Label()))
		shownErr := map[string]bool{}
		for _, r := range rs {
			mark := badge(r.Target.Risk)
			note := ""
			if r.Target.Action == model.ReportOnly {
				note = ui.Dim("  仅统计，不会删除")
			}
			if r.Missing {
				note = ui.Dim("  未找到")
			}
			size := ui.FormatBytes(r.Bytes)
			if r.Target.Action == model.RunCommand && r.Bytes == 0 {
				size = "命令"
			}
			if r.Bytes == 0 && r.ErrMsg != "" {
				size = "无权限"
			}
			fmt.Printf("  %s %s %s%s\n", mark, ui.Pad(r.Target.Name, 26), ui.PadLeft(size, 9), note)
			if r.ErrMsg != "" && !shownErr[r.ErrMsg] {
				fmt.Printf("      %s\n", ui.Red(r.ErrMsg))
				shownErr[r.ErrMsg] = true
			}
		}
	}
}

func printSummary(results []*model.Result) {
	var total, safe, caution, danger, report int64
	var cmds int
	for _, r := range results {
		if r.Target.Action == model.ReportOnly {
			report += r.Bytes
			continue
		}
		if r.Target.Action == model.RunCommand {
			cmds++
		}
		total += r.Bytes
		switch r.Target.Risk {
		case model.Safe:
			safe += r.Bytes
		case model.Caution:
			caution += r.Bytes
		case model.Dangerous:
			danger += r.Bytes
		}
	}
	fmt.Println()
	fmt.Println(ui.Rule(56))
	fmt.Printf("  %s %s\n", ui.Bold("可回收合计"), ui.Bold(ui.Green(ui.FormatBytes(total))))
	fmt.Printf("  %s %s   %s %s   %s %s\n",
		ui.Green("安全"), ui.FormatBytes(safe),
		ui.Yellow("谨慎"), ui.FormatBytes(caution),
		ui.Red("危险"), ui.FormatBytes(danger))
	if cmds > 0 {
		fmt.Printf("  %s\n", ui.Dim(fmt.Sprintf("其中 %d 个命令型项目（快照 / 包管理器）无法预估，按实际执行结果计算", cmds)))
	}
	if report > 0 {
		fmt.Printf("  %s %s\n", ui.Dim("另有仅统计项"), ui.Dim(ui.FormatBytes(report)))
	}
}

func printDisk() {
	total, used, free := sysinfo.Disk("/")
	if total == 0 {
		return
	}
	fmt.Println()
	fmt.Printf("  %s %s / %s 已用 · %s 可用\n",
		ui.Dim("磁盘"),
		ui.FormatBytes(int64(used)),
		ui.FormatBytes(int64(total)),
		ui.Green(ui.FormatBytes(int64(free))))
	fmt.Println()
}

// jsPath 是单个路径的占用明细。
type jsPath struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// jsItem 是 scan / clean 的 JSON 条目，桌面端直接消费。
type jsItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Group       string   `json:"group"`
	GroupLabel  string   `json:"groupLabel"`
	Risk        string   `json:"risk"`
	Bytes       int64    `json:"bytes"`
	Apparent    int64    `json:"apparent,omitempty"`
	Files       int64    `json:"files"`
	Paths       []string `json:"paths"`
	PerPath     []jsPath `json:"perPath,omitempty"`
	Action      string   `json:"action"`
	Command     string   `json:"command,omitempty"`
	Sudo        bool     `json:"sudo"`
	OptIn       bool     `json:"optin"`
	Note        string   `json:"note,omitempty"`
	Missing     bool     `json:"missing"`
	Error       string   `json:"error,omitempty"`
}

func jsonItem(r *model.Result) jsItem {
	it := jsItem{
		ID:          r.Target.ID,
		Name:        r.Target.Name,
		Description: r.Target.Desc,
		Group:       string(r.Target.Group),
		GroupLabel:  r.Target.Group.Label(),
		Risk:        r.Target.Risk.String(),
		Bytes:       r.Bytes,
		Apparent:    r.Apparent,
		Files:       r.Files,
		Paths:       scan.Expand(r.Target),
		Action:      r.Target.Action.String(),
		Command:     r.Target.CommandString(),
		Sudo:        r.Target.Sudo,
		OptIn:       r.Target.OptIn,
		Note:        r.Target.Note,
		Missing:     r.Missing,
		Error:       r.ErrMsg,
	}
	for _, p := range r.PerPath {
		if p.Bytes == 0 {
			continue
		}
		it.PerPath = append(it.PerPath, jsPath{Path: p.Path, Bytes: p.Bytes})
	}
	return it
}

func printJSON(results []*model.Result) {
	out := make([]jsItem, 0, len(results))
	for _, r := range results {
		out = append(out, jsonItem(r))
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{
		"total":   sumBytes(results),
		"version": version,
		"results": out,
	})
}

// streamScan 逐条输出扫描结果（NDJSON），供桌面端实时显示进度。
//
// 事件：
//
//	{"start":true,"count":N}
//	{"item":{...},"completed":n}
//	{"done":true,"total":...,"count":N,"durationMs":...}
func streamScan(targets []*model.Target) {
	enc := json.NewEncoder(os.Stdout)
	var writeMu sync.Mutex
	write := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = enc.Encode(v)
	}

	write(map[string]any{"start": true, "count": len(targets), "version": version})

	var doneMu sync.Mutex
	completed := 0
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	start := time.Now()

	results := scan.Run(ctx, targets, scan.Options{
		Workers: 6,
		OnDone: func(r *model.Result) {
			if r.Target == nil {
				return
			}
			doneMu.Lock()
			completed++
			n := completed
			doneMu.Unlock()
			write(map[string]any{"item": jsonItem(r), "completed": n})
		},
	})

	write(map[string]any{
		"done":       true,
		"total":      sumBytes(results),
		"count":      len(results),
		"durationMs": time.Since(start).Milliseconds(),
	})
}

// recordCleanup 把一次实际清理写入历史。写入失败只提示，不改变清理结果。
func recordCleanup(kind string, groups []string, targets int, freed int64, start time.Time, errText string) {
	trigger := "manual"
	if os.Getenv("OSCLEAN_SCHEDULED") == "1" {
		trigger = "schedule"
	}
	e := history.Entry{
		At:         time.Now().Format(time.RFC3339),
		Kind:       kind,
		Trigger:    trigger,
		Groups:     groups,
		Targets:    targets,
		Freed:      freed,
		OK:         errText == "",
		Error:      errText,
		DurationMs: time.Since(start).Milliseconds(),
	}
	if err := history.Record(e); err != nil {
		fmt.Fprintf(os.Stderr, "%s 写入清理历史失败：%v\n", ui.Dim("·"), err)
	}
}

func outcomeErrors(outs []*clean.Outcome) string {
	var msgs []string
	for _, o := range outs {
		if o.Err != nil {
			msgs = append(msgs, o.Err.Error())
		}
	}
	return strings.Join(msgs, "；")
}

func printCleanJSON(outs []*clean.Outcome) {
	type jsItem struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Freed int64  `json:"freed"`
		Error string `json:"error,omitempty"`
		Skip  string `json:"skip,omitempty"`
	}
	out := make([]jsItem, 0, len(outs))
	for _, o := range outs {
		it := jsItem{ID: o.Result.Target.ID, Name: o.Result.Target.Name, Freed: o.Freed, Skip: o.Skip}
		if o.Err != nil {
			it.Error = o.Err.Error()
		}
		out = append(out, it)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

// ───────────────────────────── 工具 ─────────────────────────────

func doScan(targets []*model.Target) []*model.Result {
	fmt.Fprintf(os.Stderr, "%s 扫描 %d 个位置（大目录可能需要一点时间）…\n", ui.Dim("·"), len(targets))
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	results := scan.Run(ctx, targets, scan.Options{Workers: 6})
	fmt.Fprintf(os.Stderr, "%s 用时 %.1fs\n", ui.Dim("·"), time.Since(start).Seconds())
	return results
}

func filterScanned(results []*model.Result) []*model.Result {
	out := make([]*model.Result, 0, len(results))
	for _, r := range results {
		if r == nil || r.Target == nil || r.Missing {
			continue
		}
		out = append(out, r)
	}
	return out
}

func pickClean(groups []string, includeOptIn, allowCaution, allowDanger bool) []*model.Target {
	selected := catalog.Select(groups, includeOptIn)
	explicit := map[string]bool{}
	for _, g := range groups {
		if catalog.ByID(strings.ToLower(strings.TrimSpace(g))) != nil {
			explicit[strings.ToLower(strings.TrimSpace(g))] = true
		}
	}
	out := make([]*model.Target, 0, len(selected))
	for _, t := range selected {
		if explicit[t.ID] {
			out = append(out, t)
			continue
		}
		switch t.Risk {
		case model.Safe:
			out = append(out, t)
		case model.Caution:
			if allowCaution {
				out = append(out, t)
			}
		case model.Dangerous:
			if allowDanger {
				out = append(out, t)
			}
		}
	}
	return out
}

func validateGroups(groups []string) {
	valid := map[string]bool{}
	for _, g := range catalog.Groups() {
		valid[string(g)] = true
	}
	for _, g := range groups {
		g = strings.ToLower(strings.TrimSpace(g))
		if g == "" || valid[g] {
			continue
		}
		if catalog.ByID(g) == nil {
			fmt.Fprintf(os.Stderr, "未知分组/项目：%s\n", g)
			fmt.Fprintln(os.Stderr, "可用分组：logs, caches, dev, system, trash, media")
			fmt.Fprintln(os.Stderr, "可用项目："+strings.Join(catalog.IDs(), ", "))
			os.Exit(2)
		}
	}
}

// valueFlags 是需要在解析前识别出的「带值参数」。
var valueFlags = map[string]bool{
	"-group": true, "--group": true,
	"-groups": true, "--groups": true,
	"-time": true, "--time": true,
	"-top": true, "--top": true,
	"-min": true, "--min": true,
	"-depth": true, "--depth": true,
	"-min-size": true, "--min-size": true,
	"-keep": true, "--keep": true,
	"-clean-path": true, "--clean-path": true,
}

// splitArgs 把参数拆成 flags 与 positional，支持
// `osclean clean logs caches --apply` 这种「位置参数在前」的写法。
func splitArgs(args []string) (flags []string, positional []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := a
			if eq := strings.Index(a, "="); eq >= 0 {
				name = a[:eq]
				continue
			}
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, a)
	}
	return flags, positional
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func badge(r model.Risk) string {
	switch r {
	case model.Safe:
		return ui.Green("✓")
	case model.Caution:
		return ui.Yellow("!")
	default:
		return ui.Red("‼")
	}
}

func shortPath(p string) string {
	if h := model.HomeDir(); strings.HasPrefix(p, h) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

func sumBytes(results []*model.Result) int64 {
	var n int64
	for _, r := range results {
		if r.Target.Action == model.ReportOnly {
			continue
		}
		n += r.Bytes
	}
	return n
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := range lines {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, ui.Red("错误：")+msg)
	os.Exit(1)
}

func confirm(prompt string) bool {
	fmt.Print(prompt)
	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(sc.Text()))
	return s == "y" || s == "yes" || s == "是"
}

func confirmDanger() bool {
	fmt.Print(ui.Red("包含危险项目，删除后不可恢复。请输入 DELETE 确认："))
	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		return false
	}
	return strings.TrimSpace(sc.Text()) == "DELETE"
}

func cmdHistory(args []string) {
	fs := flag.NewFlagSet("history", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	limit := fs.Int("limit", 50, "最多显示多少条记录（0 表示全部）")
	fs.Usage = usage
	_ = fs.Parse(args)

	entries, err := history.Load()
	if err != nil {
		fail(err.Error())
	}
	summary := history.Summarize(entries)
	recent := history.Recent(entries, *limit)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"summary": summary, "entries": recent})
		return
	}

	fmt.Println()
	fmt.Println(ui.Bold("清理历史"))
	if len(entries) == 0 {
		fmt.Println(ui.Dim("  还没有清理记录。完成第一次清理后，这里会显示累计节省的空间。"))
		return
	}
	fmt.Printf("  累计释放 %s · %d 次执行（%d 成功 / %d 失败）\n",
		ui.Bold(ui.Green(ui.FormatBytes(summary.TotalFreed))), summary.Runs, summary.OKRuns, summary.FailedRuns)
	if summary.Since != "" {
		fmt.Println(ui.Dim("  自 " + summary.Since + " 开始记录"))
	}
	fmt.Println()
	for _, e := range recent {
		mark := ui.Green("✓")
		if !e.OK {
			mark = ui.Red("✗")
		}
		trigger := "手动"
		if e.Trigger == "schedule" {
			trigger = "定时"
		}
		groups := strings.Join(e.Groups, ",")
		if groups == "" {
			groups = "-"
		}
		at := e.At
		if len(at) > 16 {
			at = at[:16]
		}
		fmt.Printf("  %s %s  %-4s %-8s %-16s %s\n",
			mark, at, trigger, e.Kind, groups, ui.Green(ui.FormatBytes(e.Freed)))
		if e.Error != "" {
			fmt.Println(ui.Red("      " + e.Error))
		}
	}
}

func usage() {
	fmt.Print(`
osclean — macOS 磁盘空间优化工具

用法:
  osclean                     查看可回收空间（等同于 scan）
  osclean scan [选项] [分组...]
  osclean clean [选项] [分组...]
  osclean logs [--apply]      系统日志专项
  osclean wechat              微信瘦身报告
  osclean feishu              飞书瘦身报告
  osclean dupes [路径]        查找重复文件
  osclean analyze [路径]      分析目录占用
  osclean doctor              环境自检
  osclean schedule install    安装 / 卸载每日定时清理任务
  osclean schedule status     查看定时任务状态
  osclean schedule run        立即执行一次定时清理
  osclean history             查看清理历史与累计节省

分组:
  logs      系统日志（统一日志、诊断数据、崩溃报告）
  caches    应用缓存
  dev       开发者缓存（Xcode / npm / Cargo / Gradle …）
  system    系统与快照（本地快照、休眠镜像）
  trash     废纸篓
  media     媒体与大文件（iOS 备份、邮件附件 …）
  im        微信 / 飞书

示例:
  osclean                              # 扫描并汇总
  osclean logs                         # 只看日志占用
  osclean clean logs                   # 演练：日志清理会做什么
  osclean clean logs caches --apply    # 真正执行
  osclean clean --all --apply          # 含「谨慎」级项目
  osclean clean docker-prune --apply   # 显式指定危险项目
  osclean analyze ~/Library --files    # 找出大目录与大文件
  osclean scan --json                  # 脚本化输出

  osclean wechat                       # 微信占用拆解
  osclean wechat --clean-cache         # 只清缓存/日志（安全）
  osclean wechat --all                 # 再加图片/视频缓存
  osclean wechat --explore             # 看清空间到底在哪
  osclean wechat --dupes               # 重复文件 + 存储机制拆解
  osclean wechat --clean-hd            # 删除可重建的高清副本
  osclean wechat --clean-raw           # 删除有转码版的视频原始档
  osclean feishu --clean-cache

  osclean dupes ~/Downloads            # 找重复文件（只读）
  osclean dupes ~/Downloads --dedupe   # 用硬链接回收，路径全部保留

安全约定:
  · 默认只扫描，不加 --apply 绝不删除
  · 所有删除路径都在内置白名单内，拒绝操作符号链接与系统根目录
  · 危险项目必须显式指定或加 --dangerous，并输入 DELETE 确认
  · 定时任务（osclean schedule）只调度「安全」级项目，不执行谨慎 / 危险级

定时自动清理:
  osclean schedule install --time 03:30 --groups logs,caches
  osclean schedule uninstall
  osclean schedule status
  osclean schedule run

  默认每天 03:30 执行一次安全级清理（系统日志 / 应用缓存 / 开发者缓存等），
  不包含谨慎 / 危险级项目。可通过 --time 改时间、--groups 设类别白名单。
  底层使用 macOS launchd LaunchAgent 触发，日志写入
  ~/Library/Logs/osclean/clean.log。

版本: ` + version + `
`)
}
