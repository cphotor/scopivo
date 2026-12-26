package main

import (
	"fmt"
	"strings"
)

type reqColumn struct {
	key    string
	header string
	right  bool
	rank   int
	cell   func(RequestRecord) string
}

func statusText(r RequestRecord) string {
	if r.Status == "" {
		return "--"
	}
	return r.Status
}

func durationText(r RequestRecord) string {
	if r.DurationS == nil {
		return "--"
	}
	return fmtComma(r.DurationS, 1) + " s"
}

func wideRequestColumns() []reqColumn {
	return []reqColumn{
		{"time", "TIME", false, 100, func(r RequestRecord) string { return localClock(r.Time) }},
		{"status", "STATUS", false, 90, statusText},
		{"prompt", "PROMPT", true, 25, func(r RequestRecord) string { return fmtComma(r.PromptTokens, 0) }},
		{"reused", "REUSED", true, 20, func(r RequestRecord) string { return fmtComma(r.ReusedTokens, 0) }},
		{"output", "OUTPUT", true, 40, func(r RequestRecord) string { return fmtComma(r.OutputTokens, 0) }},
		{"tps", "TOK/S", true, 45, func(r RequestRecord) string { return fmtComma(r.TPS, 1) }},
		{"duration", "DURATION", true, 30, durationText},
	}
}

func narrowRequestColumns() []reqColumn {
	return []reqColumn{
		{"time", "TIME", false, 100, func(r RequestRecord) string { return localClock(r.Time) }},
		{"status", "STATE", false, 90, statusText},
		{"prompt", "IN", true, 25, func(r RequestRecord) string { return fmtComma(r.PromptTokens, 0) }},
		{"output", "OUT", true, 40, func(r RequestRecord) string { return fmtComma(r.OutputTokens, 0) }},
		{"tps", "TOK/S", true, 45, func(r RequestRecord) string { return fmtComma(r.TPS, 1) }},
		{"duration", "TOOK", true, 30, durationText},
	}
}

func totalColsWidth(widths []int, gap int) int {
	s := 0
	for _, w := range widths {
		s += w
	}
	if len(widths) > 1 {
		s += gap * (len(widths) - 1)
	}
	return s
}

func selectColumns(recent []RequestRecord, avail int, widePreferred bool) ([]reqColumn, []int, int) {
	if avail < 1 {
		avail = 1
	}
	measure := func(cols []reqColumn) []int {
		widths := make([]int, len(cols))
		for i, c := range cols {
			w := textWidth(c.header)
			for _, r := range recent {
				if cw := textWidth(c.cell(r)); cw > w {
					w = cw
				}
			}
			widths[i] = w
		}
		return widths
	}
	if widePreferred && avail >= 52 {
		cols := wideRequestColumns()
		widths := measure(cols)
		if totalColsWidth(widths, 2) <= avail {
			return cols, widths, 2
		}
	}
	cols := narrowRequestColumns()
	gap := 1
	widths := measure(cols)
	for totalColsWidth(widths, gap) > avail && len(cols) > 1 {
		low := 0
		for i := 1; i < len(cols); i++ {
			if cols[i].rank < cols[low].rank {
				low = i
			}
		}
		next := make([]reqColumn, 0, len(cols)-1)
		next = append(next, cols[:low]...)
		next = append(next, cols[low+1:]...)
		cols = next
		widths = measure(cols)
	}
	if len(cols) == 1 && widths[0] > avail {
		widths[0] = avail
	}
	return cols, widths, gap
}

func renderRequestsBlock(p painter, avail, maxRows, scroll int, recent []RequestRecord, opts renderOptions) []string {
	esc := "…"
	if opts.ascii {
		esc = "."
	}
	cols, widths, gap := selectColumns(recent, avail, true)
	total := len(recent)
	visible := maxRows
	if visible < 0 {
		visible = 0
	}
	maxOff := total - visible
	if maxOff < 0 {
		maxOff = 0
	}
	if scroll > maxOff {
		scroll = maxOff
	}
	if scroll < 0 {
		scroll = 0
	}
	title := fitText("Recent requests", avail, esc)
	styledTitle := p.st(title, p.th.accent, true)
	if visible > 0 && total > visible {
		sep := "–"
		if opts.ascii {
			sep = "-"
		}
		end := scroll + visible
		if end > total {
			end = total
		}
		info := fmt.Sprintf("  %d%s%d / %d", scroll+1, sep, end, total)
		if textWidth(title)+textWidth(info) <= avail {
			styledTitle += p.st(info, p.th.dim, false)
		} else {
			info = fmt.Sprintf("  %d/%d", scroll+1, total)
			if textWidth(title)+textWidth(info) <= avail {
				styledTitle += p.st(info, p.th.dim, false)
			}
		}
	}
	lines := []string{styledTitle}
	if len(cols) == 0 {
		return lines
	}
	formatRow := func(cellStyles func(i int, padded string) string, cells func(i int, c reqColumn) string) string {
		var b strings.Builder
		for i, c := range cols {
			if i > 0 {
				b.WriteString(p.st(strings.Repeat(" ", gap), p.th.text, false))
			}
			w := widths[i]
			text := cells(i, c)
			if c.right {
				text = padLeft(text, w)
			} else {
				text = padRight(text, w)
			}
			b.WriteString(cellStyles(i, text))
		}
		return b.String()
	}
	lines = append(lines, formatRow(
		func(i int, padded string) string { return p.st(padded, p.th.dim, false) },
		func(i int, c reqColumn) string { return fitText(c.header, widths[i], esc) },
	))
	if visible <= 0 {
		return lines
	}
	if total == 0 {
		lines = append(lines, p.st(fitText("No requests yet", avail, esc), p.th.dim, false))
		return lines
	}
	end := scroll + visible
	if end > total {
		end = total
	}
	for _, r := range recent[scroll:end] {
		row := r
		lines = append(lines, formatRow(
			func(i int, padded string) string {
				key := cols[i].key
				if key == "status" || key == "state" {
					col := p.th.amber
					if row.Status == "Done" {
						col = p.th.accent
					} else if row.Status != "Stopped" {
						col = p.th.red
					}
					return p.st(padded, col, false)
				}
				return p.st(padded, p.th.text, false)
			},
			func(i int, c reqColumn) string { return fitText(c.cell(row), widths[i], esc) },
		))
	}
	return lines
}
