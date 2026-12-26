package main

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const gib = 1024.0 * 1024.0 * 1024.0

type hardwareSource interface {
	Sample(now float64, pid int) Hardware
}

type cpuCounters struct {
	total uint64
	idle  uint64
}

type diskCounters struct {
	readSectors  uint64
	writeSectors uint64
}

type procCounters struct {
	pid  int
	heap uint64
}

// HardwareSampler reads GPU sysfs, /proc CPU/RAM/disk and one process without root.
type HardwareSampler struct {
	sysRoot  string
	procRoot string

	gpuSearched bool
	gpuDir      string
	gpuName     string
	nameLoaded  bool

	execCommand func(name string, args ...string) ([]byte, error)
	statfsFn    func(path string) (uint64, uint64, error)

	prevCPU    *cpuCounters
	prevCPUAt  float64
	prevDisk   *diskCounters
	prevDiskAt float64
	prevProc   *procCounters
	prevProcAt float64
}

func newHardwareSampler() *HardwareSampler {
	return &HardwareSampler{
		sysRoot:  "/sys",
		procRoot: "/proc",
		execCommand: func(name string, args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
			defer cancel()
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		},
		statfsFn: func(path string) (uint64, uint64, error) {
			var st unix.Statfs_t
			if err := unix.Statfs(path, &st); err != nil {
				return 0, 0, err
			}
			return st.Blocks * uint64(st.Bsize), st.Bfree * uint64(st.Bsize), nil
		},
	}
}

func readSysNum(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.Fields(s)[0], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func readSysStr(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Sample returns the current hardware snapshot. now is Unix epoch seconds.
func (s *HardwareSampler) Sample(now float64, pid int) Hardware {
	var h Hardware
	h.GPU = s.sampleGPU()
	h.CPU = s.sampleCPU(now)
	h.Memory = s.sampleMemory()
	h.Disk = s.sampleDisk(now)
	if pid > 0 {
		h.Process = s.sampleProcess(pid, now)
	} else {
		s.prevProc = nil
	}
	return h
}

func (s *HardwareSampler) discoverGPU() {
	if s.gpuSearched {
		return
	}
	s.gpuSearched = true
	matches, _ := filepath.Glob(filepath.Join(s.sysRoot, "class", "drm", "card[0-9]*"))
	sort.Strings(matches)
	bestScore, bestVRAM := -1, uint64(0)
	for _, card := range matches {
		dev := filepath.Join(card, "device")
		_, hasBusy := readSysNum(filepath.Join(dev, "gpu_busy_percent"))
		vram, hasVRAM := readSysNum(filepath.Join(dev, "mem_info_vram_total"))
		if !hasBusy && !hasVRAM {
			continue
		}
		score := 0
		if hasBusy {
			score += 2
		}
		if hasVRAM && vram > 0 {
			score += 2
		}
		v := uint64(0)
		if hasVRAM && vram > 0 {
			v = uint64(vram)
		}
		if score > bestScore || (score == bestScore && v > bestVRAM) {
			bestScore, bestVRAM, s.gpuDir = score, v, dev
		}
	}
}

var reCardSeries = regexp.MustCompile(`Card Series:\s*(.+)$`)

func (s *HardwareSampler) gpuDisplayName() string {
	if s.nameLoaded {
		return s.gpuName
	}
	s.nameLoaded = true
	if s.gpuDir == "" {
		return ""
	}
	run := s.execCommand
	if run == nil {
		run = func(name string, args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
			defer cancel()
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		}
	}
	if out, err := run("rocm-smi", "--showproductname"); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if m := reCardSeries.FindStringSubmatch(line); m != nil {
				name := strings.TrimSpace(m[1])
				if name != "" {
					s.gpuName = name
					return s.gpuName
				}
			}
		}
	}
	uevent := readSysStr(filepath.Join(s.gpuDir, "uevent"))
	slot := ""
	for _, line := range strings.Split(uevent, "\n") {
		if strings.HasPrefix(line, "PCI_SLOT_NAME=") {
			slot = strings.TrimPrefix(line, "PCI_SLOT_NAME=")
		}
	}
	if slot != "" {
		if out, err := run("lspci", "-s", slot); err == nil {
			line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
			if i := strings.Index(line, "controller: "); i >= 0 {
				rest := strings.TrimSpace(line[i+len("controller: "):])
				if j := strings.Index(rest, " (rev "); j >= 0 {
					rest = rest[:j]
				}
				if rest != "" {
					s.gpuName = rest
					return s.gpuName
				}
			}
		}
	}
	return ""
}

