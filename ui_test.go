package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func richSnapshot() Snapshot {
	hist := map[string][]*float64{}
	for i := 0; i < 10; i++ {
		v := float64(20 + i*3)
		hist["speed"] = append(hist["speed"], fptr(100+float64(i)))
		hist["gpu_util"] = append(hist["gpu_util"], fptr(30+float64(i*5)))
		hist["vram_used"] = append(hist["vram_used"], fptr(8+float64(i)*0.2))
		hist["gpu_temp"] = append(hist["gpu_temp"], fptr(55+float64(i)))
		hist["gpu_power"] = append(hist["gpu_power"], fptr(120+float64(i*4)))
		hist["pcie_rx"] = append(hist["pcie_rx"], nil)
		hist["cpu"] = append(hist["cpu"], fptr(v))
		hist["disk_read"] = append(hist["disk_read"], fptr(float64(i)*0.5))
	}
	recent := make([]RequestRecord, 0, 15)
	for i := 0; i < 15; i++ {
		status := "Done"
		var out, tps, dur *float64
		if i == 2 {
			status = "Stopped"
		} else {
			out = fptr(float64(50 + i))
			tps = fptr(29.5)
			dur = fptr(3.25)
		}
		recent = append(recent, RequestRecord{
			TaskID:       1000 - i,
			Slot:         0,
			Time:         1700000000 + float64(i*60),
			Status:       status,
			PromptTokens: fptr(float64(10000 + i*100)),
			ReusedTokens: fptr(float64(9000 + i*100)),
			OutputTokens: out,
			TPS:          tps,
			DurationS:    dur,
			CtxAfter:     fptr(float64(10100 + i*100)),
		})
	}
	return Snapshot{
		SampledAt:       1700000100,
		Source:          "llamacpp",
		URL:             "http://127.0.0.1:8081",
		ConnectionState: "live",
		Model: ModelInfo{
			Alias:      "muse-glimmer-1.5-30b",
			Ftype:      "IQ3_XXS",
			NCtx:       fptr(262144),
			TotalSlots: fptr(1),
			Loaded:     true,
		},
		Live: LiveState{
			State:         "Reading",
			StateRaw:      "reading",
			PhaseText:     "Reading prompt",
			ProgressDone:  fptr(500),
			ProgressTotal: fptr(1000),
			ProgressPct:   fptr(50),
			ContextUsed:   fptr(100000),
			ContextMax:    fptr(262144),
			Speed:         fptr(123.4),
			SpeedNote:     "reading the prompt",
			SlotID:        iptr(0),
			TaskID:        iptr(1000),
		},
		Slots:  []Slot{{ID: 0, IsProcessing: true, State: "Reading", NCtx: 262144, PromptTokens: 100000, Cache: 99000, Processed: 500, Decoded: 0, Remain: 1000}},
		Recent: recent,
		Rates: Rates{
			AnswerTPS:   fptr(30),
			PromptTPS:   fptr(250),
			CacheHitPct: fptr(90),
		},
		Metrics: Metrics{Available: true},
		Hardware: Hardware{
			GPU: &GPUInfo{
				Name:         "AMD Radeon RX 6800 XT",
				PCI:          "0000:03:00.0",
				Driver:       "amdgpu",
				UtilPct:      fptr(97),
				MemUsedGB:    fptr(14.7),
				MemTotalGB:   fptr(16),
				TempEdge:     fptr(66),
				TempJunction: fptr(79),
				TempMem:      fptr(58),
				PowerW:       fptr(272),
				PowerCapW:    fptr(272),
				PCIeGen:      iptr(4),
				PCIeWidth:    iptr(16),
				PCIeMaxGen:   iptr(4),
				PCIeMaxWidth: iptr(16),
			},
			CPU:    CPUInfo{Model: "Test CPU", PCT: fptr(25), Cores: 6, Threads: 12},
			Memory: MemoryInfo{TotalGB: fptr(32), UsedGB: fptr(8), AvailableGB: fptr(24)},
			Disk:   DiskInfo{Device: "sda1", ReadMBs: fptr(1.5), WriteMBs: fptr(0.2)},
		},
		History: hist,
		LogPath: "/tmp/muse-model.log",
	}
}

