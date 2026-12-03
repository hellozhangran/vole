package runaway

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vole/internal/core/procargs"
	"vole/internal/core/procs"
	"vole/internal/core/settings"
)

const me = 501

var t0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)

func proc(pid, ppid int, path string, cpu float64) procs.Proc {
	return procs.Proc{PID: pid, PPID: ppid, UID: me, Name: path[len(path)-len(baseOf(path)):], Path: path, CPU: cpu, Started: t0.Add(-time.Hour)}
}

func baseOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

// fakeEnv 记录补信息、查 launchd 任务各调了几次（验证开销：没有可疑进程时不做额外查询）。
type fakeEnv struct {
	enriched, jobChecks int
	jobs                map[int]bool
	ignored             []settings.Command
}

func (f *fakeEnv) env() Env {
	return Env{
		UID: me,
		Ignored: func(c settings.Command) bool {
			for _, x := range f.ignored {
				if x == c {
					return true
				}
			}
			return false
		},
		IsJob: func(_ context.Context, p procs.Proc) bool { f.jobChecks++; return f.jobs[p.PID] },
		Enrich: func(_ context.Context, s *Suspect) {
			f.enriched++
			s.Script, s.ScriptKey, s.Cwd, s.Launcher = "train.py", "/Users/a/proj/train.py", "/Users/a/proj", "Claude Code"
		},
	}
}

// run 按 15 秒一次喂 n 轮同样的采样，返回最后一轮的结果。
func run(d *Detector, from time.Time, n int, list ...procs.Proc) (Report, time.Time) {
	var r Report
	now := from
	for range n {
		r = d.Observe(context.Background(), now, list)
		now = now.Add(Interval)
	}
	return r, now
}

func TestRunawayNeedsFiveMinutes(t *testing.T) {
	f := &fakeEnv{}
	d := NewDetector(f.env())
	py := proc(100, 900, "/opt/homebrew/Cellar/python/bin/python3", 210)
	// 第一次采样当作「从现在开始」；之后每 15 秒一次。不到 5 分钟（20 个间隔）不报
	r, now := run(d, t0, 20, py)
	if len(r.Suspects) != 0 || f.enriched != 0 {
		t.Fatalf("不到 5 分钟不该报，也不该查额外信息：%+v %d", r.Suspects, f.enriched)
	}
	r, now = run(d, now, 1, py)
	if len(r.Suspects) != 1 || !r.Suspects[0].Runaway || r.Suspects[0].Orphan {
		t.Fatalf("满 5 分钟应报失控：%+v", r.Suspects)
	}
	s := r.Suspects[0]
	if s.Script != "train.py" || s.Launcher != "Claude Code" || !s.Since.Equal(t0) || s.For(now.Add(-Interval)) != 5*time.Minute {
		t.Fatalf("%+v", s)
	}
	// 再跑几轮：补信息只做一次，CPU 跟着更新
	py.CPU = 180
	r, _ = run(d, now, 3, py)
	if f.enriched != 1 || r.Suspects[0].CPU != 180 || r.Suspects[0].Script != "train.py" {
		t.Fatalf("补信息应只做一次：%d %+v", f.enriched, r.Suspects[0])
	}
}

// 单线程死循环：采样在 97–99% 之间，从来到不了 100%，满 5 分钟也要报失控。
func TestSingleThreadLoop(t *testing.T) {
	d := NewDetector((&fakeEnv{}).env())
	py := proc(100, 900, "/usr/bin/python3", 97)
	if r, _ := run(d, t0, 21, py); len(r.Suspects) != 1 || !r.Suspects[0].Runaway {
		t.Fatalf("每次 97%%、满 5 分钟应报失控：%+v", r.Suspects)
	}
}

func TestDipResetsTimer(t *testing.T) {
	d := NewDetector((&fakeEnv{}).env())
	py := proc(100, 900, "/usr/local/bin/python3", 150)
	_, now := run(d, t0, 15, py)
	low := py
	low.CPU = 60 // 中间掉下来一次：重新计时
	_, now = run(d, now, 1, low)
	r, _ := run(d, now, 15, py)
	if len(r.Suspects) != 0 {
		t.Fatalf("中途降下来过，应重新计时：%+v", r.Suspects)
	}
}

