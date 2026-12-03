package statusui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"vole/internal/core/runaway"
	"vole/internal/i18n"
)

// MinutesText 把持续时长写成「12 分钟」「1 小时 5 分钟」（不到 1 分钟按 1 分钟）。
func MinutesText(d time.Duration) string {
	m := max(int(d.Minutes()), 1)
	if m < 60 {
		return i18n.Tf("%d 分钟", m)
	}
	if m%60 == 0 {
		return i18n.Tf("%d 小时", m/60)
	}
	return i18n.Tf("%d 小时 %d 分钟", m/60, m%60)
}

// CoresText 把 CPU 百分比写成核数：250% → "2.5"，200% → "2"。
func CoresText(cpu float64) string {
	c := math.Round(cpu/10) / 10
	if c == math.Trunc(c) {
		return fmt.Sprintf("%.0f", c)
	}
	return fmt.Sprintf("%.1f", c)
}

// SuspectTags 是可疑进程的标签：「失控 12 分钟」「孤儿」（两条都中时两个都有）。
func SuspectTags(s runaway.Suspect, now time.Time) []string {
	var tags []string
	if s.Runaway {
		tags = append(tags, i18n.Tf("失控 %s", MinutesText(s.For(now))))
	}
	if s.Orphan {
		tags = append(tags, i18n.T("孤儿"))
	}
	return tags
}

// ShortTag 是窄地方用的短标签：「失控」或「孤儿」。
func ShortTag(s runaway.Suspect) string {
	switch {
	case s.Runaway:
		return i18n.T("失控")
	case s.Orphan:
		return i18n.T("孤儿")
	}
	return ""
}

// SuspectName 是可疑进程的名字，带上在跑的脚本：「python3 · train.py」。
func SuspectName(s runaway.Suspect) string {
	if s.Script == "" {
		return s.Name
	}
	return s.Name + " · " + s.Script
}

// SuspectLauncher 是「由谁拉起」的说明；孤儿进程要说明拉起它的程序已经退出。
func SuspectLauncher(s runaway.Suspect) string {
	switch {
	case s.Launcher != "" && s.Orphan:
		return i18n.Tf("由 %s 启动（它已退出）", s.Launcher)
	case s.Launcher != "":
		return i18n.Tf("由 %s 启动", s.Launcher)
	case s.Orphan:
		return i18n.T("拉起它的程序已退出")
	}
	return ""
}

// Notice 是系统通知的标题和正文：
// 「python3 已持续 12 分钟占用 2 个核」/「train.py · 由 Claude Code 启动 · ~/proj」。
func Notice(s runaway.Suspect, now time.Time, home string) (title, body string) {
	title = i18n.Tf("%s 已持续 %s占用 %s 个核", s.Name, MinutesText(s.For(now)), CoresText(s.CPU))
	var parts []string
	if s.Script != "" {
		parts = append(parts, s.Script)
	}
	if l := SuspectLauncher(s); l != "" {
		parts = append(parts, l)
	}
	if s.Cwd != "" {
		parts = append(parts, ShortHome(s.Cwd, home))
	}
	return title, strings.Join(parts, " · ")
}

// ShortHome 把家目录写成 ~。
func ShortHome(p, home string) string {
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + p[len(home):]
	}
	return p
}

// AlertText 是面板顶部、菜单栏图标提示里的一句话：「发现 2 个失控进程」。
func AlertText(n int) string { return i18n.Tf("发现 %d 个失控进程", n) }
