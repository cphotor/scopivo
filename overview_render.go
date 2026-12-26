package main

import "strings"

func renderLines(snap Snapshot, opts renderOptions) []string {
	width := opts.width
	if width < 20 {
		width = 20
	}
	height := opts.height
	if height < 5 {
		height = 5
	}
	if opts.theme == "" {
		opts.theme = "dark"
	}
	if opts.glyphs == "" {
		opts.glyphs = "unicode"
	}
	opts.ascii = opts.glyphs == "ascii"
	th := themeByName(opts.theme)
	p := painter{th: th, color: opts.color}
	contentW := width
	if contentW > 110 {
		contentW = 110
	}
	compact := width < 70 || height < 22
	var lines []string
	lines = append(lines, renderHeader(p, width, snap, opts))
	lines = append(lines, p.st("[1 Overview]", p.th.accent, true))
	ruleChar := "─"
	if opts.ascii {
		ruleChar = "-"
	}
	lines = append(lines, p.st(strings.Repeat(ruleChar, contentW), p.th.dim, false))
	lines = append(lines, renderStateLine(p, contentW, snap.Live, opts))
	lines = append(lines, renderStateBar(p, contentW, snap.Live, opts.glyphs, opts.ascii))

	if compact {
		lines = append(lines, renderCompactTiles(p, snap, width, opts)...)
		lines = append(lines, renderCompactBars(p, width, snap, opts.glyphs, opts.ascii)...)
		upper := len(lines)
		maxFooter := height - upper - 2
		if maxFooter < 1 {
			maxFooter = 1
		}
		if maxFooter > 3 {
			maxFooter = 3
		}
		footer := buildFooterLines(p, width, opts, maxFooter)
		avail := height - upper - len(footer)
		if avail >= 2 {
			rows := avail - 2
			if rows > 8 {
				rows = 8
			}
			lines = append(lines, renderRequestsBlock(p, contentW, rows, opts.scroll, snap.Recent, opts)...)
		}
		lines = append(lines, footer...)
	} else {
		gap1 := height >= 24
		if gap1 {
			lines = append(lines, "")
		}
		lines = append(lines, renderTiles(p, snap, contentW, opts)...)
		upperH := len(lines)
		gap2 := height >= 24 && !opts.showHelp
		maxFooter := 1
		if opts.showHelp {
			maxFooter = height - upperH - 6
			if maxFooter < 1 {
				maxFooter = 1
			}
			if maxFooter > 3 {
				maxFooter = 3
			}
		}
		footer := buildFooterLines(p, width, opts, maxFooter)
		rows := height - upperH - len(footer) - 2
		if gap2 {
			rows--
		}
		if rows < 2 {
			rows = 2
		}
		if rows > 12 {
			rows = 12
		}
		leftW := contentW * 2 / 5
		if leftW < 32 {
			leftW = 32
		}
		if leftW > contentW-23 {
			leftW = contentW - 23
			if leftW < 20 {
				leftW = contentW / 2
			}
		}
		rightW := contentW - leftW - 3
		if rightW < 1 {
			rightW = 1
		}
		leftLines := renderLeftBars(p, leftW, snap, opts.glyphs, opts.ascii)
		block := renderRequestsBlock(p, rightW, rows, opts.scroll, snap.Recent, opts)
		bottomH := len(leftLines)
		if len(block) > bottomH {
			bottomH = len(block)
		}
		if bottomH < 6 {
			bottomH = 6
		}
		for i := 0; i < bottomH; i++ {
			l, r := "", ""
			if i < len(leftLines) {
				l = leftLines[i]
			}
			if i < len(block) {
				r = block[i]
			}
			lines = append(lines, p.pad(l, leftW)+p.st("   ", p.th.text, false)+p.pad(r, rightW))
		}
		if gap2 {
			lines = append(lines, "")
		}
		lines = append(lines, footer...)
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i := range lines {
		lines[i] = p.pad(lines[i], width)
	}
	return lines
}

// renderPlainText is used by --once: no ANSI, a comfortable fixed viewport.
func renderPlainText(snap Snapshot, opts renderOptions) string {
	if opts.width == 0 {
		opts.width = 110
	}
	if opts.height == 0 {
		opts.height = 34
	}
	opts.color = false
	opts.now = snap.SampledAt
	return strings.Join(renderLines(snap, opts), "\n")
}