func parsePCIeGen(speed string) *int {
	fields := strings.Fields(speed)
	if len(fields) == 0 {
		return nil
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return nil
	}
	if v >= 64-0.5 {
		return iptr(6)
	}
	if v >= 32-0.5 {
		return iptr(5)
	}
	if v >= 16-0.5 {
		return iptr(4)
	}
	if v >= 8-0.5 {
		return iptr(3)
	}
	if v >= 5-0.5 {
		return iptr(2)
	}
	if v >= 2.4 {
		return iptr(1)
	}
	return nil
}

func (s *HardwareSampler) sampleGPU() *GPUInfo {
	s.discoverGPU()
	if s.gpuDir == "" {
		return nil
	}
	dev := s.gpuDir
	g := &GPUInfo{Name: s.gpuDisplayName()}
	// PCI address / driver from uevent
	uevent := readSysStr(filepath.Join(dev, "uevent"))
	for _, line := range strings.Split(uevent, "\n") {
		if strings.HasPrefix(line, "PCI_SLOT_NAME=") {
			g.PCI = strings.TrimPrefix(line, "PCI_SLOT_NAME=")
		} else if strings.HasPrefix(line, "DRIVER=") {
			g.Driver = strings.TrimPrefix(line, "DRIVER=")
		}
	}
	if v, ok := readSysNum(filepath.Join(dev, "gpu_busy_percent")); ok {
		g.UtilPct = fptr(v)
	}
	if v, ok := readSysNum(filepath.Join(dev, "mem_busy_percent")); ok {
		g.MemBusyPct = fptr(v)
	}
	if total, ok := readSysNum(filepath.Join(dev, "mem_info_vram_total")); ok && total > 0 {
		g.MemTotalGB = fptr(total / gib)
		if used, ok := readSysNum(filepath.Join(dev, "mem_info_vram_used")); ok {
			g.MemUsedGB = fptr(used / gib)
			g.MemUsedPct = fptr(used / total * 100)
		}
	}
	if total, ok := readSysNum(filepath.Join(dev, "mem_info_gtt_total")); ok && total > 0 {
		g.GTTTotalGB = fptr(total / gib)
		if used, ok := readSysNum(filepath.Join(dev, "mem_info_gtt_used")); ok {
			g.GTTUsedGB = fptr(used / gib)
		}
	}
	// hwmon sensors
	hwmons, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*"))
	sort.Strings(hwmons)
	if len(hwmons) > 0 {
		hw := hwmons[0]
		inputs, _ := filepath.Glob(filepath.Join(hw, "temp*_input"))
		sort.Strings(inputs)
		for _, input := range inputs {
			val, ok := readSysNum(input)
			if !ok {
				continue
			}
			c := val / 1000.0
			label := strings.ToLower(readSysStr(strings.TrimSuffix(input, "_input") + "_label"))
			switch {
			case strings.Contains(label, "edge"):
				g.TempEdge = fptr(c)
			case strings.Contains(label, "junction"):
				g.TempJunction = fptr(c)
			case strings.Contains(label, "mem"):
				g.TempMem = fptr(c)
			default:
				base := filepath.Base(input)
				switch {
				case strings.HasPrefix(base, "temp1_"):
					if g.TempEdge == nil {
						g.TempEdge = fptr(c)
					}
				case strings.HasPrefix(base, "temp2_"):
					if g.TempJunction == nil {
						g.TempJunction = fptr(c)
					}
				case strings.HasPrefix(base, "temp3_"):
					if g.TempMem == nil {
						g.TempMem = fptr(c)
					}
				}
			}
		}
		if v, ok := readSysNum(filepath.Join(hw, "power1_average")); ok {
			g.PowerW = fptr(v / 1e6)
		} else if v, ok := readSysNum(filepath.Join(hw, "power1_input")); ok {
			g.PowerW = fptr(v / 1e6)
		}
		if v, ok := readSysNum(filepath.Join(hw, "power1_cap")); ok {
			g.PowerCapW = fptr(v / 1e6)
		}
		if v, ok := readSysNum(filepath.Join(hw, "fan1_input")); ok {
			g.FanRPM = fptr(v)
		}
		if v, ok := readSysNum(filepath.Join(hw, "fan1_max")); ok && v > 0 {
			g.FanMaxRPM = fptr(v)
			if g.FanRPM != nil {
				g.FanPct = fptr(*g.FanRPM / v * 100)
			}
		}
		labelFiles, _ := filepath.Glob(filepath.Join(hw, "freq*_label"))
		for _, lf := range labelFiles {
			label := strings.ToLower(readSysStr(lf))
			val, ok := readSysNum(strings.TrimSuffix(lf, "_label") + "_input")
			if !ok {
				continue
			}
			mhz := val / 1e6
			if label == "sclk" {
				g.SclkMHz = fptr(mhz)
			} else if label == "mclk" {
				g.MclkMHz = fptr(mhz)
			}
		}
		if g.SclkMHz == nil {
			if v, ok := readSysNum(filepath.Join(hw, "freq1_input")); ok {
				g.SclkMHz = fptr(v / 1e6)
			}
		}
		if g.MclkMHz == nil {
			if v, ok := readSysNum(filepath.Join(hw, "freq2_input")); ok {
				g.MclkMHz = fptr(v / 1e6)
			}
		}
	}
	g.PCIeSpeed = readSysStr(filepath.Join(dev, "current_link_speed"))
	g.PCIeMaxSpeed = readSysStr(filepath.Join(dev, "max_link_speed"))
	g.PCIeGen = parsePCIeGen(g.PCIeSpeed)
	g.PCIeMaxGen = parsePCIeGen(g.PCIeMaxSpeed)
	if v, ok := readSysNum(filepath.Join(dev, "current_link_width")); ok {
		g.PCIeWidth = iptr(int(v))
	}
	if v, ok := readSysNum(filepath.Join(dev, "max_link_width")); ok {
		g.PCIeMaxWidth = iptr(int(v))
	}
	return g
}