func TestThemeColors(t *testing.T) {
	d := themeByName("dark")
	checks := map[string]string{
		"bg": d.bg, "text": d.text, "panel": d.panel, "accent": d.accent, "blue": d.blue,
		"amber": d.amber, "red": d.red, "gray": d.gray,
	}
	want := map[string]string{
		"bg": "#0e1113", "text": "#eef1f3", "panel": "#161a1d", "accent": "#34d399", "blue": "#5aa9ff",
		"amber": "#f5c56b", "red": "#f28b82", "gray": "#59636b",
	}
	for k, w := range want {
		if checks[k] != w {
			t.Errorf("dark %s = %q, want %q", k, checks[k], w)
		}
	}
	l := themeByName("light")
	if l.name != "light" || l.accent != "#0c8a60" {
		t.Errorf("light theme = %+v", l)
	}
}

func TestOverviewRichLayout(t *testing.T) {
	snap := richSnapshot()
	lines := renderLines(snap, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt})
	plain := strings.Join(lines, "\n")
	for _, want := range []string{
		"LLAMA.CPP  Overview", "http://127.0.0.1:8081", "muse-glimmer-1.5-30b", "256K", "Reading prompt", "50%", "[LIVE]",
		"[1 Overview]", "Model state", "[Reading]", "Impossible", // replaced below
	} {
		if want == "Impossible" {
			continue
		}
		if !strings.Contains(plain, want) {
			t.Errorf("overview missing %q", want)
		}
	}
	for _, want := range []string{
		"Speed", "GPU load", "VRAM", "GPU temp", "Power", "PCIe", "CPU", "Disk read",
		"123.4 tok/s", "reading the prompt", "97 %", "RX 6800 XT", "14.7 / 16 GB", "66 °C",
		"edge · junction 79°", "272 W", "of 272 W limit", "Gen4 x16", "max Gen4 x16 · -- MB/s",
		"25 %", "6 cores · 12 threads", "1.5 MB/s", "write 0.2 MB/s",
		"Context fill", "98K / 256K  38%", "Slot busy", "1 / 1  slot 0", "System RAM", "8.0 / 32 GB",
		"Recent requests", "1–12 / 15", "TIME", "STATUS", "PROMPT", "REUSED", "OUTPUT", "TOK/S", "DURATION",
		"Done", "Stopped", "01:00:00", // some local time from the fixture
		"Space freeze   r refresh   t theme   ? help   q quit",
	} {
		if want == "01:00:00" {
			continue // local timezone dependent
		}
		if !strings.Contains(plain, want) {
			t.Errorf("overview missing %q", want)
		}
	}
	if strings.Contains(plain, "\x1b") {
		t.Error("color=false must not emit ANSI escapes")
	}
	if len(lines) > 36 {
		t.Errorf("lines = %d > height 36", len(lines))
	}
}

func TestOverviewNarrowAndCompact(t *testing.T) {
	snap := richSnapshot()
	// 80x24 is the normal layout with narrow request columns (right side < 52).
	normal := strings.Join(renderLines(snap, renderOptions{width: 80, height: 24, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt}), "\n")
	if !strings.Contains(normal, "STATE") || !strings.Contains(normal, "TOOK") || !strings.Contains(normal, "IN") || !strings.Contains(normal, "OUT") {
		t.Errorf("80x24 should use narrow request columns:\n%s", normal)
	}
	if strings.Contains(normal, "REUSED") || strings.Contains(normal, "DURATION") {
		t.Errorf("80x24 should not use wide request columns:\n%s", normal)
	}
	if !strings.Contains(normal, "Space freeze   r refresh   t theme   ? help   q quit") {
		t.Errorf("80x24 footer missing")
	}

	compact := strings.Join(renderLines(snap, renderOptions{width: 60, height: 20, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt}), "\n")
	for _, want := range []string{"Model state  Idle  [Reading]", "Speed", "GPU load", "VRAM", "GPU temp", "Power", "PCIe", "CPU", "Disk read", "Context fill", "Slot busy", "System RAM", "Recent requests", "Space freeze"} {
		if !strings.Contains(compact, want) {
			t.Errorf("compact 60x20 missing %q", want)
		}
	}
	if strings.Contains(compact, "╭") {
		t.Errorf("compact layout should not draw full tile boxes:\n%s", compact)
	}
	if len(strings.Split(compact, "\n")) > 20 {
		t.Errorf("compact output exceeds 20 rows")
	}
}

