package main

import (
	"fmt"
)

func contextFraction(live LiveState) *float64 {
	if live.ContextUsed != nil && live.ContextMax != nil && *live.ContextMax > 0 {
		f := *live.ContextUsed / *live.ContextMax
		return &f
	}
	return nil
}

func slotStats(snap Snapshot) (busy int, total *float64) {
	rawTotal := len(snap.Slots)
	if snap.Model.TotalSlots != nil {
		total = copyF(snap.Model.TotalSlots)
	} else if rawTotal > 0 {
		total = fptr(float64(rawTotal))
	}
	if total == nil {
		return 0, nil
	}
	for _, s := range snap.Slots {
		if s.IsProcessing {
			busy++
		}
	}
	return busy, total
}

func usesExpertBar(snap Snapshot) bool {
	if snap.Source == engineStrata {
		return true
	}
	return snap.Source == enginePyroclast && snap.Model.ExpertSlots != nil
}

func ramFraction(m MemoryInfo) *float64 {
	if m.UsedGB != nil && m.TotalGB != nil && *m.TotalGB > 0 {
		f := *m.UsedGB / *m.TotalGB
		return &f
	}
	return nil
}

func contextValue(live LiveState, twoSpaces bool) string {
	val := kTokens(live.ContextUsed) + " / " + kTokens(live.ContextMax)
	if f := contextFraction(live); f != nil {
		sep := "  "
		if !twoSpaces {
			sep = " "
		}
		val += fmt.Sprintf("%s%.0f%%", sep, *f*100)
	}
	return val
}

func slotValue(snap Snapshot, busy int, total *float64) string {
	if total == nil {
		return "-- / --"
	}
	val := fmt.Sprintf("%d / %.0f", busy, *total)
	if snap.Live.SlotID != nil {
		val += fmt.Sprintf("  slot %d", *snap.Live.SlotID)
	}
	return val
}

func ramValue(m MemoryInfo) string {
	return fmtComma(m.UsedGB, 1) + " / " + fmtComma(m.TotalGB, 0) + " GB"
}

func renderLeftBars(p painter, width int, snap Snapshot, glyphs string, ascii bool) []string {
	esc := "…"
	if ascii {
		esc = "."
	}
	var lines []string
	add := func(label string, labelBold bool, labelCol string, value string, valueDim bool, frac *float64, fillCol string) {
		labelW := textWidth(label)
		maxV := width - labelW
		if maxV < 1 {
			maxV = 1
		}
		value = fitText(value, maxV, esc)
		valStyled := p.st(value, p.th.text, false)
		if valueDim {
			valStyled = p.st(value, p.th.dim, false)
		}
		lines = append(lines, p.st(label, labelCol, labelBold)+valStyled)
		lines = append(lines, paintBar(p, frac, width, glyphs, fillCol))
	}
	live := snap.Live
	ctxFrac := contextFraction(live)
	add("Context fill  ", true, p.th.accent, contextValue(live, true), false, ctxFrac, p.th.accent)

	busy, total := slotStats(snap)
	var slotFrac *float64
	if total != nil && *total > 0 {
		f := float64(busy) / *total
		slotFrac = &f
	}
	if usesExpertBar(snap) {
		expertVal, expertFrac := strataExpertValue(snap.Model, ascii)
		add("Experts in VRAM   ", false, p.th.text, expertVal, true, expertFrac, p.th.accent)
	} else {
		add(padRight("Slot busy", 18), false, p.th.text, slotValue(snap, busy, total), true, slotFrac, p.th.accent)
	}

	ramFrac := ramFraction(snap.Hardware.Memory)
	ramCol := p.th.accent
	if ramFrac != nil && *ramFrac > 0.9 {
		ramCol = p.th.red
	}
	add(padRight("System RAM", 18), false, p.th.text, ramValue(snap.Hardware.Memory), true, ramFrac, ramCol)
	return lines
}

func renderCompactBars(p painter, width int, snap Snapshot, glyphs string, ascii bool) []string {
	esc := "."
	if !ascii {
		esc = "…"
	}
	const labelW = 12
	type spec struct {
		label, value string
		frac         *float64
		color        string
		first        bool
	}
	live := snap.Live
	busy, total := slotStats(snap)
	var slotFrac *float64
	if total != nil && *total > 0 {
		f := float64(busy) / *total
		slotFrac = &f
	}
	ramFrac := ramFraction(snap.Hardware.Memory)
	ramCol := p.th.accent
	if ramFrac != nil && *ramFrac > 0.9 {
		ramCol = p.th.red
	}
	third := spec{"Slot busy", slotValue(snap, busy, total), slotFrac, p.th.accent, false}
	if usesExpertBar(snap) {
		expertVal, expertFrac := strataExpertValue(snap.Model, ascii)
		third = spec{"Experts", expertVal, expertFrac, p.th.accent, false}
	}
	specs := []spec{
		{"Context fill", contextValue(live, false), contextFraction(live), p.th.accent, true},
		third,
		{"System RAM", ramValue(snap.Hardware.Memory), ramFrac, ramCol, false},
	}
	var lines []string
	for _, sp := range specs {
		value := sp.value
		barW := width - labelW - 2 - textWidth(value)
		if barW > 14 {
			barW = 14
		}
		if barW < 6 {
			barW = 6
			maxV := width - labelW - 2 - barW
			if maxV < 1 {
				maxV = 1
			}
			value = fitText(value, maxV, esc)
			barW = width - labelW - 2 - textWidth(value)
			if barW < 1 {
				barW = 1
			}
			if barW > 14 {
				barW = 14
			}
		}
		label := padRight(sp.label, labelW)
		labelStyled := p.st(label, p.th.text, false)
		if sp.first {
			labelStyled = p.st(label, p.th.accent, true)
		}
		valStyled := p.st(value, p.th.dim, false)
		if sp.first {
			valStyled = p.st(value, p.th.text, false)
		}
		line := labelStyled + p.st(" ", p.th.text, false) +
			paintBar(p, sp.frac, barW, glyphs, sp.color) +
			p.st(" ", p.th.text, false) + valStyled
		lines = append(lines, line)
	}
	return lines
}
