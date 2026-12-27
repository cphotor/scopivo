package main

import (
	"fmt"
	"strings"
)

type tileData struct {
	title      string
	big        string
	subs       []string
	spark      string
	sparkColor string
}

func linkString(gen, width *int) string {
	switch {
	case gen != nil && width != nil && *width > 0:
		return fmt.Sprintf("Gen%d x%d", *gen, *width)
	case gen != nil:
		return fmt.Sprintf("Gen%d", *gen)
	case width != nil && *width > 0:
		return fmt.Sprintf("x%d", *width)
	}
	return ""
}

func buildTiles(snap Snapshot, inner int, opts renderOptions) []tileData {
	p := painter{th: themeByName(opts.theme), color: opts.color}
	g := snap.Hardware.GPU
	live := snap.Live
	mid := " · "
	if opts.ascii {
		mid = " - "
	}

	// Speed
	spd := live.Speed
	speedSub := live.SpeedNote
	if speedSub == "" {
		if spd == nil {
			speedSub = "unavailable"
		} else {
			speedSub = "speed"
		}
	}
	speed := tileData{
		title: "Speed", big: fmtUnit(spd, 1, " tok/s"), subs: []string{speedSub},
		spark: sparkHistory(snap, "speed", 1, inner, opts.glyphs, nil, nil), sparkColor: p.th.accent,
	}

	// GPU load
	var util *float64
	gpuSub := "unavailable"
	if g != nil {
		util = g.UtilPct
		if n := shortGPU(g.Name); n != "" {
			gpuSub = n
		} else {
			gpuSub = "GPU"
		}
	}
	gpuLoad := tileData{
		title: "GPU load", big: fmtUnit(util, 0, " %"), subs: []string{gpuSub},
		spark: sparkHistory(snap, "gpu_util", 1, inner, opts.glyphs, fptr(0), fptr(100)), sparkColor: p.th.accent,
	}

	// VRAM
	var vramUsed, vramTotal *float64
	vramSubs := []string{"unavailable"}
	if g != nil {
		vramUsed, vramTotal = g.MemUsedGB, g.MemTotalGB
		vramSubs = []string{"graphics memory"}
		if snap.Source == engineStrata && snap.Model.ExpertSlots != nil {
			n := fmtComma(snap.Model.ExpertSlots, 0)
			vramSubs = []string{n + " experts cached", n + " experts"}
		}
	}
	vram := tileData{
		title: "VRAM",
		big:   fmtComma(vramUsed, 1) + " / " + fmtComma(vramTotal, 0) + " GB",
		subs:  vramSubs,
		spark: sparkHistory(snap, "vram_used", 1, inner, opts.glyphs, fptr(0), vramTotal), sparkColor: p.th.accent,
	}

	// GPU temp
	var temp *float64
	tempSubs := []string{"unavailable"}
	if g != nil {
		temp = gpuTempValue(g)
	}
	tempUnit := " °C"
	deg := "°"
	if opts.ascii {
		tempUnit = " C"
		deg = " C"
	}
	if g != nil {
		switch {
		case g.TempEdge != nil && g.TempJunction != nil:
			tempSubs = []string{
				fmt.Sprintf("edge%sjunction %s%s", mid, fmtComma(g.TempJunction, 0), deg),
				fmt.Sprintf("junction %s%s", fmtComma(g.TempJunction, 0), deg),
				"edge",
			}
		case g.TempEdge != nil:
			tempSubs = []string{"edge"}
		case g.TempJunction != nil:
			tempSubs = []string{"junction"}
		case g.TempMem != nil:
			tempSubs = []string{"mem"}
		}
	}
	gpuTemp := tileData{
		title: "GPU temp", big: fmtUnit(temp, 0, tempUnit), subs: tempSubs,
		spark: sparkHistory(snap, "gpu_temp", 1, inner, opts.glyphs, fptr(20), fptr(100)), sparkColor: p.th.amber,
	}

	// Power
	var power, cap *float64
	powerSubs := []string{"unavailable"}
	if g != nil {
		power, cap = g.PowerW, g.PowerCapW
		if cap != nil {
			powerSubs = []string{
				fmt.Sprintf("of %s W limit", fmtComma(cap, 0)),
				fmt.Sprintf("%s W limit", fmtComma(cap, 0)),
			}
		} else {
			powerSubs = []string{"GPU package"}
		}
	}
	powerTile := tileData{
		title: "Power", big: fmtUnit(power, 0, " W"), subs: powerSubs,
		spark: sparkHistory(snap, "gpu_power", 1, inner, opts.glyphs, fptr(0), nil), sparkColor: p.th.accent,
	}

	// PCIe: link from sysfs; throughput is unavailable (never invented)
	var gen, width, maxGen, maxWidth *int
	var link string
	if g != nil {
		gen, width, maxGen, maxWidth = g.PCIeGen, g.PCIeWidth, g.PCIeMaxGen, g.PCIeMaxWidth
		link = linkString(gen, width)
	}
	maxLink := linkString(maxGen, maxWidth)
	if link == "" {
		link = "--"
	}
	var pcieSubs []string
	addMax := maxLink != "" && (linkString(gen, width) != maxLink || maxLink != "")
	if addMax {
		pcieSubs = append(pcieSubs,
			fmt.Sprintf("max %s%s to GPU -- MB/s", maxLink, mid),
			fmt.Sprintf("max %s%s-- MB/s", maxLink, mid),
		)
	}
	pcieSubs = append(pcieSubs, "to GPU -- MB/s", "-- MB/s")
	if addMax {
		pcieSubs = append(pcieSubs, fmt.Sprintf("max %s", maxLink))
	}
	pcie := tileData{
		title: "PCIe", big: link, subs: pcieSubs,
		spark: sparkHistory(snap, "pcie_rx", 1, inner, opts.glyphs, fptr(0), nil), sparkColor: p.th.accent,
	}

	// CPU
	var cpuSub []string
	cpuLabel := snap.Hardware.CPU
	if cpuLabel.Cores > 0 && cpuLabel.Threads > 0 {
		cpuSub = []string{
			fmt.Sprintf("%d cores%s%d threads", cpuLabel.Cores, mid, cpuLabel.Threads),
			fmt.Sprintf("%d cores", cpuLabel.Cores),
			fmt.Sprintf("%d threads", cpuLabel.Threads),
		}
	} else if cpuLabel.Threads > 0 {
		cpuSub = []string{fmt.Sprintf("%d threads", cpuLabel.Threads)}
	} else {
		cpuSub = []string{"unavailable"}
	}
	cpuTile := tileData{
		title: "CPU", big: fmtUnit(snap.Hardware.CPU.PCT, 0, " %"), subs: cpuSub,
		spark: sparkHistory(snap, "cpu", 1, inner, opts.glyphs, fptr(0), fptr(100)), sparkColor: p.th.accent,
	}

	// Disk read
	disk := snap.Hardware.Disk
	diskSub := "write --"
	if disk.WriteMBs != nil {
		diskSub = "write " + fmtComma(disk.WriteMBs, 1) + " MB/s"
	}
	diskTile := tileData{
		title: "Disk read", big: fmtUnit(disk.ReadMBs, 1, " MB/s"), subs: []string{diskSub},
		spark: sparkHistory(snap, "disk_read", 1, inner, opts.glyphs, fptr(0), nil), sparkColor: p.th.accent,
	}
	return []tileData{speed, gpuLoad, vram, gpuTemp, powerTile, pcie, cpuTile, diskTile}
}