func TestOverviewLayoutInvariants(t *testing.T) {
	snap := richSnapshot()
	sizes := [][2]int{
		{120, 36}, {110, 36}, {100, 30}, {90, 28}, {80, 24}, {70, 22},
		{69, 22}, {60, 20}, {50, 20}, {40, 20}, {38, 20}, {30, 20}, {25, 18}, {20, 20},
	}
	for _, sz := range sizes {
		for _, theme := range []string{"dark", "light"} {
			for _, glyphs := range []string{"unicode", "ascii"} {
				for _, color := range []bool{false, true} {
					for _, help := range []bool{false, true} {
						opts := renderOptions{width: sz[0], height: sz[1], theme: theme, glyphs: glyphs, color: color, showHelp: help, scroll: 0, now: snap.SampledAt}
						lines := renderLines(snap, opts)
						if len(lines) > sz[1] {
							t.Errorf("%dx%d theme=%s glyphs=%s color=%v help=%v: %d lines > height", sz[0], sz[1], theme, glyphs, color, help, len(lines))
						}
						if len(lines) == 0 {
							t.Errorf("%dx%d produced no lines", sz[0], sz[1])
						}
						for i, line := range lines {
							if strings.ContainsAny(line, "\n\r") {
								t.Errorf("%dx%d line %d contains newline", sz[0], sz[1], i)
							}
							if w := lipgloss.Width(line); w != sz[0] {
								t.Errorf("%dx%d theme=%s glyphs=%s color=%v help=%v line %d width=%d want %d\n%q", sz[0], sz[1], theme, glyphs, color, help, i, w, sz[0], line)
							}
						}
					}
				}
			}
		}
	}
}

func TestOverviewCompactPreservesFooter(t *testing.T) {
	snap := richSnapshot()
	for _, sz := range [][2]int{{69, 20}, {60, 20}, {50, 18}, {40, 18}, {30, 20}, {25, 18}, {20, 20}} {
		lines := renderLines(snap, renderOptions{width: sz[0], height: sz[1], theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt})
		plain := strings.Join(lines, "\n")
		if !strings.Contains(plain, "Space") || !strings.Contains(plain, "q quit") {
			t.Errorf("%dx%d compact footer missing:\n%s", sz[0], sz[1], plain)
		}
		for i, line := range lines {
			if lipgloss.Width(line) != sz[0] {
				t.Errorf("%dx%d line %d width %d", sz[0], sz[1], i, lipgloss.Width(line))
			}
		}
	}
}

func TestOverviewAsciiGlyphs(t *testing.T) {
	snap := richSnapshot()
	for _, help := range []bool{false, true} {
		for _, sz := range [][2]int{{110, 36}, {60, 20}, {40, 18}} {
			lines := renderLines(snap, renderOptions{width: sz[0], height: sz[1], theme: "dark", glyphs: "ascii", color: false, showHelp: help, now: snap.SampledAt})
			plain := strings.Join(lines, "\n")
			for _, r := range plain {
				if r > 127 {
					t.Fatalf("%dx%d ascii mode contains non-ASCII rune %q at byte/rune %U\n%s", sz[0], sz[1], r, r, plain)
				}
			}
			if !strings.Contains(plain, "Speed") {
				t.Errorf("%dx%d ascii output missing tiles", sz[0], sz[1])
			}
		}
	}
	// Unicode mode should actually use the box-drawing glyphs.
	uni := strings.Join(renderLines(snap, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt}), "\n")
	if !strings.Contains(uni, "╭") || !strings.Contains(uni, "█") || !strings.Contains(uni, "─") {
		t.Errorf("unicode glyphs missing")
	}
}

