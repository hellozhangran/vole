// Package runaway 是失控进程提醒的后端：Vole 运行期间（包括只在菜单栏常驻时）低频巡检进程，
// 找出「持续吃满一个核以上」和「父进程已退出、自己还在高占用」的孤儿进程，并补上它在跑什么、在哪个目录、由谁拉起。
// 纯 Go，不依赖 UI；判定规则是纯函数，外部查询（参数、工作目录、父进程链、launchd 任务）都可注入，测试里换成假的。
package runaway

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"vole/internal/core/procargs"
	"vole/internal/core/procs"
	"vole/internal/core/settings"
)

// 判定用的默认值（以后要调就改这里）。
const (
	Interval = 15 * time.Second // 巡检间隔
	// 持续失控：每次采样都不低于 90%（接近或超过占满一个核）……
	// 这里偏离了 Mole（process_alerts 用 >= 100%）：单线程死循环最多只到 100%，ps 的时间差采样在 97–99% 之间波动，
	// 按 100% 判永远碰不到，而单线程死循环恰恰是最常见的失控情形（作者 2026-12-02 实测 8 分钟都没报）。
	RunawayCPU = 90.0
	RunawayFor = 5 * time.Minute // ……持续这么久
	OrphanCPU  = 50.0            // 孤儿高占用：父进程已经是 launchd，每次采样都超过半个核……
	OrphanFor  = 2 * time.Minute // ……持续这么久
	KernelHot  = 100.0           // kernel_task 超过一个核：多半是过热降频，作为附加说明
	watchTop   = 12              // 每次只看 CPU 最高的前几个（判定阈值都很高，前 12 个足够）
)

// Suspect 是一个可疑进程。
type Suspect struct {
	procs.Proc
	Runaway  bool      // 持续失控（超过 RunawayFor）
	Orphan   bool      // 孤儿高占用：拉起它的程序已经退出
	Since    time.Time // 从什么时候起持续高占用（两条规则里更早的那个）
	Args     []string  // 完整命令行（读不到为空）
	Cwd      string    // 工作目录（读不到为空）
	Launcher string    // 由谁拉起：认出的工具（Claude Code、Codex、Cursor……），认不出时是链上最近的 app 或父进程名
}

// Command 是忽略列表用的「同一个命令」：可执行文件路径 + 脚本。
func (s Suspect) Command() settings.Command {
	return settings.Command{Path: s.Path, Script: s.ScriptKey}
}

// For 是已经持续高占用了多久。
func (s Suspect) For(now time.Time) time.Duration { return now.Sub(s.Since) }

// Report 是一次巡检的结果。
type Report struct {
	At         time.Time
	Suspects   []Suspect // 按开始时间排，最早的在前
	KernelTask float64   // kernel_task 的 CPU %（超过 KernelHot 时界面加一句说明）
}

// Env 是判定要用到的外部查询，测试里替换。
type Env struct {
	UID     int
	Ignored func(settings.Command) bool // 用户忽略了的命令
	// IsJob 报告进程是不是 launchd 任务（菜单栏 app、Homebrew 服务、系统登录项这类父进程本来就是 launchd 的）
	IsJob  func(ctx context.Context, p procs.Proc) bool
	Enrich func(ctx context.Context, s *Suspect) // 补命令行、工作目录、由谁拉起
}

// key 用 PID + 启动时间标识一个进程，防 PID 复用。
type key struct {
	pid     int
	started time.Time
}

// track 是一个进程的持续高占用记录。
type track struct {
	high, orphanHigh time.Time // 本轮连续超过阈值的开始时间；零值 = 现在没超
	isJob            *bool     // 查过是不是 launchd 任务（只查一次）
	info             *Suspect  // 补过的信息（只补一次）
}

// Detector 记住每个高占用进程从什么时候开始持续超标。不是并发安全的，由巡检 goroutine 独占。
type Detector struct {
	env    Env
	tracks map[key]*track
	prevAt time.Time
}

// NewDetector 创建判定器。
func NewDetector(env Env) *Detector { return &Detector{env: env, tracks: map[key]*track{}} }

