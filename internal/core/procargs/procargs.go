// Package procargs 读进程的命令行参数和环境变量（sysctl kern.procargs2，只能读当前用户自己的进程），
// 并从命令行里认出「在跑哪个脚本」，比如 python3 train.py → train.py。纯 Go，不依赖 UI。
package procargs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Args 是一个进程的启动参数。
type Args struct {
	Exe  string   // 可执行文件路径（内核记录的，可能是相对路径）
	Argv []string // argv[0] 起的全部参数
	Env  []string // KEY=VALUE
}

// Read 读 pid 的参数和环境变量。别的用户的进程、已经退出的进程读不到，返回错误。
func Read(pid int) (Args, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return Args{}, err
	}
	return parse(b)
}

// parse 解析 kern.procargs2 的布局：int32 argc，可执行文件路径（以 NUL 结尾，后面补 NUL 对齐），
// argc 个以 NUL 结尾的参数，再往后是以 NUL 结尾的环境变量，遇到空串结束。
func parse(b []byte) (Args, error) {
	if len(b) < 4 {
		return Args{}, errors.New("procargs: too short")
	}
	argc := int(binary.LittleEndian.Uint32(b[:4]))
	rest := b[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return Args{}, errors.New("procargs: no exec path")
	}
	a := Args{Exe: string(rest[:i])}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 { // 跳过对齐用的 NUL
		rest = rest[1:]
	}
	next := func() (string, bool) {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			if len(rest) == 0 {
				return "", false
			}
			s := string(rest)
			rest = nil
			return s, true
		}
		s := string(rest[:j])
		rest = rest[j+1:]
		return s, true
	}
	for range argc {
		s, ok := next()
		if !ok {
			break
		}
		a.Argv = append(a.Argv, s)
	}
	for {
		s, ok := next()
		if !ok || s == "" {
			break
		}
		a.Env = append(a.Env, s)
	}
	return a, nil
}

// Getenv 取环境变量的值；没有时为空。
func (a Args) Getenv(key string) string {
	for _, kv := range a.Env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}

// interpreters 是「后面跟着脚本」的程序（按可执行文件名，去掉版本号后缀后比较）。
var interpreters = map[string]bool{
	"python": true, "node": true, "ruby": true, "perl": true, "php": true, "bun": true, "deno": true,
	"sh": true, "bash": true, "zsh": true, "fish": true, "osascript": true, "java": true, "lua": true, "Rscript": true,
}

// isInterpreter 认 python3、python3.12、Python（framework 里的）这类名字。
func isInterpreter(name string) bool {
	n := strings.TrimRight(name, "0123456789.")
	return interpreters[n] || interpreters[strings.ToLower(n)]
}

// optsWithValue 是解释器后面「带一个值」的选项，值不是脚本（python -X utf8、node --require x 等）。
var optsWithValue = map[string]bool{"-X": true, "-W": true, "-Q": true, "--require": true, "-r": true, "--import": true, "--loader": true, "-cp": true, "-classpath": true}

// Script 从参数里认出在跑什么：
//   - python3 train.py → 显示 "train.py"，key 是脚本的绝对路径（相对路径按 cwd 补全）；
//   - python3 -m http.server → "-m http.server"；python3 -c "…" → "-c …"（代码截短）；
//   - 不是解释器的程序（或解释器后面没有脚本）→ 空。
//
// key 和可执行文件路径一起用来识别「同一个命令」（忽略列表用它，不按 PID）。
func Script(argv []string, cwd string) (display, key string) {
	if len(argv) < 2 || !isInterpreter(filepath.Base(argv[0])) {
		return "", ""
	}
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-m" && i+1 < len(argv):
			return "-m " + argv[i+1], "-m " + argv[i+1]
		case a == "-c" || a == "-e" || a == "--eval":
			code := ""
			if i+1 < len(argv) {
				code = strings.Join(strings.Fields(argv[i+1]), " ")
			}
			short := code
			if r := []rune(short); len(r) > 40 {
				short = string(r[:40]) + "…"
			}
			return strings.TrimSpace(a + " " + short), a + " " + code
		case optsWithValue[a]:
			i++
		case strings.HasPrefix(a, "-"):
		default:
			p := a
			if !filepath.IsAbs(p) && cwd != "" {
				p = filepath.Join(cwd, p)
			}
			return filepath.Base(a), filepath.Clean(p)
		}
	}
	return "", ""
}
