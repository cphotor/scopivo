package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func mkfile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParsePCIeGen(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"2.5 GT/s PCIe", 1},
		{"5.0 GT/s PCIe", 2},
		{"8.0 GT/s PCIe", 3},
		{"16.0 GT/s PCIe", 4},
		{"32.0 GT/s PCIe", 5},
		{"64.0 GT/s PCIe", 6},
	}
	for _, c := range cases {
		got := parsePCIeGen(c.in)
		if got == nil || *got != c.want {
			t.Errorf("parsePCIeGen(%q) = %v, want %d", c.in, got, c.want)
		}
	}
	if parsePCIeGen("") != nil || parsePCIeGen("unknown") != nil {
		t.Error("unknown speed must yield nil")
	}
}

func TestParseCPUInfoAndStat(t *testing.T) {
	info := `processor	: 0
model name	: Test CPU
physical id	: 0
core id		: 0

processor	: 1
model name	: Test CPU
physical id	: 0
core id		: 0

processor	: 2
model name	: Test CPU
physical id	: 0
core id		: 1

processor	: 3
model name	: Test CPU
physical id	: 0
core id		: 1
`
	model, threads, cores := parseCPUInfo(info)
	if model != "Test CPU" || threads != 4 || cores != 2 {
		t.Fatalf("parseCPUInfo = %q %d %d, want Test CPU 4 2", model, threads, cores)
	}
	total, idle, ok := parseCPUStat("cpu  100 0 100 800 100 0 0 0 0 0\ncpu0 1 2 3 4\n")
	if !ok || total != 1100 || idle != 900 {
		t.Fatalf("parseCPUStat = %d %d %v, want 1100 900 true", total, idle, ok)
	}
}

func TestParseRootDeviceAndDiskstats(t *testing.T) {
	dev := parseRootDevice("/dev/sda1 / ext4 rw 0 0\nproc /proc proc rw 0 0\n")
	if dev != "sda1" {
		t.Fatalf("root device = %q", dev)
	}
	r, w, ok := parseDiskstats("8 0 sda 1 0 10 0 0 0 20 0 0 0 0\n8 1 sda1 5 0 1000 0 0 0 2000 0 0 0 0\n", "sda1")
	if !ok || r != 1000 || w != 2000 {
		t.Fatalf("diskstats = %d %d %v", r, w, ok)
	}
	if _, _, ok := parseDiskstats("8 1 sda1 5 0 1000\n", "sda1"); ok {
		t.Fatal("short diskstats line must not parse")
	}
}

func TestHardwareSamplerEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	sys := filepath.Join(tmp, "sys")
	proc := filepath.Join(tmp, "proc")
	dev := filepath.Join(sys, "class", "drm", "card1", "device")
	// A non-GPU card that must be ignored.
	mkfile(t, filepath.Join(sys, "class", "drm", "card0", "device", "uevent"), "DRIVER=i915\n")

	mkfile(t, filepath.Join(dev, "uevent"), "DRIVER=amdgpu\nPCI_SLOT_NAME=0000:03:00.0\n")
	mkfile(t, filepath.Join(dev, "gpu_busy_percent"), "42\n")
	mkfile(t, filepath.Join(dev, "mem_busy_percent"), "7\n")
	mkfile(t, filepath.Join(dev, "mem_info_vram_total"), "8589934592\n") // 8 GiB
	mkfile(t, filepath.Join(dev, "mem_info_vram_used"), "2147483648\n")  // 2 GiB
	mkfile(t, filepath.Join(dev, "mem_info_gtt_total"), "4294967296\n")
	mkfile(t, filepath.Join(dev, "mem_info_gtt_used"), "1073741824\n")
	hw := filepath.Join(dev, "hwmon", "hwmon3")
	mkfile(t, filepath.Join(hw, "temp1_label"), "edge\n")
	mkfile(t, filepath.Join(hw, "temp1_input"), "55000\n")
	mkfile(t, filepath.Join(hw, "temp2_label"), "junction\n")
	mkfile(t, filepath.Join(hw, "temp2_input"), "70000\n")
	mkfile(t, filepath.Join(hw, "temp3_label"), "mem\n")
	mkfile(t, filepath.Join(hw, "temp3_input"), "60000\n")
	mkfile(t, filepath.Join(hw, "power1_average"), "150000000\n")
	mkfile(t, filepath.Join(hw, "power1_cap"), "200000000\n")
	mkfile(t, filepath.Join(hw, "fan1_input"), "1500\n")
	mkfile(t, filepath.Join(hw, "fan1_max"), "3000\n")
	mkfile(t, filepath.Join(hw, "freq1_label"), "sclk\n")
	mkfile(t, filepath.Join(hw, "freq1_input"), "2000000000\n")
	mkfile(t, filepath.Join(hw, "freq2_label"), "mclk\n")
	mkfile(t, filepath.Join(hw, "freq2_input"), "1000000000\n")
	mkfile(t, filepath.Join(dev, "current_link_speed"), "16.0 GT/s PCIe\n")
	mkfile(t, filepath.Join(dev, "max_link_speed"), "32.0 GT/s PCIe\n")
	mkfile(t, filepath.Join(dev, "current_link_width"), "8\n")
	mkfile(t, filepath.Join(dev, "max_link_width"), "16\n")

	mkfile(t, filepath.Join(proc, "cpuinfo"), "processor : 0\nmodel name : Test CPU\nphysical id : 0\ncore id : 0\n\nprocessor : 1\nmodel name : Test CPU\nphysical id : 0\ncore id : 0\n")
	mkfile(t, filepath.Join(proc, "stat"), "cpu  100 0 100 800 100 0 0 0 0 0\n")
	mkfile(t, filepath.Join(proc, "loadavg"), "1.25 0.50 0.10 1/100 12345\n")
	mkfile(t, filepath.Join(proc, "meminfo"), "MemTotal:        8388608 kB\nMemFree:         1048576 kB\nMemAvailable:    6291456 kB\nSwapTotal:       2097152 kB\nSwapFree:        1572864 kB\n")
	mkfile(t, filepath.Join(proc, "mounts"), "/dev/sda1 / ext4 rw,relatime 0 0\n")
	mkfile(t, filepath.Join(proc, "diskstats"), "8 1 sda1 5 0 1000 0 0 0 2000 0 0 0 0\n")

	s := &HardwareSampler{
		sysRoot:  sys,
		procRoot: proc,
		execCommand: func(name string, args ...string) ([]byte, error) {
			if name == "rocm-smi" {
				return []byte("GPU[0] : Card Series: AMD Radeon RX 6800 XT\n"), nil
			}
			return nil, os.ErrNotExist
		},
		statfsFn: func(path string) (uint64, uint64, error) {
			return uint64(100 * gib), uint64(25 * gib), nil
		},
	}
	h1 := s.Sample(100, 0)
	g := h1.GPU
	if g == nil {
		t.Fatal("GPU not discovered")
	}
	if g.Name != "AMD Radeon RX 6800 XT" || g.PCI != "0000:03:00.0" || g.Driver != "amdgpu" {
		t.Errorf("GPU identity = %+v", g)
	}
	check := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("util", g.UtilPct, 42)
	check("mem_busy", g.MemBusyPct, 7)
	check("vram_used_gb", g.MemUsedGB, 2)
	check("vram_total_gb", g.MemTotalGB, 8)
	check("gtt_used_gb", g.GTTUsedGB, 1)
	check("gtt_total_gb", g.GTTTotalGB, 4)
	check("temp_edge", g.TempEdge, 55)
	check("temp_junction", g.TempJunction, 70)
	check("temp_mem", g.TempMem, 60)
	check("power_w", g.PowerW, 150)
	check("power_cap_w", g.PowerCapW, 200)
	check("fan_rpm", g.FanRPM, 1500)
	check("fan_pct", g.FanPct, 50)
	check("sclk", g.SclkMHz, 2000)
	check("mclk", g.MclkMHz, 1000)
	if g.PCIeGen == nil || *g.PCIeGen != 4 || g.PCIeMaxGen == nil || *g.PCIeMaxGen != 5 {
		t.Errorf("pcie gen = %v max %v", g.PCIeGen, g.PCIeMaxGen)
	}
	if g.PCIeWidth == nil || *g.PCIeWidth != 8 || g.PCIeMaxWidth == nil || *g.PCIeMaxWidth != 16 {
		t.Errorf("pcie width = %v max %v", g.PCIeWidth, g.PCIeMaxWidth)
	}
	// First sample: no differential values yet, never invented zeros.
	if h1.CPU.PCT != nil {
		t.Errorf("first CPU sample must be nil, got %v", *h1.CPU.PCT)
	}
	if h1.Disk.ReadMBs != nil || h1.Disk.WriteMBs != nil {
		t.Errorf("first disk sample must be nil, got %v %v", h1.Disk.ReadMBs, h1.Disk.WriteMBs)
	}
	if h1.CPU.Cores != 1 || h1.CPU.Threads != 2 || h1.CPU.Model != "Test CPU" {
		t.Errorf("CPU static = %+v", h1.CPU)
	}
	check("load1", h1.CPU.Load1, 1.25)
	check("ram_total_gb", h1.Memory.TotalGB, 8)
	check("ram_available_gb", h1.Memory.AvailableGB, 6)
	check("ram_used_gb", h1.Memory.UsedGB, 2)
	check("swap_total_gb", h1.Memory.SwapTotalGB, 2)
	check("swap_used_gb", h1.Memory.SwapUsedGB, 0.5)
	check("root_total_gb", h1.Disk.RootTotalGB, 100)
	check("root_used_gb", h1.Disk.RootUsedGB, 75)
	check("root_pct", h1.Disk.RootPct, 75)
	if h1.Disk.Device != "sda1" {
		t.Errorf("disk device = %q", h1.Disk.Device)
	}

	// Second sample two seconds later with updated counters.
	mkfile(t, filepath.Join(proc, "stat"), "cpu  400 0 300 2000 200 0 0 0 0 0\n")
	mkfile(t, filepath.Join(proc, "diskstats"), "8 1 sda1 5 0 3048 0 0 0 5096 0 0 0 0\n")
	h2 := s.Sample(102, 0)
	wantCPU := 500.0 / 1800.0 * 100.0
	if h2.CPU.PCT == nil || math.Abs(*h2.CPU.PCT-wantCPU) > 1e-9 {
		t.Errorf("CPU pct = %v, want %v", h2.CPU.PCT, wantCPU)
	}
	wantRead := 2048.0 * 512 / (1024 * 1024) / 2.0
	wantWrite := 3096.0 * 512 / (1024 * 1024) / 2.0
	if h2.Disk.ReadMBs == nil || math.Abs(*h2.Disk.ReadMBs-wantRead) > 1e-9 {
		t.Errorf("disk read = %v, want %v", h2.Disk.ReadMBs, wantRead)
	}
	if h2.Disk.WriteMBs == nil || math.Abs(*h2.Disk.WriteMBs-wantWrite) > 1e-9 {
		t.Errorf("disk write = %v, want %v", h2.Disk.WriteMBs, wantWrite)
	}
}

