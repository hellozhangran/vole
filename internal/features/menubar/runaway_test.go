package menubar

import (
	"testing"
	"time"

	"vole/internal/core/fsops"
	"vole/internal/core/procs"
	"vole/internal/core/runaway"
)

// 有失控进程时：面板顶部一行「发现 N 个失控进程」（点它打开状态 tab），高占用进程里加标签，面板跟着变高。
func TestRunawayAlert(t *testing.T) {
	h := newHarness(t, Login{Enabled: func() bool { return false }, Set: func(bool) error { return nil }}, true, fsops.Freed{Bytes: 1e9, Times: 1})
	board := &runaway.Board{}
	h.p.o.Runaway = board
	h.p.Show()
	close(h.src.gate)
	h.drain(300 * time.Millisecond)
	before := h.p.Height()

	// replayd（PID 93944）是假数据里 CPU 最高的进程：让它失控
	board.Set(runaway.Report{Suspects: []runaway.Suspect{{
		Proc:    procs.Proc{PID: 93944, Name: "replayd", Script: "loop.py", CPU: 180},
		Runaway: true, Since: time.Now().Add(-12 * time.Minute), Launcher: "Claude Code",
	}}})
	h.drain(50 * time.Millisecond)
	h.want("发现 1 个失控进程", "replayd · loop.py", "失控")
	if h.p.Height() != before+alertH+gap {
		t.Fatalf("提醒一行要占高度：%d → %d", before, h.p.Height())
	}
	h.fits("清理观察")
	h.snapshot("runaway-panel")
	h.click("发现 1 个失控进程")
	if got := h.host.shown; len(got) != 1 || got[0] != "status" {
		t.Fatalf("点提醒应打开状态 tab：%v", got)
	}
	// 没有失控进程了：提醒消失、高度恢复
	board.Clear()
	h.drain(50 * time.Millisecond)
	h.wantNot("发现 1 个失控进程")
	if h.p.Height() != before {
		t.Fatal("高度应恢复")
	}
	h.p.Hide()
}
