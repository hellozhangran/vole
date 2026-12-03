package statusui

import (
	"testing"
	"time"

	"vole/internal/core/procs"
	"vole/internal/core/runaway"
)

func TestRunawayTexts(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Second: "1 分钟", 12 * time.Minute: "12 分钟", 2 * time.Hour: "2 小时", 65 * time.Minute: "1 小时 5 分钟"} {
		if got := MinutesText(d); got != want {
			t.Errorf("%v：%q", d, got)
		}
	}
	for cpu, want := range map[float64]string{200: "2", 250: "2.5", 104: "1", 96: "1"} {
		if got := CoresText(cpu); got != want {
			t.Errorf("%v：%q", cpu, got)
		}
	}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	s := runaway.Suspect{Proc: procs.Proc{Name: "python3", Script: "train.py", CPU: 200}, Runaway: true, Orphan: true,
		Since: now.Add(-12 * time.Minute), Cwd: "/Users/a/proj", Launcher: "Claude Code"}
	title, body := Notice(s, now, "/Users/a")
	if title != "python3 已持续 12 分钟占用 2 个核" || body != "train.py · 由 Claude Code 启动（它已退出） · ~/proj" {
		t.Fatalf("%q / %q", title, body)
	}
	if tags := SuspectTags(s, now); len(tags) != 2 || tags[0] != "失控 12 分钟" || tags[1] != "孤儿" {
		t.Fatalf("%q", tags)
	}
	s.Launcher, s.Script, s.Cwd = "", "", ""
	if _, body := Notice(s, now, "/Users/a"); body != "拉起它的程序已退出" {
		t.Fatalf("%q", body)
	}
	if SuspectName(s) != "python3" || AlertText(2) != "发现 2 个失控进程" {
		t.Fatal("名字 / 提醒")
	}
}