func chooseSub(subs []string, inner int, ascii bool) string {
	if len(subs) == 0 {
		return ""
	}
	for _, s := range subs {
		if textWidth(s) <= inner {
			return s
		}
	}
	esc := "…"
	if ascii {
		esc = "."
	}
	return fitText(subs[len(subs)-1], inner, esc)
}

func paintTile(p painter, t tileData, tileW int, opts renderOptions) []string {
	inner := tileW - 4
	esc := "…"
	if opts.ascii {
		esc = "."
	}
	tl, tr, bl, br, h, v := "╭", "╮", "╰", "╯", "─", "│"
	if opts.ascii {
		tl, tr, bl, br, h, v = "+", "+", "+", "+", "-", "|"
	}
	tp := p
	tp.th.bg = p.th.panel
	titleMax := tileW - 5
	if titleMax < 0 {
		titleMax = 0
	}
	title := fitText(t.title, titleMax, esc)
	dashes := tileW - 5 - textWidth(title)
	if dashes < 0 {
		dashes = 0
	}
	top := tp.st(tl+h+" ", tp.th.border, false) + tp.st(title, tp.th.dim, false) + tp.st(" "+strings.Repeat(h, dashes)+tr, tp.th.border, false)
	big := fitText(t.big, inner, esc)
	sub := chooseSub(t.subs, inner, opts.ascii)
	spark := fitText(t.spark, inner, "")
	row := func(content, styled string) string {
		gap := inner - textWidth(content)
		if gap < 0 {
			gap = 0
		}
		return tp.st(v+" ", tp.th.border, false) + styled + tp.st(strings.Repeat(" ", gap)+" "+v, tp.th.border, false)
	}
	bottom := tp.st(bl+strings.Repeat(h, maxInt(0, tileW-2))+br, tp.th.border, false)
	return []string{
		top,
		row(big, tp.st(big, tp.th.text, true)),
		row(sub, tp.st(sub, tp.th.dim, false)),
		row(spark, tp.st(spark, t.sparkColor, false)),
		bottom,
	}
}