// systemPrefixes 下的程序是系统自己的，不报。
var systemPrefixes = []string{"/System/", "/usr/libexec/", "/usr/sbin/", "/sbin/", "/Library/Apple/"}

// systemNames 是没有路径或不在上面目录里、但一定是系统的进程。
var systemNames = map[string]bool{"kernel_task": true, "WindowServer": true, "launchd": true}

// isSystem 报告进程是不是系统进程（不报它们）。
func isSystem(p procs.Proc) bool {
	if p.Path == "" || systemNames[p.Name] {
		return true
	}
	for _, pre := range systemPrefixes {
		if strings.HasPrefix(p.Path, pre) {
			return true
		}
	}
	return false
}

// Observe 收下一次采样（CPU 最高的前几个进程），返回当前所有可疑进程。
func (d *Detector) Observe(ctx context.Context, now time.Time, list []procs.Proc) Report {
	start := d.prevAt // 这次的 CPU 是从上次采样到现在的平均，超标就算从上次采样时开始
	if start.IsZero() {
		start = now
	}
	d.prevAt = now
	r := Report{At: now}
	seen := map[key]bool{}
	for _, p := range list {
		if p.Name == "kernel_task" {
			r.KernelTask = p.CPU
		}
		if p.UID != d.env.UID || isSystem(p) {
			continue
		}
		k := key{p.PID, p.Started}
		seen[k] = true
		t := d.tracks[k]
		if t == nil {
			t = &track{}
			d.tracks[k] = t
		}
		t.high = keepIf(t.high, p.CPU >= RunawayCPU, start)
		t.orphanHigh = keepIf(t.orphanHigh, p.PPID == 1 && p.CPU > OrphanCPU, start)

		runaway := !t.high.IsZero() && now.Sub(t.high) >= RunawayFor
		orphan := !t.orphanHigh.IsZero() && now.Sub(t.orphanHigh) >= OrphanFor && !d.launchdJob(ctx, p, t)
		if !runaway && !orphan {
			continue
		}
		if t.info == nil {
			s := Suspect{Proc: p}
			if d.env.Enrich != nil {
				d.env.Enrich(ctx, &s)
			}
			t.info = &s
		}
		s := *t.info
		s.Proc = p // CPU、内存每次更新；脚本等补过的信息保留
		s.Proc.Script, s.Proc.ScriptKey = t.info.Script, t.info.ScriptKey
		if d.env.Ignored != nil && d.env.Ignored(s.Command()) {
			continue
		}
		s.Runaway, s.Orphan = runaway, orphan
		s.Since = earliest(t.high, t.orphanHigh)
		r.Suspects = append(r.Suspects, s)
	}
	for k := range d.tracks { // 掉出前几名或已退出的：不再高占用，重新计时
		if !seen[k] {
			delete(d.tracks, k)
		}
	}
	slices.SortStableFunc(r.Suspects, func(a, b Suspect) int { return a.Since.Compare(b.Since) })
	return r
}

// launchdJob 孤儿规则的排除项：在 .app 里的（从访达打开的 app 父进程本来就是 launchd）、launchd 任务。结果按进程缓存。
func (d *Detector) launchdJob(ctx context.Context, p procs.Proc, t *track) bool {
	// 嵌在 framework 里的 .app（Xcode / CLT、Homebrew、python.org 的 Python.framework/…/Python.app）是解释器的壳，
	// 不是用户从访达打开的 app，照常查是不是 launchd 任务
	if procs.AppBundle(p.Path) != "" && !strings.Contains(p.Path, ".framework/") {
		return true
	}
	if t.isJob == nil {
		v := d.env.IsJob != nil && d.env.IsJob(ctx, p)
		t.isJob = &v
	}
	return *t.isJob
}

// keepIf：条件成立时保留开始时间（第一次成立时记为 start）；不成立时清零重新计时。
func keepIf(since time.Time, ok bool, start time.Time) time.Time {
	switch {
	case !ok:
		return time.Time{}
	case since.IsZero():
		return start
	}
	return since
}

