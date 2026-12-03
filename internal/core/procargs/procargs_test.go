package procargs

import (
	"encoding/binary"
	"os"
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	var b []byte
	b = binary.LittleEndian.AppendUint32(b, 3)
	b = append(b, "/usr/bin/python3\x00\x00\x00\x00"...)                 // 路径后面补 NUL 对齐
	b = append(b, "python3\x00train.py\x00--lr=1\x00"...)                // 3 个参数
	b = append(b, "PWD=/Users/a/My Proj\x00CLAUDECODE=1\x00\x00junk"...) // 环境变量，空串结束
	a, err := parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if a.Exe != "/usr/bin/python3" || !slices.Equal(a.Argv, []string{"python3", "train.py", "--lr=1"}) {
		t.Fatalf("%+v", a)
	}
	if a.Getenv("PWD") != "/Users/a/My Proj" || a.Getenv("CLAUDECODE") != "1" || a.Getenv("NOPE") != "" || len(a.Env) != 2 {
		t.Fatalf("%+v", a.Env)
	}
	if _, err := parse([]byte{1}); err == nil {
		t.Fatal("太短应报错")
	}
}

// 读自己：参数和 os.Args 一样。
func TestReadSelf(t *testing.T) {
	a, err := Read(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.Argv, os.Args) {
		t.Fatalf("%q != %q", a.Argv, os.Args)
	}
	if a.Getenv("HOME") != os.Getenv("HOME") {
		t.Fatal("环境变量没读对")
	}
}

func TestScript(t *testing.T) {
	for _, c := range []struct {
		argv         []string
		cwd          string
		display, key string
	}{
		{[]string{"/opt/homebrew/bin/python3", "train.py"}, "/Users/a/proj", "train.py", "/Users/a/proj/train.py"},
		{[]string{"Python", "-u", "-X", "utf8", "/Users/a/x/serve.py", "--port", "1"}, "/", "serve.py", "/Users/a/x/serve.py"},
		{[]string{"python3.12", "-m", "http.server", "8000"}, "/tmp", "-m http.server", "-m http.server"},
		{[]string{"python3", "-c", "while True: pass"}, "/tmp", "-c while True: pass", "-c while True: pass"},
		{[]string{"node", "--require", "ts-node/register", "src/index.ts"}, "/w", "index.ts", "/w/src/index.ts"},
		{[]string{"/bin/bash", "./loop.sh"}, "/w", "loop.sh", "/w/loop.sh"},
		{[]string{"python3"}, "/w", "", ""},                                       // 交互式
		{[]string{"/Applications/X.app/Contents/MacOS/X", "a.txt"}, "/w", "", ""}, // 不是解释器
		{[]string{"python3", "-u"}, "/w", "", ""},
	} {
		d, k := Script(c.argv, c.cwd)
		if d != c.display || k != c.key {
			t.Errorf("%q：%q %q；want %q %q", c.argv, d, k, c.display, c.key)
		}
	}
	long := "x = 1; " + string(make([]byte, 0)) + "while True: x += 1  # 一段很长很长很长很长的代码"
	if d, _ := Script([]string{"python3", "-c", long}, ""); len([]rune(d)) > 44 {
		t.Fatalf("代码应截短：%q", d)
	}
}
