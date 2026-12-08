package fleet

import (
	"io"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/vt"
)

// screenScrollback 是屏幕还原保留的滚出行数：够装下一轮很长的回复。
const screenScrollback = 2000

// termScreen 把终端输出字节还原成屏幕上真正看得到的字。
//
// TUI 靠移动光标一小块一小块地重画：逐字输出的回复、转圈、计数器在字节流里是成百上千个碎片。
// 只删控制序列（StripANSI）得到的是这些碎片的流水账，不是屏幕——回复会被切成两三个字一行，
// 转圈的每一帧都留下来。这里用终端模拟器按光标位置落字，读的是最后的画面加滚出去的历史。
type termScreen struct {
	emu *vt.Emulator
}

func newTermScreen(cols, rows int) *termScreen {
	emu := vt.NewEmulator(cols, rows)
	emu.SetScrollbackSize(screenScrollback)
	// 程序查询终端（光标位置、设备属性）时模拟器会把应答写进一条管道；没人读走，下一次 Write 就卡死
	go func() { _, _ = io.Copy(io.Discard, emu) }()
	return &termScreen{emu: emu}
}

// write 喂进一段输出。模拟器内部出错（上游库还是 0.x）不该拖垮终端本身，吞掉。
func (t *termScreen) write(p []byte) {
	defer func() { _ = recover() }()
	_, _ = t.emu.Write(p)
}

func (t *termScreen) resize(cols, rows int) {
	defer func() { _ = recover() }()
	t.emu.Resize(cols, rows)
}

func (t *termScreen) close() { _ = t.emu.Close() }

// lines 返回滚出去的历史加当前画面，一行屏幕一行字（行尾空白去掉，空行保留）。
// 全屏程序用的备用屏没有历史：只有当前画面。
func (t *termScreen) lines() (out []string) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	if !t.emu.IsAltScreen() {
		if sb := t.emu.Scrollback(); sb != nil {
			for _, l := range sb.Lines() {
				out = append(out, strings.TrimRight(l.String(), " "))
			}
		}
	}
	for _, l := range strings.Split(t.emu.String(), "\n") {
		out = append(out, strings.TrimRight(l, " \r"))
	}
	return out
}

// wordSig 是当前画面里的字（字母、数字、汉字），不含图形块、框线、转圈符和空白。
// 两次相同 = 画面上只有装饰在动（豆包欢迎页的动画标志），没有新内容。
func (t *termScreen) wordSig() (sig string) {
	defer func() {
		if recover() != nil {
			sig = ""
		}
	}()
	var b strings.Builder
	for _, r := range t.emu.String() {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