func earliest(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero() || a.Before(b):
		return a
	}
	return b
}

// ── 实际环境 ──

// Monitor 是真实的巡检：每 Interval 用 ps 采一次 CPU 最高的前几个进程，交给 Detector 判定。
type Monitor struct {
	Source   procs.Source             // procs.PS{}
	Settings func() settings.Settings // 每轮读一次（忽略列表可能刚改过）
}

// Watch 巡检到 ctx 取消；每轮（约 15 秒）emit 一次结果，在巡检 goroutine 上调用。
func (m *Monitor) Watch(ctx context.Context, emit func(Report)) error {
	ignored := settings.Settings{}
	d := NewDetector(Env{
		UID:     os.Getuid(),
		Ignored: func(c settings.Command) bool { return ignored.IsIgnored(c) },
		IsJob:   isJob,
		Enrich:  enrich,
	})
	return m.Source.Watch(ctx, Interval, procs.Options{Top: watchTop}, func(list []procs.Proc) {
		if m.Settings != nil {
			ignored = m.Settings()
		}
		emit(d.Observe(ctx, time.Now(), list))
	})
}

// isJob 用「为什么在运行」同一套查询（launchctl）看进程自己是不是 launchd 任务。
func isJob(ctx context.Context, p procs.Proc) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ex, err := procs.Explain(ctx, p, os.Getuid())
	return err != nil || (ex.Job != nil && ex.Job.PID == p.PID) // 查不了就当是任务，宁可不报
}

// enrich 补命令行、工作目录、父进程链和由谁拉起。只对可疑进程做一次。
func enrich(ctx context.Context, s *Suspect) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ex, _ := procs.Explain(ctx, s.Proc, os.Getuid())
	s.Args, s.Cwd = ex.Args, ex.Cwd
	a, _ := procargs.Read(s.PID)
	if len(a.Argv) > 0 {
		s.Script, s.ScriptKey = procargs.Script(a.Argv, firstNonEmpty(s.Cwd, a.Getenv("PWD")))
	}
	s.Launcher = Identify(ex.Chain, a)
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// ── 共享给界面 ──

// Board 是界面读的当前结果（状态 tab、菜单栏面板、通知都看它），并发安全。
type Board struct {
	mu       sync.Mutex
	r        Report
	focus    int    // 点通知后要在状态 tab 里定位的 PID；0 = 没有
	onChange func() // 结果变了（新一轮、忽略、清空）之后调用，外壳用它刷新菜单栏图标
}

// OnChange 设置结果变化后的回调（在改动的那个 goroutine 上调用，锁外）。
func (b *Board) OnChange(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onChange = fn
}

// Set 换成新一轮的结果。
func (b *Board) Set(r Report) {
	b.mu.Lock()
	b.r = r
	fn := b.onChange
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Report 是当前结果。
func (b *Board) Report() Report {
	if b == nil {
		return Report{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.r
}

// Find 按 PID + 启动时间找可疑进程。
func (b *Board) Find(p procs.Proc) (Suspect, bool) {
	for _, s := range b.Report().Suspects {
		if s.PID == p.PID && (p.Started.IsZero() || s.Started.Equal(p.Started)) {
			return s, true
		}
	}
	return Suspect{}, false
}

// Drop 用户刚忽略了某个命令：马上从当前结果里去掉（下一轮巡检读设置后也不会再报）。
func (b *Board) Drop(c settings.Command) {
	b.mu.Lock()
	b.r.Suspects = slices.DeleteFunc(slices.Clone(b.r.Suspects), func(s Suspect) bool { return s.Command() == c })
	fn := b.onChange
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Clear 关掉提醒时清空。
func (b *Board) Clear() { b.Set(Report{}) }

// Focus 记下点通知要定位的进程；TakeFocus 取走（只用一次）。
func (b *Board) Focus(pid int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.focus = pid
}

// TakeFocus 取走要定位的 PID；没有时为 0。
func (b *Board) TakeFocus() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	pid := b.focus
	b.focus = 0
	return pid
}
