package settings

import (
	"testing"

	store "vole/internal/core/settings"
)

// 「失控进程提醒」：默认开；关掉写进设置并通知外壳停止巡检；已忽略的命令列出来，可以取消忽略。
func TestRunawayAlertsRow(t *testing.T) {
	skipUnlessChinese(t)
	h := newHarness(t, Login{})
	py := store.Command{Path: "/opt/homebrew/bin/python3", Script: "/Users/a/proj/train.py"}
	inline := store.Command{Path: "/usr/bin/python3", Script: "-c while True: pass"}
	if _, err := store.Update(h.path, func(s *store.Settings) { s.Ignored = []store.Command{py, inline} }); err != nil {
		t.Fatal(err)
	}
	var calls []bool
	h.p.o.Alerts = func(on bool) { calls = append(calls, on) }
	h.p.Open()
	h.tt.Frame()
	h.want("失控进程提醒", "已忽略的命令", "python3 · train.py", "python3 -c while True: pass")
	h.snapshot("runaway-settings")

	h.click("失控进程提醒开关")
	if s, _ := store.Load(h.path); !s.RunawayOff || len(calls) != 1 || calls[0] {
		t.Fatalf("关掉应写进设置并通知外壳：%+v %v", s, calls)
	}
	h.click("失控进程提醒开关")
	if s, _ := store.Load(h.path); s.RunawayOff || calls[1] != true {
		t.Fatal("再打开")
	}
	// 取消忽略：从设置里去掉，列表跟着少一行；别的设置（语言）不动
	h.click("English")
	h.click("取消忽略 python3 · train.py")
	s, _ := store.Load(h.path)
	if s.IsIgnored(py) || !s.IsIgnored(inline) || s.Lang != "en" {
		t.Fatalf("%+v", s)
	}
	if h.tt.HasText("python3 · train.py") {
		t.Fatal("列表应少一行")
	}
}

func TestCommandText(t *testing.T) {
	for c, want := range map[store.Command]string{
		{Path: "/a/node"}: "node",
		{Path: "/a/python3", Script: "/w/x/serve.py"}:  "python3 · serve.py",
		{Path: "/a/python3", Script: "-m http.server"}: "python3 -m http.server",
	} {
		if got := commandText(c); got != want {
			t.Errorf("%+v：%q", c, got)
		}
	}
}
