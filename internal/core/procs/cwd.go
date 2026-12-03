package procs

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
)

// Cwd 查进程的工作目录（lsof -a -p PID -d cwd -Fn）。只能查当前用户自己的进程；查不到时为空。
// lsof 一次几十毫秒，只在需要时（「为什么在运行」、发现可疑进程）查。
func Cwd(ctx context.Context, pid int) string {
	out, _ := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	return parseCwd(out)
}

// parseCwd 解析 lsof -F 的输出：p<pid>、f<fd>、n<路径> 各占一行，取 cwd 那条的 n。
func parseCwd(out []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(out))
	cwd := false
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "f"):
			cwd = line == "fcwd"
		case cwd && strings.HasPrefix(line, "n"):
			return line[1:]
		}
	}
	return ""
}
