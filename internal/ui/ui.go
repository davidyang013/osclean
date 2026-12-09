package ui

import (
	"fmt"
	"os"
	"strings"
)

var colorEnabled = true

// Init 根据 TTY 和 NO_COLOR 决定是否着色。
func Init() {
	if os.Getenv("NO_COLOR") != "" {
		colorEnabled = false
		return
	}
	fi, err := os.Stdout.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		colorEnabled = false
	}
}

func paint(code, s string) string {
	if !colorEnabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func Bold(s string) string   { return paint("1", s) }
func Dim(s string) string    { return paint("2", s) }
func Red(s string) string    { return paint("31", s) }
func Green(s string) string  { return paint("32", s) }
func Yellow(s string) string { return paint("33", s) }
func Blue(s string) string   { return paint("34", s) }
func Cyan(s string) string   { return paint("36", s) }
func Gray(s string) string   { return paint("90", s) }

// FormatBytes 以二进制单位格式化（macOS 磁盘工具使用十进制，这里用 GiB 更贴近实际占用）。
func FormatBytes(b int64) string {
	if b < 0 {
		b = 0
	}
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 5; n /= unit {
		div *= unit
		exp++
	}
	suffix := "KMGTPE"
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), suffix[exp])
}

// FormatBytesShort 用于对齐的短格式。
func FormatBytesShort(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 5; n /= unit {
		div *= unit
		exp++
	}
	suffix := "KMGTPE"
	return fmt.Sprintf("%.1f %c", float64(b)/float64(div), suffix[exp])
}

// Width 计算显示宽度，中日韩字符按 2 计。
func Width(s string) int {
	w := 0
	for _, r := range s {
		w += RuneWidth(r)
	}
	return w
}

// RuneWidth 返回单个字符的终端显示宽度。
func RuneWidth(r rune) int {
	if r == 0 {
		return 0
	}
	if r < 32 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if r < 127 {
		return 1
	}
	if isWide(r) {
		return 2
	}
	if r < 0x300 {
		return 1
	}
	// 组合符号
	if (r >= 0x300 && r <= 0x36f) || (r >= 0x1ab0 && r <= 0x1aff) || (r >= 0x20d0 && r <= 0x20ff) || (r >= 0xfe20 && r <= 0xfe2f) {
		return 0
	}
	return 1
}

func isWide(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115f,
		r >= 0x2e80 && r <= 0x303e,
		r >= 0x3041 && r <= 0x33ff,
		r >= 0x3400 && r <= 0x4dbf,
		r >= 0x4e00 && r <= 0x9fff,
		r >= 0xa000 && r <= 0xa4cf,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return true
	}
	return false
}

// Pad 右侧补空格到指定显示宽度。
func Pad(s string, w int) string {
	d := w - Width(s)
	if d <= 0 {
		return s
	}
	return s + strings.Repeat(" ", d)
}

// PadLeft 左侧补空格。
func PadLeft(s string, w int) string {
	d := w - Width(s)
	if d <= 0 {
		return s
	}
	return strings.Repeat(" ", d) + s
}

// Truncate 按显示宽度截断并加省略号。
func Truncate(s string, w int) string {
	if Width(s) <= w {
		return s
	}
	if w <= 1 {
		return "…"
	}
	var b strings.Builder
	cur := 0
	for _, r := range s {
		rw := RuneWidth(r)
		if cur+rw > w-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	b.WriteString("…")
	return b.String()
}

// Bar 生成一个简单进度条，用于 analyze。
func Bar(v, max int64, width int) string {
	if max <= 0 || width <= 0 {
		return ""
	}
	n := int(float64(v) / float64(max) * float64(width))
	if n < 1 && v > 0 {
		n = 1
	}
	if n > width {
		n = width
	}
	return strings.Repeat("█", n) + strings.Repeat("·", width-n)
}

// Rule 打印分隔线。
func Rule(w int) string {
	if w <= 0 {
		w = 60
	}
	return Dim(strings.Repeat("─", w))
}

// Section 打印分组标题。
func Section(s string) string {
	return "\n" + Bold(Cyan(s))
}