func renderTiles(p painter, snap Snapshot, contentW int, opts renderOptions) []string {
	tileW := (contentW - 3) / 4
	if tileW < 16 {
		tileW = 16
	}
	tiles := buildTiles(snap, tileW-4, opts)
	var lines []string
	for _, base := range []int{0, 4} {
		rows := make([][]string, 4)
		for i := 0; i < 4; i++ {
			rows[i] = paintTile(p, tiles[base+i], tileW, opts)
		}
		for line := 0; line < 5; line++ {
			var b strings.Builder
			for i := 0; i < 4; i++ {
				if i > 0 {
					b.WriteString(p.st(" ", p.th.text, false))
				}
				b.WriteString(rows[i][line])
			}
			lines = append(lines, b.String())
		}
	}
	return lines
}

type miniTile struct {
	title string
	value string
	spark []*float64
	lo    *float64
	hi    *float64
}

func buildMiniTiles(snap Snapshot, colW int, opts renderOptions) []miniTile {
	g := snap.Hardware.GPU
	live := snap.Live
	var util, vramUsed, vramTotal, temp, power, cpuPct, diskRead *float64
	var link string
	if g != nil {
		util, vramUsed, vramTotal = g.UtilPct, g.MemUsedGB, g.MemTotalGB
		temp, power = gpuTempValue(g), g.PowerW
		link = linkString(g.PCIeGen, g.PCIeWidth)
	}
	cpuPct = snap.Hardware.CPU.PCT
	diskRead = snap.Hardware.Disk.ReadMBs
	pcieVal := "--"
	if link != "" {
		if colW >= 26 {
			pcieVal = link + " -- MB/s"
		} else {
			pcieVal = link + " --"
		}
	}
	tempUnit := " °C"
	if opts.ascii {
		tempUnit = " C"
	}
	return []miniTile{
		{"Speed", fmtUnit(live.Speed, 1, " tok/s"), scaledSeries(snap, "speed", 1), nil, nil},
		{"GPU load", fmtUnit(util, 0, " %"), scaledSeries(snap, "gpu_util", 1), fptr(0), fptr(100)},
		{"VRAM", fmtComma(vramUsed, 1) + "/" + fmtComma(vramTotal, 0) + " GB", scaledSeries(snap, "vram_used", 1), fptr(0), vramTotal},
		{"GPU temp", fmtUnit(temp, 0, tempUnit), scaledSeries(snap, "gpu_temp", 1), fptr(20), fptr(100)},
		{"Power", fmtUnit(power, 0, " W"), scaledSeries(snap, "gpu_power", 1), fptr(0), nil},
		{"PCIe", pcieVal, nil, nil, nil},
		{"CPU", fmtUnit(cpuPct, 0, " %"), scaledSeries(snap, "cpu", 1), fptr(0), fptr(100)},
		{"Disk read", fmtUnit(diskRead, 1, " MB/s"), scaledSeries(snap, "disk_read", 1), fptr(0), nil},
	}
}

func paintMiniTile(p painter, t miniTile, colW int, opts renderOptions) string {
	esc := "…"
	if opts.ascii {
		esc = "."
	}
	titleMax := colW - 4
	if titleMax < 1 {
		titleMax = 1
	}
	title := fitText(t.title, titleMax, "")
	valW := colW - textWidth(title) - 1
	if valW < 1 {
		title = ""
		valW = colW
	}
	value := fitText(t.value, valW, esc)
	baseW := textWidth(title) + 1 + textWidth(value)
	if title == "" {
		baseW = textWidth(value)
	}
	sparkW := 0
	if colW-baseW >= 7 {
		sparkW = colW - baseW - 1
		if sparkW > 8 {
			sparkW = 8
		}
	}
	spark := ""
	if sparkW > 0 && len(t.spark) > 0 {
		spark = sparkValues(t.spark, sparkW, opts.glyphs, t.lo, t.hi)
		if strings.TrimSpace(spark) == "" {
			sparkW = 0
		}
	}
	var b strings.Builder
	if title != "" {
		b.WriteString(p.st(title, p.th.dim, false))
		b.WriteString(p.st(" ", p.th.text, false))
	}
	b.WriteString(p.st(value, p.th.text, true))
	if sparkW > 0 {
		b.WriteString(p.st(" ", p.th.text, false))
		b.WriteString(p.st(spark, p.th.accent, false))
	}
	return b.String()
}

func renderCompactTiles(p painter, snap Snapshot, width int, opts renderOptions) []string {
	cols := compactTileCols(width)
	gap := 2
	if cols == 1 {
		gap = 0
	}
	colW := (width - (cols-1)*gap) / cols
	if colW < 1 {
		colW = width
	}
	tiles := buildMiniTiles(snap, colW, opts)
	var lines []string
	for i := 0; i < len(tiles); i += cols {
		var b strings.Builder
		for j := 0; j < cols && i+j < len(tiles); j++ {
			if j > 0 {
				b.WriteString(p.st(strings.Repeat(" ", gap), p.th.text, false))
			}
			cell := paintMiniTile(p, tiles[i+j], colW, opts)
			b.WriteString(p.pad(cell, colW))
		}
		lines = append(lines, b.String())
	}
	return lines
}