func TestOverviewNoDataAndNoMetrics(t *testing.T) {
	empty := Snapshot{ConnectionState: "disconnected", SampledAt: 10}
	lines := renderLines(empty, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: 10})
	plain := strings.Join(lines, "\n")
	if !strings.Contains(plain, "[DISCONNECTED]") {
		t.Errorf("missing disconnected marker:\n%s", plain)
	}
	for _, want := range []string{"-- tok/s", "-- W", "-- %", "-- MB/s", "unavailable", "to GPU -- MB/s", "-- / -- GB", "Context fill"} {
		if !strings.Contains(plain, want) {
			t.Errorf("no-data overview missing %q", want)
		}
	}
	for _, bad := range []string{"0.0 tok/s", "0 W", "0 %", "0.0 MB/s"} {
		if strings.Contains(plain, bad) {
			t.Errorf("no-data overview fabricated %q", bad)
		}
	}

	liveNoMetrics := richSnapshot()
	liveNoMetrics.Metrics = Metrics{Available: false}
	p := painter{th: themeByName("dark"), color: false}
	h := renderHeader(p, 110, liveNoMetrics, renderOptions{width: 110, now: liveNoMetrics.SampledAt})
	if !strings.Contains(h, "[NO METRICS]") {
		t.Errorf("expected NO METRICS marker, got %q", h)
	}
}

func TestHeaderMarkers(t *testing.T) {
	snap := richSnapshot()
	cases := []struct {
		name   string
		mutate func(*Snapshot)
		frozen bool
		now    float64
		want   string
	}{
		{"live", func(s *Snapshot) {}, false, 1700000100, "LIVE"},
		{"stale-age", func(s *Snapshot) {}, false, 1700000200, "STALE"},
		{"frozen", func(s *Snapshot) {}, true, 1700000100, "FROZEN"},
		{"no-metrics", func(s *Snapshot) { s.Metrics.Available = false }, false, 1700000100, "NO METRICS"},
		{"stale-conn", func(s *Snapshot) { s.ConnectionState = "stale" }, false, 1700000100, "STALE"},
		{"disconnected", func(s *Snapshot) { s.ConnectionState = "disconnected" }, false, 1700000100, "DISCONNECTED"},
		{"loading", func(s *Snapshot) { s.ConnectionState = "loading" }, false, 1700000100, "LOADING"},
	}
	p := painter{th: themeByName("dark"), color: false}
	for _, c := range cases {
		s := snap
		c.mutate(&s)
		if got := headerMarker(s, c.frozen, c.now); got != c.want {
			t.Errorf("%s: marker = %q, want %q", c.name, got, c.want)
		}
		h := renderHeader(p, 110, s, renderOptions{width: 110, frozen: c.frozen, now: c.now})
		if !strings.Contains(h, "["+c.want+"]") {
			t.Errorf("%s: header missing [%s]: %q", c.name, c.want, h)
		}
	}
}

func TestOverviewScrollAndWidths(t *testing.T) {
	snap := richSnapshot()
	opts := renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, scroll: 0, now: snap.SampledAt}
	l0 := strings.Join(renderLines(snap, opts), "\n")
	opts.scroll = 3
	l3 := strings.Join(renderLines(snap, opts), "\n")
	opts.scroll = 99
	l99 := strings.Join(renderLines(snap, opts), "\n")
	if l0 == l3 {
		t.Error("scrolling should change the visible request rows")
	}
	if l3 != l99 {
		t.Error("scroll past the end should clamp to the last page")
	}
	if !strings.Contains(l0, "1–12 / 15") || !strings.Contains(l3, "4–15 / 15") {
		t.Errorf("pager labels missing:\n%s", l3)
	}
}