func TestHardwareMissingIsNotZero(t *testing.T) {
	tmp := t.TempDir()
	s := &HardwareSampler{sysRoot: filepath.Join(tmp, "sys"), procRoot: filepath.Join(tmp, "proc"), statfsFn: func(string) (uint64, uint64, error) { return 0, 0, os.ErrNotExist }}
	h := s.Sample(100, 0)
	if h.GPU != nil {
		t.Errorf("GPU should be nil without sysfs, got %+v", h.GPU)
	}
	if h.CPU.PCT != nil || h.Disk.ReadMBs != nil || h.Memory.TotalGB != nil || h.Disk.RootTotalGB != nil {
		t.Errorf("missing hardware must stay nil: %+v", h)
	}
}

func TestFindLlamaProcessAndProcStart(t *testing.T) {
	tmp := t.TempDir()
	proc := filepath.Join(tmp, "proc")
	logPath := filepath.Join(tmp, "llama.log")
	mkfile(t, logPath, "")
	mkfile(t, filepath.Join(proc, "stat"), "cpu  1 2 3 4\nbtime 1000\n")
	bin := "/opt/llama.cpp/bin/llama-server"
	cmd := []byte(bin + "\x00--host\x00127.0.0.1\x00--port\x008081\x00--metrics\x00")
	mkfile(t, filepath.Join(proc, "555", "cmdline"), string(cmd))
	// /proc/555/stat: pid, comm, then state + fields; starttime is field 22 (suffix index 19).
	fields := make([]string, 22)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[19] = "100" // start time ticks -> 1s after btime
	mkfile(t, filepath.Join(proc, "555", "stat"), "555 (llama-server) "+joinFields(fields)+"\n")
	if err := os.MkdirAll(filepath.Join(proc, "555", "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(logPath, filepath.Join(proc, "555", "fd", "1")); err != nil {
		t.Fatal(err)
	}
	// Another server on a different port must not match.
	mkfile(t, filepath.Join(proc, "777", "cmdline"), string([]byte(bin+"\x00--port\x008082\x00")))
	mkfile(t, filepath.Join(proc, "777", "stat"), "777 (llama-server) "+joinFields(fields)+"\n")

	info, ok := findLlamaProcess(8081, proc)
	if !ok {
		t.Fatal("llama-server not found")
	}
	if info.PID != 555 || info.StartEpoch != 1001 || info.LogPath != logPath {
		t.Errorf("proc info = %+v", info)
	}
	if len(info.Cmdline) != 6 || info.Cmdline[0] != bin {
		t.Errorf("cmdline = %v", info.Cmdline)
	}
	if _, ok := findLlamaProcess(9999, proc); ok {
		t.Error("unexpected match for unused port")
	}
	if got := procStartEpoch(555, proc); got != 1001 {
		t.Errorf("procStartEpoch = %v, want 1001", got)
	}
}

func joinFields(fields []string) string {
	out := ""
	for i, f := range fields {
		if i > 0 {
			out += " "
		}
		out += f
	}
	return out
}