func parseCPUInfo(text string) (model string, threads, cores int) {
	coreSet := map[string]struct{}{}
	var phys, core string
	flush := func() {
		if core != "" {
			key := phys + ":" + core
			coreSet[key] = struct{}{}
		}
		phys, core = "", ""
	}
	hasCore := false
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		switch key {
		case "processor":
			threads++
		case "model name":
			if model == "" {
				model = val
			}
		case "core id":
			core = val
			hasCore = true
		case "physical id":
			phys = val
		}
	}
	flush()
	if hasCore && len(coreSet) > 0 {
		cores = len(coreSet)
	} else {
		cores = threads
	}
	return model, threads, cores
}

func parseCPUStat(text string) (total, idle uint64, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "cpu ") {
			fields := strings.Fields(line)[1:]
			if len(fields) < 5 {
				return 0, 0, false
			}
			var vals []uint64
			for i := 0; i < len(fields) && i < 8; i++ {
				v, err := strconv.ParseUint(fields[i], 10, 64)
				if err != nil {
					return 0, 0, false
				}
				vals = append(vals, v)
			}
			for _, v := range vals {
				total += v
			}
			idle = vals[3] + vals[4]
			return total, idle, true
		}
	}
	return 0, 0, false
}

func (s *HardwareSampler) sampleCPU(now float64) CPUInfo {
	var c CPUInfo
	if data, err := os.ReadFile(filepath.Join(s.procRoot, "cpuinfo")); err == nil {
		c.Model, c.Threads, c.Cores = parseCPUInfo(string(data))
	}
	if data, err := os.ReadFile(filepath.Join(s.procRoot, "stat")); err == nil {
		if total, idle, ok := parseCPUStat(string(data)); ok {
			if s.prevCPU != nil && now > s.prevCPUAt && total >= s.prevCPU.total && idle >= s.prevCPU.idle {
				dt := now - s.prevCPUAt
				dTotal := float64(total - s.prevCPU.total)
				dIdle := float64(idle - s.prevCPU.idle)
				if dt > 0 && dTotal > 0 {
					pct := (1.0 - dIdle/dTotal) * 100.0
					if pct < 0 {
						pct = 0
					}
					if pct > 100 {
						pct = 100
					}
					c.PCT = fptr(pct)
				}
			}
			s.prevCPU = &cpuCounters{total: total, idle: idle}
			s.prevCPUAt = now
		}
	}
	if data, err := os.ReadFile(filepath.Join(s.procRoot, "loadavg")); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				c.Load1 = fptr(v)
			}
			if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
				c.Load5 = fptr(v)
			}
			if v, err := strconv.ParseFloat(fields[2], 64); err == nil {
				c.Load15 = fptr(v)
			}
		}
	}
	return c
}

func parseMeminfo(text string) map[string]uint64 {
	out := map[string]uint64{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		out[strings.TrimSpace(parts[0])] = v * 1024 // kB -> bytes
	}
	return out
}

func (s *HardwareSampler) sampleMemory() MemoryInfo {
	var m MemoryInfo
	data, err := os.ReadFile(filepath.Join(s.procRoot, "meminfo"))
	if err != nil {
		return m
	}
	vals := parseMeminfo(string(data))
	if total, ok := vals["MemTotal"]; ok && total > 0 {
		m.TotalGB = fptr(float64(total) / gib)
		avail, ok := vals["MemAvailable"]
		if !ok {
			avail = vals["MemFree"]
		}
		m.AvailableGB = fptr(float64(avail) / gib)
		if avail <= total {
			m.UsedGB = fptr(float64(total-avail) / gib)
		}
	}
	if total, ok := vals["SwapTotal"]; ok {
		m.SwapTotalGB = fptr(float64(total) / gib)
		free := vals["SwapFree"]
		if free <= total {
			m.SwapUsedGB = fptr(float64(total-free) / gib)
		}
	}
	return m
}

