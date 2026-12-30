package main

import (
	"fmt"
	"math"
	"strings"
)

type renderOptions struct {
	width, height int
	theme         string
	glyphs        string
	color         bool
	frozen        bool
	showHelp      bool
	scroll        int
	now           float64
	ascii         bool
}

func headerMarker(snap Snapshot, frozen bool, now float64) string {
	if frozen {
		return "FROZEN"
	}
	if snap.ConnectionState == "live" {
		if snap.SampledAt > 0 && now > 0 && now-snap.SampledAt > 6 {
			return "STALE"
		}
		if !snap.Metrics.Available {
			return "NO METRICS"
		}
		return "LIVE"
	}
	switch snap.ConnectionState {
	case "stale":
		return "STALE"
	case "disconnected":
		return "DISCONNECTED"
	case "loading":
		return "LOADING"
	}
	return "STALE"
}

func markerColor(th uiTheme, marker string) string {
	switch marker {
	case "LIVE":
		return th.accent
	case "DISCONNECTED":
		return th.red
	}
	return th.amber
}

func renderHeader(p painter, width int, snap Snapshot, opts renderOptions) string {
	live := snap.Live
	state := live.State
	if state == "" {
		state = "Error"
	}
	phase := live.PhaseText
	if phase == "" {
		phase = state
	}
	dot, bullet, esc := "·", "●", "…"
	if opts.ascii {
		dot, bullet, esc = "-", "*", "."
	}
	pctTxt := ""
	if live.ProgressPct != nil && (state == "Reading" || state == "Generating") {
		pctTxt = fmt.Sprintf(" %s %.0f%%", dot, *live.ProgressPct)
	}
	marker := headerMarker(snap, opts.frozen, opts.now)
	ctxTail := ""
	if snap.Model.NCtx != nil && *snap.Model.NCtx > 0 {
		ctxTail = kTokens(snap.Model.NCtx)
	}
	labelBase := strings.TrimSpace(snap.Model.Alias + " " + ctxTail)
	connBase := snap.URL
	engineLabel := "LLAMA.CPP"
	switch snap.Source {
	case engineStrata:
		engineLabel = "STRATA"
	case engineBetelgeuse:
		engineLabel = "BETELGEUSE"
	case enginePyroclast:
		engineLabel = "PYROCLAST"
	}
	prefix := engineLabel + "  Overview   "
	mcol := markerColor(p.th, marker)
	coreCol := p.th.dim
	if state != "Idle" {
		coreCol = stateColor(p.th, state)
	}
	makeRight := func(core string) (string, string) {
		plain := core + "   [" + marker + "]"
		styled := p.st(core, coreCol, false) + p.st("   ", p.th.text, false) + p.st("["+marker+"]", mcol, true)
		return plain, styled
	}
	rpFull, rsFull := makeRight(bullet + " " + phase + pctTxt)
	rpShort, rsShort := makeRight(bullet + " " + state + pctTxt)
	rpMark := "[" + marker + "]"
	rsMark := p.st(rpMark, mcol, true)

	// Room available for the address and model label beside the given right side.
	labelFor := func(rp string) (string, string) {
		c, lab := connBase, labelBase
		room := width - textWidth(rp) - 2 - textWidth(prefix)
		if textWidth(c)+3+textWidth(lab) > room {
			ctxW := textWidth(ctxTail)
			keep := room - textWidth(c) - 3 - ctxW - 2
			name := snap.Model.Alias
			if name != "" && keep >= 6 {
				lab = fitText(name, keep, "") + esc
				if ctxTail != "" {
					lab += " " + ctxTail
				}
			} else {
				lab = ""
				if textWidth(c) > room {
					lim := room - 1
					if lim < 8 {
						lim = 8
					}
					if lim > 0 {
						c = fitText(c, lim, esc)
					} else {
						c = ""
					}
				}
			}
		}
		return c, lab
	}
	assemble := func(pref, conn, lab, rp, rs string) (string, bool) {
		leftStyled := p.st(pref, p.th.accent, true)
		leftW := textWidth(pref)
		if conn != "" {
			leftStyled += p.st(conn, p.th.accent, true)
			leftW += textWidth(conn)
			if lab != "" {
				leftStyled += p.st("   ", p.th.text, false)
				leftW += 3
			}
		}
		if lab != "" {
			leftStyled += p.st(lab, p.th.text, true)
			leftW += textWidth(lab)
		}
		rightW := textWidth(rp)
		if leftW+rightW > width {
			return "", false
		}
		pad := width - leftW - rightW
		return leftStyled + p.st(strings.Repeat(" ", pad), p.th.text, false) + rs, true
	}

	c1, l1 := labelFor(rpFull)
	if line, ok := assemble(prefix, c1, l1, rpFull, rsFull); ok {
		return line
	}
	c2, l2 := labelFor(rpShort)
	if line, ok := assemble(prefix, c2, l2, rpShort, rsShort); ok {
		return line
	}
	if line, ok := assemble(prefix, "", l2, rpShort, rsShort); ok {
		return line
	}
	if line, ok := assemble(prefix, "", "", rpShort, rsShort); ok {
		return line
	}
	if line, ok := assemble(prefix, "", "", rpMark, rsMark); ok {
		return line
	}
	for _, pref := range []string{engineLabel + "  Overview ", engineLabel + " ", engineLabel} {
		if line, ok := assemble(pref, "", "", rpShort, rsShort); ok {
			return line
		}
		if line, ok := assemble(pref, "", "", rpMark, rsMark); ok {
			return line
		}
	}
	if line, ok := assemble("", "", "", rpMark, rsMark); ok {
		return line
	}
	return p.st(fitText(rpMark, width, esc), mcol, true)
}