func TestOrphan(t *testing.T) {
	f := &fakeEnv{jobs: map[int]bool{300: true}}
	d := NewDetector(f.env())
	orphan := proc(200, 1, "/Users/a/.venv/bin/python", 70)             // 父进程已经是 launchd，超过半个核
	job := proc(300, 1, "/opt/homebrew/bin/ollama", 70)                 // launchd 任务（Homebrew 服务）：不算孤儿
	app := proc(400, 1, "/Applications/Foo.app/Contents/MacOS/Foo", 90) // 从访达打开的 app：父进程本来就是 launchd
	child := proc(500, 900, "/Users/a/.venv/bin/python", 70)            // 父进程还在、不到一个核：不报
	// framework 里的 Python.app 是解释器的壳（/usr/bin/python3 实际跑的就是 Xcode 里的这个），照常算孤儿
	xcodePy := proc(600, 1, "/Applications/Xcode.app/Contents/Developer/Library/Frameworks/Python3.framework/Versions/3.9/Resources/Python.app/Contents/MacOS/Python", 70)
	brewPy := proc(700, 1, "/opt/homebrew/Cellar/python@3.13/3.13.1/Frameworks/Python.framework/Versions/3.13/Resources/Python.app/Contents/MacOS/Python", 70)
	r, _ := run(d, t0, 9, orphan, job, app, child, xcodePy, brewPy) // 2 分钟 = 8 个间隔，第 9 次采样满 2 分钟
	var got []int
	for _, s := range r.Suspects {
		if !s.Orphan || s.Runaway {
			t.Fatalf("%+v", s)
		}
		got = append(got, s.PID)
	}
	if fmt.Sprint(got) != "[200 600 700]" {
		t.Fatalf("应报 200、600、700：%v", got)
	}
	if f.jobChecks != 4 {
		t.Fatalf("launchd 任务只对 PPID=1、不是普通 .app 的查，且每个进程只查一次：%d", f.jobChecks)
	}
}

func TestSkipsSystemAndOtherUsers(t *testing.T) {
	d := NewDetector((&fakeEnv{}).env())
	kernel := procs.Proc{PID: 0, UID: 0, Name: "kernel_task", CPU: 250}
	root := proc(10, 1, "/usr/local/bin/somed", 300)
	root.UID = 0
	sys := proc(11, 1, "/System/Library/Frameworks/X.framework/x", 300)
	libexec := proc(12, 1, "/usr/libexec/syspolicyd", 300)
	ws := proc(13, 1, "/Something/WindowServer", 300)
	ws.Name = "WindowServer"
	noPath := procs.Proc{PID: 14, PPID: 1, UID: me, Name: "PID 14", CPU: 300}
	r, _ := run(d, t0, 30, kernel, root, sys, libexec, ws, noPath)
	if len(r.Suspects) != 0 {
		t.Fatalf("系统进程、别的用户的进程不报：%+v", r.Suspects)
	}
	if r.KernelTask != 250 {
		t.Fatalf("kernel_task 的占用要记下来：%v", r.KernelTask)
	}
}

func TestIgnoredCommand(t *testing.T) {
	f := &fakeEnv{}
	d := NewDetector(f.env())
	py := proc(100, 900, "/opt/homebrew/bin/python3", 200)
	r, now := run(d, t0, 21, py)
	if len(r.Suspects) != 1 {
		t.Fatal("应报")
	}
	f.ignored = []settings.Command{r.Suspects[0].Command()} // 用户忽略：按路径 + 脚本，不按 PID
	if c := r.Suspects[0].Command(); c.Path != py.Path || c.Script != "/Users/a/proj/train.py" {
		t.Fatalf("%+v", c)
	}
	r, now = run(d, now, 1, py)
	if len(r.Suspects) != 0 {
		t.Fatal("忽略后不该再报")
	}
	// 同一个命令换了 PID 重跑：照样忽略
	again := py
	again.PID, again.Started = 101, t0
	r, _ = run(d, now, 25, again)
	if len(r.Suspects) != 0 {
		t.Fatal("同一个命令重跑也该忽略")
	}
}

func TestProcessGoneForgotten(t *testing.T) {
	d := NewDetector((&fakeEnv{}).env())
	py := proc(100, 900, "/opt/homebrew/bin/python3", 200)
	_, now := run(d, t0, 15, py)
	_, now = run(d, now, 1) // 进程退出（或掉出前几名）
	r, _ := run(d, now, 15, py)
	if len(r.Suspects) != 0 || len(d.tracks) != 1 {
		t.Fatalf("消失过的进程应重新计时：%+v", r.Suspects)
	}
}

