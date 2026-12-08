package fleet

import (
	"fmt"
	"strings"
	"testing"
)

// 2026-11-22 九家派活实测：逐字输出的回复被切成两三个字一行、转圈的每一帧都进了回复。
// 屏幕还原后，读到的是最后的画面。

func screenText(t *testing.T, cols, rows int, chunks ...string) string {
	t.Helper()
	sc := newTermScreen(cols, rows)
	defer sc.close()
	for _, c := range chunks {
		sc.write([]byte(c))
	}
	var out []string
	for _, l := range sc.lines() {
		if strings.TrimSpace(l) != "" {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return strings.Join(out, "\n")
}

func TestScreenJoinsStreamedChinese(t *testing.T) {
	// Codex / OpenCode 的写法：每来几个字就把光标挪到行尾接着写
	got := screenText(t, 80, 10,
		"\x1b[2;1H• 截至", "\x1b[2;7H11月20日，A", "\x1b[2;18H股明显", "\x1b[2;24H走弱")
	if got != "• 截至11月20日，A股明显走弱" {
		t.Fatalf("streamed line = %q", got)
	}
}

func TestScreenKeepsOnlyLastSpinnerFrame(t *testing.T) {
	var chunks []string
	for i, f := range []string{"✻", "✶", "·", "✢", "*"} {
		chunks = append(chunks, fmt.Sprintf("\x1b[1;1H\x1b[2K%s thinking %d", f, i))
	}
	chunks = append(chunks, "\x1b[1;1H\x1b[2K● 上证指数收于 3533.79 点")
	got := screenText(t, 80, 5, chunks...)
	if got != "● 上证指数收于 3533.79 点" {
		t.Fatalf("screen = %q", got)
	}
}

func TestScreenKeepsScrolledOffLines(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&b, "第 %d 行\r\n", i)
	}
	got := screenText(t, 40, 4, b.String())
	if !strings.HasPrefix(got, "第 1 行\n第 2 行") || !strings.HasSuffix(got, "第 12 行") {
		t.Fatalf("scrollback lost: %q", got)
	}
}

func TestScreenSurvivesTerminalQueries(t *testing.T) {
	// 程序问光标位置 / 设备属性：模拟器要应答，没人读也不能卡住后面的输出
	got := screenText(t, 40, 4, "\x1b[6n\x1b[c\x1b[6n", "ok")
	if got != "ok" {
		t.Fatalf("screen = %q", got)
	}
}

func TestReadTextUsesScreen(t *testing.T) {
	s := newSession("t", "tok", sessionSpec{}, nil)
	s.screen = newTermScreen(80, 6)
	defer s.screen.close()
	s.appendOutput([]byte("\x1b[1;1H⠋ 1\x1b[1;1H⠙ 2\x1b[1;1H\x1b[2K答案是"))
	s.appendOutput([]byte("\x1b[1;7H四十二"))
	if got := s.ReadText(10); got != "答案是四十二" {
		t.Fatalf("ReadText = %q", got)
	}
	if got := s.Info().Preview; got != "答案是四十二" {
		t.Fatalf("Preview = %q", got)
	}
}

func TestAnswerKeepsOnlyReply(t *testing.T) {
	b := &BridgeSession{
		seen:       map[string]bool{"permissions: YOLO mode": true},
		promptHead: "分析一下A股市场情况",
		promptText: "分析一下A股市场情况，200字以内。只需回答，不要修改任何文件。",
		cwd:        `E:\work\demo-repo`,
	}
	screen := strings.Join([]string{
		"permissions: YOLO mode",
		"分析一下A股市场情况，200字以内。",
		"只需回答，不要修改任何文件。",
		`● Web Search("A股 上证指数")`,
		"⎿  Did 1 search in 7s",
		"• Searched the web for A股 收盘",
		"♦ Explored 3 fetches",
		"● 截至11月20日，上证指数收在3533.79点。    10:33 PM",
		"3500点能不能守住是短期的关键。",
		"✻ Sautéed for 21s · done 22:33",
		"❯ 查一下资金面和政策面的情况",
		`GPT-6-Luna xhigh · E:\work\demo-repo · 分析A股`,
	}, "\n")
	want := "● 截至11月20日，上证指数收在3533.79点。\n3500点能不能守住是短期的关键。"
	if got := b.answer(screen); got != want {
		t.Fatalf("answer = %q", got)
	}
}