var stateNames = []string{"Idle", "Reading", "Generating", "Queued", "Error"}

func renderStateLine(p painter, width int, live LiveState, opts renderOptions) string {
	state := live.State
	if state == "" {
		state = "Error"
	}
	dot, esc := "·", "…"
	if opts.ascii {
		dot, esc = "-", "."
	}
	stateText := func(n string) (string, string, bool) {
		txt := n
		if n == state {
			txt = "[" + n + "]"
		}
		col := p.th.dim
		bold := false
		if n == state {
			bold = true
			if state != "Idle" {
				col = stateColor(p.th, state)
			} else {
				col = p.th.text
			}
		}
		return txt, p.st(txt, col, bold), true
	}

	var rightVariants []string
	if live.ProgressDone != nil && live.ProgressTotal != nil && *live.ProgressTotal > 0 {
		done, total := *live.ProgressDone, *live.ProgressTotal
		pct := int(math.Round(done / total * 100))
		rightVariants = append(rightVariants,
			fmt.Sprintf("%s / %s tokens %s %d%%", fmtComma(&done, 0), fmtComma(&total, 0), dot, pct),
			fmt.Sprintf("%s / %s %s %d%%", fmtComma(&done, 0), fmtComma(&total, 0), dot, pct),
			fmt.Sprintf("%d%%", pct),
		)
	} else if live.Queued > 0 {
		rightVariants = append(rightVariants, fmt.Sprintf("%d queued", live.Queued))
	}
	rightVariants = append(rightVariants, "")

	assemble := func(leftPlain, leftStyled, right string) (string, bool) {
		rw := textWidth(right)
		lw := textWidth(leftPlain)
		if lw+rw > width {
			return "", false
		}
		pad := width - lw - rw
		if right == "" {
			return leftStyled + p.st(strings.Repeat(" ", pad), p.th.text, false), true
		}
		if pad < 2 {
			if lw+rw+2 > width {
				return "", false
			}
			pad = 2
		}
		pad = width - lw - rw
		return leftStyled + p.st(strings.Repeat(" ", pad), p.th.text, false) + p.st(right, p.th.dim, false), true
	}

	if width >= 58 {
		label := "Model state  "
		leftPlain := label
		leftStyled := p.st(label, p.th.accent, true)
		for i, n := range stateNames {
			txt, styled, _ := stateText(n)
			if i > 0 {
				leftPlain += "  "
				leftStyled += p.st("  ", p.th.dim, false)
			}
			leftPlain += txt
			leftStyled += styled
		}
		for _, r := range rightVariants {
			if line, ok := assemble(leftPlain, leftStyled, r); ok {
				return line
			}
		}
	}

	label := "State  "
	leftPlain := label + "[" + state + "]"
	col := p.th.text
	bold := true
	if state != "Idle" {
		col = stateColor(p.th, state)
		bold = true
	}
	leftStyled := p.st(label, p.th.accent, true) + p.st("["+state+"]", col, bold)
	for _, r := range rightVariants {
		if line, ok := assemble(leftPlain, leftStyled, r); ok {
			return line
		}
	}
	shortLabel := "State  " + state
	leftPlain = shortLabel
	leftStyled = p.st("State  ", p.th.accent, true) + p.st(state, col, bold)
	for _, r := range rightVariants {
		if line, ok := assemble(leftPlain, leftStyled, r); ok {
			return line
		}
	}
	return p.st(fitText("State  "+state, width, esc), p.th.text, false)
}

