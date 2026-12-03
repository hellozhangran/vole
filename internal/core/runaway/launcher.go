package runaway

import (
	"strings"

	"vole/internal/core/procargs"
	"vole/internal/core/procs"
)

// tool 是认识的「会拉起脚本的程序」：AI 编程工具排在终端前面（终端 → zsh → claude → python 要报 Claude Code）。
type tool struct {
	name  string
	match func(path string) bool
}

func pathHas(parts ...string) func(string) bool {
	return func(p string) bool {
		lp := strings.ToLower(p)
		for _, s := range parts {
			if strings.Contains(lp, strings.ToLower(s)) {
				return true
			}
		}
		return false
	}
}

func baseIs(names ...string) func(string) bool {
	return func(p string) bool {
		b := p[strings.LastIndex(p, "/")+1:]
		for _, n := range names {
			if b == n {
				return true
			}
		}
		return false
	}
}

// aiTools 按父进程链上可执行文件的路径认。Claude Code 原生安装的可执行文件名是版本号（~/.local/share/claude/versions/2.x），按目录认。
var aiTools = []tool{
	{"Claude Code", func(p string) bool {
		return baseIs("claude")(p) || pathHas("/claude/versions/", "@anthropic-ai/claude-code")(p)
	}},
	{"Codex", func(p string) bool { return baseIs("codex")(p) || pathHas("/Codex.app/", "@openai/codex")(p) }},
	{"Cursor", pathHas("/Cursor.app/")},
	{"Windsurf", pathHas("/Windsurf.app/")},
	{"VS Code", pathHas("/Visual Studio Code.app/", "/Code.app/")},
	{"Zed", pathHas("/Zed.app/")},
	{"Paseo", pathHas("paseo")},
	{"Claude", pathHas("/Claude.app/")},
	{"ChatGPT", pathHas("/ChatGPT.app/")},
	{"Xcode", pathHas("/Xcode.app/")},
}

// terminals 是终端类 app：链上没有 AI 工具时，报是在哪个终端里跑的。
var terminals = []tool{
	{"Terminal", pathHas("/Terminal.app/")},
	{"iTerm", pathHas("/iTerm.app/")},
	{"Ghostty", pathHas("/Ghostty.app/")},
	{"WezTerm", pathHas("/WezTerm.app/")},
	{"Warp", pathHas("/Warp.app/")},
	{"Otty", pathHas("/Otty.app/")},
	{"Alacritty", pathHas("/Alacritty.app/")},
	{"kitty", pathHas("/kitty.app/")},
	{"tmux", baseIs("tmux")},
}

// envHints 是进程继承下来的环境变量里能认出的工具。父进程已经退出（孤儿）时只能靠它。
var envHints = []struct {
	key, value, name string // value 为空 = 只要有这个变量
}{
	{"CLAUDECODE", "", "Claude Code"},
	{"CODEX_MANAGED_BY_NPM", "", "Codex"},
	{"CURSOR_TRACE_ID", "", "Cursor"},
	{"__CFBundleIdentifier", "com.todesktop.230313mzl4w4u92", "Cursor"},
	{"__CFBundleIdentifier", "com.microsoft.VSCode", "VS Code"},
	{"__CFBundleIdentifier", "com.anthropic.claudefordesktop", "Claude"},
	{"__CFBundleIdentifier", "com.openai.chat", "ChatGPT"},
	{"TERM_PROGRAM", "vscode", "VS Code"},
	{"TERM_PROGRAM", "Apple_Terminal", "Terminal"},
	{"TERM_PROGRAM", "iTerm.app", "iTerm"},
	{"TERM_PROGRAM", "ghostty", "Ghostty"},
	{"TERM_PROGRAM", "WezTerm", "WezTerm"},
	{"TERM_PROGRAM", "WarpTerminal", "Warp"},
	{"TERM_PROGRAM", "tmux", "tmux"},
}

// Identify 认出进程是由谁拉起的：
//  1. 父进程链（近的在前）上第一个认识的 AI 工具；
//  2. 环境变量里的线索（孤儿进程的父进程已经不在了，只能靠它）；
//  3. 链上第一个终端；
//  4. 链上最近的 .app；最后是最近的父进程名。都没有（孤儿且没线索）时为空。
func Identify(chain []procs.Ancestor, a procargs.Args) string {
	alive := chain[:0:0]
	for _, c := range chain {
		if c.PID != 1 {
			alive = append(alive, c)
		}
	}
	if name := firstMatch(alive, aiTools); name != "" {
		return name
	}
	for _, h := range envHints {
		if v := a.Getenv(h.key); v != "" && (h.value == "" || v == h.value) {
			return h.name
		}
	}
	if name := firstMatch(alive, terminals); name != "" {
		return name
	}
	for _, c := range alive {
		if app := procs.AppName(procs.AppBundle(c.Path)); app != "" {
			return app
		}
	}
	if len(alive) > 0 {
		return alive[0].Name
	}
	return ""
}

func firstMatch(chain []procs.Ancestor, tools []tool) string {
	for _, c := range chain {
		for _, t := range tools {
			if c.Path != "" && t.match(c.Path) {
				return t.name
			}
		}
	}
	return ""
}
