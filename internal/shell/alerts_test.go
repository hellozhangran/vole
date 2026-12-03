package shell_test

import (
	"testing"
	"time"

	"vole/internal/core/procs"
	"vole/internal/core/runaway"
	"vole/internal/features/soon"
	"vole/internal/kit"
	"vole/internal/module"
	"vole/internal/shell"
)

// 每轮巡检结果写进 Board；同一个进程（PID + 启动时间）只通知一次，PID 被复用成新进程时照样通知。
func TestAlertsNotifyOnce(t *testing.T) {
	board := &runaway.Board{}
	a := &shell.Alerts{Board: board, Notice: func(s runaway.Suspect) (string, string) { return s.Name + " 失控", s.Script }}
	mods := []module.Module{soon.New("status", "状态", kit.Olive())}
	s := shell.NewShell(shell.Options{Name: "Vole", Modules: mods, DefaultID: "status", Alerts: a}, func(fn func()) { fn() })
	var sent []string
	s.SetNotify(func(id, title, body string) { sent = append(sent, id+"|"+title+"|"+body) })

	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	py := runaway.Suspect{Proc: procs.Proc{PID: 4100, Name: "python3", Script: "train.py", Started: t0}, Runaway: true}
	shell.OnReport(s, runaway.Report{Suspects: []runaway.Suspect{py}})
	shell.OnReport(s, runaway.Report{Suspects: []runaway.Suspect{py}}) // 下一轮还在：不再通知
	if len(sent) != 1 || sent[0] != "vole-runaway-4100|python3 失控|train.py" {
		t.Fatalf("%q", sent)
	}
	if len(board.Report().Suspects) != 1 {
		t.Fatal("结果应写进 Board")
	}
	reused := py
	reused.Started = t0.Add(time.Hour) // 同一个 PID 换成了新进程
	shell.OnReport(s, runaway.Report{Suspects: []runaway.Suspect{reused}})
	if len(sent) != 2 {
		t.Fatalf("PID 复用成新进程要再通知：%q", sent)
	}
	// 通知 ID 能解析回 PID（点通知时定位用），别的通知不认
	if pid, ok := shell.NotificationPID("vole-runaway-4100"); !ok || pid != 4100 {
		t.Fatal("解析通知 ID")
	}
	if _, ok := shell.NotificationPID("other-1"); ok {
		t.Fatal("别的通知不认")
	}
	// 关掉提醒：清空结果
	s.SetAlerts(false)
	if len(board.Report().Suspects) != 0 {
		t.Fatal("关掉提醒应清空")
	}
}