func renderStateBar(p painter, width int, live LiveState, glyphs string, ascii bool) string {
	barW := width - 2
	if barW < 16 {
		barW = width
	}
	if barW < 1 {
		barW = 1
	}
	state := live.State
	if state == "" {
		state = "Error"
	}
	color := p.th.accent
	if state != "Idle" {
		color = stateColor(p.th, state)
	}
	var frac *float64
	if live.ProgressDone != nil && live.ProgressTotal != nil && *live.ProgressTotal > 0 {
		f := *live.ProgressDone / *live.ProgressTotal
		frac = &f
	}
	return paintBar(p, frac, barW, glyphs, color)
}

func wrapAllWords(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	words := strings.Fields(text)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
		} else if textWidth(cur)+1+textWidth(w) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func helpLinesFor(width int, glyphs string, maxLines int) []string {
	if maxLines < 1 {
		maxLines = 1
	}
	esc := "…"
	sep := "·"
	arrows := "↑/↓"
	if glyphs == "ascii" {
		esc = "."
		sep = "-"
		arrows = "Up/Down"
	}
	full := fmt.Sprintf("Keys: %s scroll %s PgUp/PgDn page %s Home/End first/last %s Space freeze %s r refresh %s t theme %s ? close help %s q quit", arrows, sep, sep, sep, sep, sep, sep, sep)
	medium := fmt.Sprintf("Keys: %s scroll %s PgUp/PgDn %s Space freeze %s r refresh %s t theme %s ? close %s q quit", arrows, sep, sep, sep, sep, sep, sep)
	short := fmt.Sprintf("%s scroll  PgUp/PgDn  Home/End  Space freeze  r refresh  t theme  ? close  q quit", arrows)
	footer := "Space freeze   r refresh   t theme   ? help   q quit"
	if glyphs == "ascii" {
		footer = "Space freeze   r refresh   t theme   ? help   q quit"
	}
	var windows []string
	try := func(text string) bool {
		lines := wrapAllWords(text, width)
		if len(lines) <= maxLines {
			for i := range lines {
				lines[i] = fitText(lines[i], width, esc)
			}
			windows = lines
			return true
		}
		return false
	}
	for _, cand := range []string{full, medium, short, footer} {
		if try(cand) {
			return windows
		}
	}
	// Last resort: fit as many words of the footer as the width allows.
	lines := wrapAllWords(footer, width)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	for i := range lines {
		lines[i] = fitText(lines[i], width, esc)
	}
	return lines
}

func buildFooterLines(p painter, width int, opts renderOptions, maxLines int) []string {
	if !opts.showHelp {
		esc := "…"
		if opts.ascii {
			esc = "."
		}
		cands := []string{
			"Space freeze   r refresh   t theme   ? help   q quit",
			"Space freeze  r refresh  t theme  ? help  q quit",
			"Space freeze r refresh t theme ? help q quit",
			"Space freeze  r  t  ?  q quit",
			"Space r t ? q quit",
		}
		for _, c := range cands {
			if textWidth(c) <= width {
				return []string{p.st(c+strings.Repeat(" ", width-textWidth(c)), p.th.dim, false)}
			}
		}
		return []string{p.st(fitText(cands[len(cands)-1], width, esc), p.th.dim, false)}
	}
	raw := helpLinesFor(width, opts.glyphs, maxLines)
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		out = append(out, p.st(l, p.th.dim, false))
	}
	return out
}

func compactTileCols(width int) int {
	if width < 38 {
		return 1
	}
	return 2
}

// computeRecentRows returns the table capacity for scrolling (same geometry as renderLines).
func computeRecentRows(width, height int, showHelp bool, glyphs string) int {
	if width <= 0 || height <= 0 {
		return 4
	}
	if width < 70 || height < 22 {
		cols := compactTileCols(width)
		tileRows := (8 + cols - 1) / cols
		upper := 5 + tileRows + 3
		footerH := 1
		if showHelp {
			maxFooter := height - upper - 2
			if maxFooter < 1 {
				maxFooter = 1
			}
			if maxFooter > 3 {
				maxFooter = 3
			}
			footerH = len(helpLinesFor(width, glyphs, maxFooter))
		}
		avail := height - upper - footerH
		if avail < 2 {
			return 0
		}
		rows := avail - 2
		if rows < 0 {
			rows = 0
		}
		if rows > 8 {
			rows = 8
		}
		return rows
	}
	gap1 := 0
	if height >= 24 {
		gap1 = 1
	}
	gap2 := 0
	if height >= 24 && !showHelp {
		gap2 = 1
	}
	upperH := 5 + gap1 + 10
	footerH := 1
	if showHelp {
		lim := height - upperH - gap2 - 6
		if lim < 1 {
			lim = 1
		}
		if lim > 3 {
			lim = 3
		}
		footerH = len(helpLinesFor(width, glyphs, lim))
	}
	rows := height - upperH - gap2 - footerH - 2
	if rows < 2 {
		rows = 2
	}
	if rows > 12 {
		rows = 12
	}
	return rows
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
