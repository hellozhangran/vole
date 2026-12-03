package status

import (
	"os"
	"strings"
	"testing"
	"time"

	"vole/internal/core/procs"
	"vole/internal/core/runaway"
	"vole/internal/core/settings"
)

// 失控进程：名称后带脚本、标签、行菜单「忽略这个命令」、点通知后定位（固定到顶部）。
func TestRunawayRows(t *testing.T) {
	h := newHarness(t)
	me := os.Getuid()
	now := time.Now()
	py := procs.Proc{PID: 4100, PPID: 900, UID: me, User: "alice", Name: "Python", CPU: 212, MemBytes: 1.2e9, Started: started,
		Path:   "/opt/homebrew/Cellar/python@3.12/3.12.7/Frameworks/Python.framework/Versions/3.12/Resources/Python.app/Contents/MacOS/Python",
		Script: "train.py", ScriptKey: "/Users/alice/proj/train.py"}
	orphan := procs.Proc{PID: 4200, PPID: 1, UID: me, User: "alice", Name: "python3.12", Path: "/Users/alice/.venv/bin/python3.12",
		CPU: 88, MemBytes: 300e6, Started: started, Script: "worker.py", ScriptKey: "/Users/alice/proj/worker.py"}
	plain := procs.Proc{PID: 4300, PPID: 900, UID: me, User: "alice", Name: "python3", Path: "/usr/local/bin/python3",
		CPU: 20, MemBytes: 80e6, Started: started, Script: "serve.py", ScriptKey: "/Users/alice/web/serve.py"} // 正常的：只显示脚本
	board := &runaway.Board{}
	board.Set(runaway.Report{Suspects: []runaway.Suspect{
		{Proc: py, Runaway: true, Since: now.Add(-12 * time.Minute), Launcher: "Claude Code", Cwd: "/Users/alice/proj"},
		{Proc: orphan, Orphan: true, Since: now.Add(-3 * time.Minute), Launcher: "Codex"},
	}})
	var ignored []settings.Command
	h.m.WithRunaway(board, func(c settings.Command) error { ignored = append(ignored, c); board.Drop(c); return nil })
	board.Focus(4200) // 点了 worker.py 的通知

	h.m.OnActivate()
	h.push(step{snap: fullFrame()}, 1)
	list := append(sampleProcs(20), py, orphan, plain)
	h.pushProcs(list)
	h.want("Python", "train.py", "失控 12 分钟", "孤儿", "worker.py", "serve.py")
	if o := names(h.m.sortedProcs()); o[0] != "python3.12" {
		t.Fatalf("点通知后要定位的进程应固定到顶部：%v", o[:3])
	}
	if h.m.levelOf(py) != levelHot {
		t.Fatal("失控进程标红")
	}
	h.snapshot("runaway-status")

	// 行菜单：忽略这个命令（按路径 + 脚本）
	if err := h.tt.RightClick("进程 Python"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem("忽略这个命令"); err != nil {
		t.Fatalf("%v；菜单：%q", err, h.tt.Menu())
	}
	h.tt.Frame()
	if len(ignored) != 1 || ignored[0] != (settings.Command{Path: py.Path, Script: "/Users/alice/proj/train.py"}) {
		t.Fatalf("%+v", ignored)
	}
	if h.tt.HasText("失控 12 分钟") {
		t.Fatal("忽略后标签应马上消失")
	}
	// 不是失控进程的行也能忽略（用进程表采到的脚本）
	if err := h.tt.RightClick("进程 python3"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem("忽略这个命令"); err != nil {
		t.Fatal(err)
	}
	if ignored[1] != (settings.Command{Path: plain.Path, Script: plain.ScriptKey}) {
		t.Fatalf("%+v", ignored[1])
	}
}

// 「为什么在运行？」补上命令行和工作目录。
func TestExplainArgsCwd(t *testing.T) {
	p := procs.Proc{PID: 4100, Name: "python3", Path: "/usr/local/bin/python3", UID: 501}
	text := explainText(p, procs.Explanation{Args: []string{"python3", "train.py", "--lr", "1e-3"}, Cwd: "/Users/alice/proj"}, time.Now())
	for _, want := range []string{"命令行：python3 train.py --lr 1e-3", "工作目录：/Users/alice/proj"} {
		if !strings.Contains(text, want) {
			t.Fatalf("应有 %q：\n%s", want, text)
		}
	}
}