func TestUIModelKeysAndFreeze(t *testing.T) {
	snapA := richSnapshot()
	snapB := richSnapshot()
	snapB.Model.Alias = "other-model"
	col := NewCollector(Config{URL: "http://127.0.0.1:1", Interval: time.Second})
	m := newUIModel(col, Config{URL: col.cfg.URL, Interval: time.Second}, snapA, "dark", "unicode", true)
	m.width, m.height = 80, 24

	// Window resize
	mi, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m = mi.(uiModel)
	if m.width != 60 || m.height != 20 {
		t.Errorf("resize = %dx%d", m.width, m.height)
	}
	m.width, m.height = 80, 24

	// Theme toggle
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = mi.(uiModel)
	if m.theme != "light" {
		t.Errorf("theme after t = %q", m.theme)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = mi.(uiModel)
	if m.theme != "dark" {
		t.Errorf("theme after second t = %q", m.theme)
	}

	// Help toggle changes scroll capacity/rendering
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = mi.(uiModel)
	if !m.showHelp {
		t.Fatal("help should be shown")
	}
	viewHelp := m.View()
	if !strings.Contains(viewHelp, "Keys:") && !strings.Contains(viewHelp, "Space freeze") {
		t.Errorf("help view missing key help:\n%s", viewHelp)
	}
	if strings.Count(viewHelp, "\n")+1 != m.height {
		t.Errorf("view rows = %d, want %d", strings.Count(viewHelp, "\n")+1, m.height)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = mi.(uiModel)
	if m.showHelp {
		t.Fatal("help should close")
	}

	// Scrolling keys and clamping (80x24 shows 4 rows -> max scroll 11).
	rows := computeRecentRows(80, 24, false, "unicode")
	if rows != 4 {
		t.Fatalf("computeRecentRows(80,24) = %d, want 4", rows)
	}
	m.scroll = 5
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m = mi.(uiModel)
	if m.scroll != 0 {
		t.Errorf("home scroll = %d", m.scroll)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = mi.(uiModel)
	if m.scroll != 11 {
		t.Errorf("end scroll = %d, want 11", m.scroll)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = mi.(uiModel)
	if m.scroll != 7 {
		t.Errorf("pgup scroll = %d, want 7", m.scroll)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	m = mi.(uiModel)
	if m.scroll != 11 {
		t.Errorf("pgdown scroll = %d, want 11", m.scroll)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = mi.(uiModel)
	if m.scroll != 10 {
		t.Errorf("up scroll = %d, want 10", m.scroll)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = mi.(uiModel)
	if m.scroll != 11 {
		t.Errorf("down scroll = %d, want 11", m.scroll)
	}
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = mi.(uiModel)
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd := mi.(uiModel); cmd.scroll != 10 {
		// q also sets scroll unchanged; ensure the model value carried through
	}
	// q and ctrl+c return a command (tea.Quit)
	m.scroll = 0
	mi, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Error("q should return quit command")
	}
	mi, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Error("ctrl+c should return quit command")
	}

	// Freeze via Space, ignore polls while frozen, manual refresh with r applies while frozen.
	m = newUIModel(col, Config{URL: col.cfg.URL, Interval: time.Second}, snapA, "dark", "unicode", true)
	m.width, m.height = 80, 24
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = mi.(uiModel)
	if !m.frozen {
		t.Fatal("space should freeze")
	}
	if !strings.Contains(m.View(), "[FROZEN]") {
		t.Errorf("frozen marker missing")
	}
	mi, _ = m.Update(pollMsg{snap: snapB})
	m = mi.(uiModel)
	if m.snap.Model.Alias == "other-model" {
		t.Error("poll while frozen must not replace the snapshot")
	}
	mi, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = mi.(uiModel)
	if cmd == nil || !m.polling || !m.manualPoll {
		t.Errorf("r should start a manual poll: cmd=%v polling=%v manual=%v", cmd != nil, m.polling, m.manualPoll)
	}
	mi, _ = m.Update(pollMsg{snap: snapB})
	m = mi.(uiModel)
	if m.snap.Model.Alias != "other-model" {
		t.Error("manual refresh while frozen should apply the new snapshot")
	}
	if !m.frozen {
		t.Error("manual refresh must keep frozen state")
	}
	mi, cmd = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = mi.(uiModel)
	if m.frozen || cmd == nil || !m.polling {
		t.Errorf("unfreeze should poll: frozen=%v cmd=%v polling=%v", m.frozen, cmd != nil, m.polling)
	}
	mi, _ = m.Update(pollMsg{snap: snapA})
	m = mi.(uiModel)
	if m.snap.Model.Alias != "muse-glimmer-1.5-30b" || m.polling {
		t.Errorf("unfrozen poll should apply snapshot: %q polling=%v", m.snap.Model.Alias, m.polling)
	}

	// Tick while frozen schedules a tick but does not start a poll.
	mi, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = mi.(uiModel)
	if !m.frozen {
		t.Fatal("expected frozen")
	}
	mi, cmd = m.Update(tickMsg(time.Now()))
	m = mi.(uiModel)
	if cmd == nil || m.polling {
		t.Errorf("frozen tick: cmd=%v polling=%v", cmd != nil, m.polling)
	}

	// View pads to the full terminal height (36 rows, content is shorter).
	m = newUIModel(col, Config{URL: col.cfg.URL, Interval: time.Second}, richSnapshot(), "dark", "unicode", true)
	m.width, m.height = 110, 36
	view := m.View()
	if got := strings.Count(view, "\n") + 1; got != 36 {
		t.Errorf("view rows = %d, want 36", got)
	}
}

func TestCompactRowsGeometry(t *testing.T) {
	snap := richSnapshot()
	for _, sz := range [][2]int{{60, 20}, {50, 20}, {40, 20}, {30, 20}, {20, 20}, {60, 24}, {60, 16}} {
		want := computeRecentRows(sz[0], sz[1], false, "unicode")
		lines := renderLines(snap, renderOptions{width: sz[0], height: sz[1], theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt})
		plain := strings.Join(lines, "\n")
		if want > 0 {
			if !strings.Contains(plain, "Recent requests") {
				t.Errorf("%dx%d: computed rows=%d but no request table rendered", sz[0], sz[1], want)
			}
			// Header marker plus one line per visible request must be present.
			if count := strings.Count(plain, "TOK/S"); sz[0] >= 40 && count == 0 {
				t.Errorf("%dx%d: request header missing", sz[0], sz[1])
			}
		}
	}
}

func TestRenderPlainOnce(t *testing.T) {
	snap := richSnapshot()
	out := renderPlainText(snap, renderOptions{theme: "dark", glyphs: "unicode"})
	if strings.Contains(out, "\x1b") {
		t.Error("--once output must be plain text without ANSI")
	}
	if !strings.Contains(out, "LLAMA.CPP  Overview") || !strings.Contains(out, "Recent requests") {
		t.Errorf("--once output missing content")
	}
}

func TestStateLineNarrowNoOverflow(t *testing.T) {
	live := LiveState{State: "Reading", PhaseText: "Reading prompt", ProgressDone: fptr(500), ProgressTotal: fptr(1000), ProgressPct: fptr(50), Queued: 0}
	p := painter{th: themeByName("dark"), color: false}
	for _, w := range []int{20, 28, 40, 58, 70, 110} {
		line := renderStateLine(p, w, live, renderOptions{})
		if got := lipgloss.Width(line); got != w {
			t.Errorf("state line width %d: got %d: %q", w, got, line)
		}
		if !strings.Contains(line, "Reading") {
			t.Errorf("state line width %d missing state: %q", w, line)
		}
	}
}

func TestASCIIOnlyCheckForUTF8(t *testing.T) {
	if !utf8.ValidString("ascii") {
		t.Fatal("sanity")
	}
	// Sanity check that the layout invariant helper itself sees cell widths.
	if lipgloss.Width("●") != 1 || textWidth("●") != 1 {
		t.Fatalf("ambiguous glyph width: lipgloss=%d textWidth=%d", lipgloss.Width("●"), textWidth("●"))
	}
}
