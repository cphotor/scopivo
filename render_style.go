package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var widthCond = func() *runewidth.Condition {
	c := runewidth.NewCondition()
	c.EastAsianWidth = false
	c.StrictEmojiNeutral = true
	return c
}()

// textWidth measures terminal cells without CJK ambiguous-width doubling, so
// symbols such as ● · … █ always count as one cell like in Strata.
func textWidth(s string) int { return widthCond.StringWidth(s) }
func runeWidth(r rune) int   { return widthCond.RuneWidth(r) }

type uiTheme struct {
	name   string
	bg     string
	text   string
	panel  string
	border string
	accent string
	blue   string
	amber  string
	red    string
	gray   string
	dim    string
}

func themeByName(name string) uiTheme {
	if name == "light" {
		return uiTheme{
			name: "light", bg: "#f5f7f7", text: "#17201d", panel: "#ffffff",
			border: "#c5cfd2", accent: "#0c8a60", blue: "#2f6fcf",
			amber: "#9a6b00", red: "#c0392b", gray: "#6f6f6f", dim: "#5a666b",
		}
	}
	return uiTheme{
		name: "dark", bg: "#0e1113", text: "#eef1f3", panel: "#161a1d",
		border: "#2c343a", accent: "#34d399", blue: "#5aa9ff",
		amber: "#f5c56b", red: "#f28b82", gray: "#59636b", dim: "#8e979f",
	}
}

type painter struct {
	th    uiTheme
	color bool
}

func (p painter) st(text, color string, bold bool) string {
	if !p.color || text == "" {
		return text
	}
	st := lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Background(lipgloss.Color(p.th.bg))
	if bold {
		st = st.Bold(true)
	}
	return st.Render(text)
}

func (p painter) pad(s string, width int) string {
	w := lipgloss.Width(s)
	if w < width {
		s += p.st(strings.Repeat(" ", width-w), p.th.text, false)
	}
	return s
}

func fitText(s string, width int, ellipsis string) string {
	if width <= 0 {
		return ""
	}
	if textWidth(s) <= width {
		return s
	}
	ew := textWidth(ellipsis)
	if ew > width {
		ellipsis = ""
		ew = 0
	}
	limit := width - ew
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runeWidth(r)
		if w+rw > limit {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + ellipsis
}

func padRight(s string, width int) string {
	if w := textWidth(s); w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

func padLeft(s string, width int) string {
	if w := textWidth(s); w < width {
		return strings.Repeat(" ", width-w) + s
	}
	return s
}

func commaInt(neg bool, digits string) string {
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func fmtComma(v *float64, digits int) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return "--"
	}
	s := strconv.FormatFloat(*v, 'f', digits, 64)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	parts := strings.SplitN(s, ".", 2)
	out := commaInt(neg, parts[0])
	if len(parts) == 2 {
		out += "." + parts[1]
	}
	return out
}

func fmtUnit(v *float64, digits int, unit string) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return "--" + unit
	}
	return fmtComma(v, digits) + unit
}

func kTokens(v *float64) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return "--"
	}
	if *v >= 1024 {
		return fmt.Sprintf("%.0fK", *v/1024)
	}
	return fmt.Sprintf("%.0f", *v)
}

func shortGPU(name string) string {
	if name == "" {
		return ""
	}
	for _, prefix := range []string{"NVIDIA GeForce ", "NVIDIA ", "AMD Radeon ", "AMD ", "Intel(R) ", "Intel "} {
		if strings.HasPrefix(name, prefix) {
			name = strings.TrimPrefix(name, prefix)
		}
	}
	return name
}

func stateColor(th uiTheme, state string) string {
	switch state {
	case "Reading":
		return th.blue
	case "Generating":
		return th.accent
	case "Queued":
		return th.amber
	case "Error":
		return th.red
	}
	return th.text
}

func sparkValues(values []*float64, width int, glyphs string, lo, hi *float64) string {
	if width <= 0 {
		return ""
	}
	vals := values
	if len(vals) > width {
		vals = vals[len(vals)-width:]
	}
	var present []float64
	for _, v := range vals {
		if v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) {
			present = append(present, *v)
		}
	}
	if len(present) == 0 {
		return strings.Repeat(" ", width)
	}
	low, high := present[0], present[0]
	for _, v := range present[1:] {
		if v < low {
			low = v
		}
		if v > high {
			high = v
		}
	}
	if lo != nil {
		low = *lo
	}
	if hi != nil {
		high = *hi
	}
	if high-low < 1e-9 {
		high = low + 1.0
	}
	ramp := []rune("▁▂▃▄▅▆▇█")
	if glyphs == "ascii" {
		ramp = []rune(".:-=+*#@")
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", width-len(vals)))
	for _, v := range vals {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
			b.WriteByte(' ')
			continue
		}
		f := (*v - low) / (high - low)
		idx := int(f * 7.999)
		if idx < 0 {
			idx = 0
		}
		if idx > 7 {
			idx = 7
		}
		b.WriteRune(ramp[idx])
	}
	return b.String()
}

func splitBar(frac *float64, width int) (n int, valid bool) {
	if frac == nil || math.IsNaN(*frac) || math.IsInf(*frac, 0) {
		return 0, false
	}
	f := *frac
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	n = int(math.Round(f * float64(width)))
	if n < 0 {
		n = 0
	}
	if n > width {
		n = width
	}
	return n, true
}

// paintBar draws a Strata-style meter: filled cells in color, track in gray.
func paintBar(p painter, frac *float64, width int, glyphs string, color string) string {
	if width <= 0 {
		return ""
	}
	full, hollow := "█", "░"
	if glyphs == "ascii" {
		full, hollow = "#", "."
	}
	n, valid := splitBar(frac, width)
	if !valid {
		return p.st(strings.Repeat(hollow, width), p.th.gray, false)
	}
	return p.st(strings.Repeat(full, n), color, false) + p.st(strings.Repeat(hollow, width-n), p.th.gray, false)
}

func scaledSeries(snap Snapshot, key string, scale float64) []*float64 {
	raw := snap.History[key]
	out := make([]*float64, len(raw))
	for i, v := range raw {
		if v != nil {
			x := *v
			if scale != 1.0 {
				x = x / scale
			}
			out[i] = fptr(x)
		}
	}
	return out
}

func sparkHistory(snap Snapshot, key string, scale float64, width int, glyphs string, lo, hi *float64) string {
	return sparkValues(scaledSeries(snap, key, scale), width, glyphs, lo, hi)
}

func localClock(t float64) string {
	if t <= 0 {
		return "--:--:--"
	}
	return time.Unix(int64(t), 0).Local().Format("15:04:05")
}