func TestIdentify(t *testing.T) {
	anc := func(pid int, path string) procs.Ancestor {
		return procs.Ancestor{PID: pid, Path: path, Name: baseOf(path)}
	}
	launchd := anc(1, "/sbin/launchd")
	env := func(kv ...string) procargs.Args { return procargs.Args{Env: kv} }
	for _, c := range []struct {
		name  string
		chain []procs.Ancestor
		args  procargs.Args
		want  string
	}{
		{"终端里跑的 Claude Code", []procs.Ancestor{anc(50, "/bin/zsh"), anc(40, "/Users/a/.local/share/claude/versions/2.1.3"), anc(30, "/bin/zsh"),
			anc(20, "/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal"), launchd}, env("TERM_PROGRAM=Apple_Terminal"), "Claude Code"},
		{"npm 装的 Codex", []procs.Ancestor{anc(40, "/opt/homebrew/lib/node_modules/@openai/codex/bin/codex"), anc(30, "/bin/zsh"), launchd}, env(), "Codex"},
		{"Cursor 里的终端", []procs.Ancestor{anc(30, "/bin/zsh"), anc(20, "/Applications/Cursor.app/Contents/Frameworks/Cursor Helper (Plugin).app/Contents/MacOS/Cursor Helper (Plugin)"), launchd}, env("TERM_PROGRAM=vscode"), "Cursor"},
		{"Paseo", []procs.Ancestor{anc(20, "/Applications/Paseo.app/Contents/MacOS/Paseo"), launchd}, env(), "Paseo"},
		{"孤儿，靠环境变量认出 Claude Code", []procs.Ancestor{launchd}, env("CLAUDECODE=1", "TERM_PROGRAM=iTerm.app"), "Claude Code"},
		{"孤儿，只知道终端", []procs.Ancestor{launchd}, env("TERM_PROGRAM=ghostty"), "Ghostty"},
		{"孤儿，没有线索", []procs.Ancestor{launchd}, env("HOME=/Users/a"), ""},
		{"普通终端", []procs.Ancestor{anc(30, "/bin/zsh"), anc(20, "/Applications/iTerm.app/Contents/MacOS/iTerm2"), launchd}, env(), "iTerm"},
		{"认不出：最近的 app", []procs.Ancestor{anc(30, "/bin/sh"), anc(20, "/Applications/Foo Bar.app/Contents/MacOS/foo"), launchd}, env(), "Foo Bar"},
		{"认不出：最近的父进程", []procs.Ancestor{anc(30, "/usr/local/bin/supervisord"), launchd}, env(), "supervisord"},
	} {
		if got := Identify(c.chain, c.args); got != c.want {
			t.Errorf("%s：%q，want %q", c.name, got, c.want)
		}
	}
}

func TestBoard(t *testing.T) {
	var b Board
	py := Suspect{Proc: proc(100, 900, "/opt/homebrew/bin/python3", 200)}
	py.ScriptKey = "/a/train.py"
	other := Suspect{Proc: proc(101, 900, "/opt/homebrew/bin/node", 200)}
	b.Set(Report{Suspects: []Suspect{py, other}})
	if s, ok := b.Find(py.Proc); !ok || s.PID != 100 {
		t.Fatal("按 PID 找")
	}
	if _, ok := b.Find(procs.Proc{PID: 100, Started: t0}); ok {
		t.Fatal("PID 复用（启动时间不同）不能认成同一个")
	}
	b.Drop(py.Command())
	if r := b.Report(); len(r.Suspects) != 1 || r.Suspects[0].PID != 101 {
		t.Fatalf("忽略后马上去掉：%+v", r.Suspects)
	}
	b.Focus(101)
	if b.TakeFocus() != 101 || b.TakeFocus() != 0 {
		t.Fatal("定位只用一次")
	}
}

// 真实环境：拿测试进程自己补信息（命令行、工作目录、由谁拉起），它不是 launchd 任务。
func TestEnrichSelf(t *testing.T) {
	exe, _ := os.Executable()
	p := procs.Proc{PID: os.Getpid(), PPID: os.Getppid(), UID: os.Getuid(), Name: filepath.Base(exe), Path: exe}
	s := Suspect{Proc: p}
	enrich(context.Background(), &s)
	wd, _ := os.Getwd()
	if len(s.Args) == 0 || s.Args[0] != os.Args[0] || s.Cwd != wd || s.Launcher == "" {
		t.Fatalf("%+v", s)
	}
	if isJob(context.Background(), p) {
		t.Fatal("测试进程不是 launchd 任务")
	}
}