func parseRootDevice(mounts string) string {
	for _, line := range strings.Split(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == "/" {
			dev := fields[0]
			if strings.HasPrefix(dev, "/dev/") {
				return filepath.Base(dev)
			}
			return ""
		}
	}
	return ""
}

func parseDiskstats(text, dev string) (readSectors, writeSectors uint64, ok bool) {
	if dev == "" {
		return 0, 0, false
	}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 14 || fields[2] != dev {
			continue
		}
		r, err1 := strconv.ParseUint(fields[5], 10, 64)
		w, err2 := strconv.ParseUint(fields[9], 10, 64)
		if err1 != nil || err2 != nil {
			return 0, 0, false
		}
		return r, w, true
	}
	return 0, 0, false
}

func (s *HardwareSampler) sampleDisk(now float64) DiskInfo {
	var d DiskInfo
	dev := ""
	if mounts, err := os.ReadFile(filepath.Join(s.procRoot, "mounts")); err == nil {
		dev = parseRootDevice(string(mounts))
	}
	d.Device = dev
	if dev != "" {
		if data, err := os.ReadFile(filepath.Join(s.procRoot, "diskstats")); err == nil {
			if r, w, ok := parseDiskstats(string(data), dev); ok {
				if s.prevDisk != nil && now > s.prevDiskAt && r >= s.prevDisk.readSectors && w >= s.prevDisk.writeSectors {
					dt := now - s.prevDiskAt
					if dt > 0 {
						const bytesPerSector = 512.0
						const mib = 1024.0 * 1024.0
						d.ReadMBs = fptr(float64(r-s.prevDisk.readSectors) * bytesPerSector / mib / dt)
						d.WriteMBs = fptr(float64(w-s.prevDisk.writeSectors) * bytesPerSector / mib / dt)
					}
				}
				s.prevDisk = &diskCounters{readSectors: r, writeSectors: w}
				s.prevDiskAt = now
			}
		}
	}
	if s.statfsFn != nil {
		if total, free, err := s.statfsFn("/"); err == nil && total > 0 && free <= total {
			d.RootTotalGB = fptr(float64(total) / gib)
			used := total - free
			d.RootUsedGB = fptr(float64(used) / gib)
			d.RootPct = fptr(float64(used) / float64(total) * 100)
		}
	}
	return d
}

func (s *HardwareSampler) sampleProcess(pid int, now float64) *ProcessInfo {
	procDir := filepath.Join(s.procRoot, strconv.Itoa(pid))
	p := &ProcessInfo{PID: pid}
	gotAny := false
	if data, err := os.ReadFile(filepath.Join(procDir, "status")); err == nil {
		gotAny = true
		for _, line := range strings.Split(string(data), "\n") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				continue
			}
			val := strings.TrimSpace(parts[1])
			switch parts[0] {
			case "VmRSS":
				if kb, ok := firstUint(val); ok {
					p.RSSGB = fptr(float64(kb) * 1024 / gib)
				}
			case "Threads":
				if n, ok := firstUint(val); ok {
					p.Threads = fptr(float64(n))
				}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(procDir, "smaps_rollup")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "Pss:") {
				if kb, ok := firstUint(strings.TrimSpace(strings.TrimPrefix(line, "Pss:"))); ok {
					p.PSSGB = fptr(float64(kb) * 1024 / gib)
				}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(procDir, "stat")); err == nil {
		statText := string(data)
		if i := strings.LastIndexByte(statText, ')'); i >= 0 {
			fields := strings.Fields(statText[i+1:])
			if len(fields) >= 13 {
				ut, err1 := strconv.ParseUint(fields[11], 10, 64)
				st, err2 := strconv.ParseUint(fields[12], 10, 64)
				if err1 == nil && err2 == nil {
					ticks := ut + st
					if s.prevProc != nil && s.prevProc.pid == pid && now > s.prevProcAt && ticks >= s.prevProc.heap {
						dt := now - s.prevProcAt
						if dt > 0 {
							p.CPUPct = fptr(float64(ticks-s.prevProc.heap) / clockTicks / dt * 100)
						}
					}
					s.prevProc = &procCounters{pid: pid, heap: ticks}
					s.prevProcAt = now
				}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(procDir, "cmdline")); err == nil && len(data) > 0 {
		gotAny = true
		args := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
		p.Cmdline = strings.Join(args, " ")
	}
	if start := procStartEpoch(pid, s.procRoot); start > 0 {
		p.StartAt = start
		if now >= start {
			p.UptimeS = fptr(now - start)
		}
	}
	if !gotAny {
		return nil
	}
	return p
}

func firstUint(s string) (uint64, bool) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0, false
	}
	v, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
