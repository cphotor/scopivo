package main

import (
	"bytes"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	logTailBytes  = 512 * 1024
	maxRecentLogs = 200
	clockTicks    = 100.0 // Linux USER_HZ on the supported hosts
)

var (
	reLogTime    = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)\.(\d+)\s+`)
	reTimingHead = regexp.MustCompile(`id\s+(\d+)\s*\|\s*task\s+(\d+)\s*\|\s*(.*)$`)
	rePromptProc = regexp.MustCompile(`prompt processing,\s*n_tokens\s*=\s*(\d+),\s*progress\s*=\s*([\d.]+),\s*t\s*=\s*([\d.]+)\s*s\s*/\s*([\d.]+)\s*tokens per second`)
	reNGen       = regexp.MustCompile(`n_gen\s*=\s*(\d+),\s*tg\s*=\s*([\d.]+)\s*t/s,\s*tg_3s\s*=\s*([\d.]+)\s*t/s`)
	rePromptEval = regexp.MustCompile(`prompt eval time\s*=\s*([\d.]+)\s*ms\s*/\s*(\d+)\s*tokens\s*\([^)]*?([\d.]+)\s*tokens per second`)
	reEval       = regexp.MustCompile(`(?:^|\s)eval time\s*=\s*([\d.]+)\s*ms\s*/\s*(\d+)\s*tokens\s*\([^)]*?([\d.]+)\s*tokens per second`)
	reTotal      = regexp.MustCompile(`total time\s*=\s*([\d.]+)\s*ms\s*/\s*(\d+)\s*tokens`)
	reGraphs     = regexp.MustCompile(`graphs reused\s*=\s*(\d+)`)
	reLaunch     = regexp.MustCompile(`launch_slot_:\s*id\s+(\d+)\s*\|\s*task\s+(\d+)`)
	reRelease    = regexp.MustCompile(`release:\s*id\s+(\d+)\s*\|\s*task\s+(\d+)\s*\|\s*stop processing:\s*n_tokens\s*=\s*(\d+),\s*truncated\s*=\s*(\d+)`)
	reCancel     = regexp.MustCompile(`srv\s+stop:\s*cancel task,\s*id_task\s*=\s*(\d+)`)
	rePyroAnswer = regexp.MustCompile(`^(\d{2}):(\d{2}):(\d{2})Z (?:\[(\d+)\] )?read (\d+) of (\d+) tokens in ([\d.]+) s(?: \(([\d.]+) tok/s\))?.*? \| wrote (\d+) at ([\d.]+) tok/s, ([\d.]+) per pass(.*)$`)
)

type taskState struct {
	id               int
	slot             int
	promptTPS        *float64
	promptProgress   *float64
	genTPS           *float64
	gen3TPS          *float64
	decoded          int
	promptEvalMS     *float64
	promptEvalTokens *int
	promptEvalTPS    *float64
	evalMS           *float64
	outputTokens     *int
	evalTPS          *float64
	totalMS          *float64
	graphsReused     *int
	cancelled        bool
}

// LogWatcher follows a llama-server log file incrementally and derives recent
// completed requests plus the live prefill/decode speeds.
type LogWatcher struct {
	path         string
	procStart    float64
	nowFn        func() float64
	opened       bool
	inode        uint64
	offset       int64
	discardFirst bool
	buf          []byte
	tasks        map[int]*taskState
	recent       []RequestRecord
	lastPrompt   *float64
	lastGen      *float64
	lastGen3     *float64
	lastPromptID int
	lastGenID    int
}

func newLogWatcher(path string, procStart float64, nowFn func() float64) *LogWatcher {
	if nowFn == nil {
		nowFn = func() float64 { return float64(time.Now().UnixNano()) / 1e9 }
	}
	return &LogWatcher{
		path:      path,
		procStart: procStart,
		nowFn:     nowFn,
		tasks:     map[int]*taskState{},
	}
}

func inodeOf(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ino
	}
	return 0
}

// Poll reads any newly appended bytes. On first use it backfills the last
// 512 KiB. A truncated or rotated file restarts from offset zero.
func (w *LogWatcher) Poll() error {
	fi, err := os.Stat(w.path)
	if err != nil {
		return err
	}
	ino := inodeOf(fi)
	if !w.opened {
		w.opened = true
		w.inode = ino
		w.offset = 0
		w.buf = nil
		if fi.Size() > logTailBytes {
			w.offset = fi.Size() - logTailBytes
			w.discardFirst = true
		}
	} else if ino != w.inode || fi.Size() < w.offset {
		w.inode = ino
		w.offset = 0
		w.buf = nil
		w.discardFirst = false
		w.tasks = map[int]*taskState{}
		w.lastPrompt, w.lastGen, w.lastGen3 = nil, nil, nil
		w.lastPromptID, w.lastGenID = 0, 0
	}
	f, err := os.Open(w.path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(w.offset, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	w.offset += int64(len(data))
	if w.discardFirst {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return nil
		}
		data = data[i+1:]
		w.discardFirst = false
	}
	data = append(w.buf, data...)
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(data[:i]), "\r")
		w.parseLine(line)
		data = data[i+1:]
	}
	w.buf = append(w.buf[:0], data...)
	return nil
}

func (w *LogWatcher) lineTime(line string) float64 {
	if w.procStart > 0 {
		if m := reLogTime.FindStringSubmatch(line); m != nil {
			min, _ := strconv.ParseFloat(m[1], 64)
			sec, _ := strconv.ParseFloat(m[2], 64)
			ms, _ := strconv.ParseFloat(m[3], 64)
			us, _ := strconv.ParseFloat(m[4], 64)
			return w.procStart + min*60 + sec + ms/1000 + us/1e6
		}
	}
	return w.nowFn()
}

func (w *LogWatcher) task(id, slot int) *taskState {
	t := w.tasks[id]
	if t == nil {
		t = &taskState{id: id, slot: slot}
		w.tasks[id] = t
	}
	return t
}

func (w *LogWatcher) parseLine(line string) {
	if m := rePyroAnswer.FindStringSubmatch(line); m != nil {
		w.addPyroclastAnswer(m)
		return
	}
	if strings.Contains(line, "print_timing:") {
		m := reTimingHead.FindStringSubmatch(line)
		if m == nil {
			return
		}
		id, _ := strconv.Atoi(m[1])
		taskID, _ := strconv.Atoi(m[2])
		body := m[3]
		t := w.task(taskID, id)
		switch {
		case strings.Contains(body, "prompt processing,"):
			if p := rePromptProc.FindStringSubmatch(body); p != nil {
				tps, _ := strconv.ParseFloat(p[4], 64)
				prog, _ := strconv.ParseFloat(p[2], 64)
				t.promptTPS = fptr(tps)
				t.promptProgress = fptr(prog)
				w.lastPrompt = fptr(tps)
				w.lastPromptID = taskID
			}
		case strings.Contains(body, "n_gen ="):
			if p := reNGen.FindStringSubmatch(body); p != nil {
				n, _ := strconv.Atoi(p[1])
				tg, _ := strconv.ParseFloat(p[2], 64)
				tg3, _ := strconv.ParseFloat(p[3], 64)
				t.decoded = n
				t.genTPS = fptr(tg)
				t.gen3TPS = fptr(tg3)
				w.lastGen = fptr(tg)
				w.lastGen3 = fptr(tg3)
				w.lastGenID = taskID
			}
		case strings.Contains(body, "prompt eval time ="):
			if p := rePromptEval.FindStringSubmatch(body); p != nil {
				n, _ := strconv.Atoi(p[2])
				ms, _ := strconv.ParseFloat(p[1], 64)
				tps, _ := strconv.ParseFloat(p[3], 64)
				t.promptEvalMS = fptr(ms)
				t.promptEvalTokens = &n
				t.promptEvalTPS = fptr(tps)
			}
		case strings.Contains(body, "eval time ="):
			if p := reEval.FindStringSubmatch(body); p != nil {
				n, _ := strconv.Atoi(p[2])
				ms, _ := strconv.ParseFloat(p[1], 64)
				tps, _ := strconv.ParseFloat(p[3], 64)
				t.evalMS = fptr(ms)
				t.outputTokens = &n
				t.evalTPS = fptr(tps)
			}
		case strings.Contains(body, "total time ="):
			if p := reTotal.FindStringSubmatch(body); p != nil {
				ms, _ := strconv.ParseFloat(p[1], 64)
				t.totalMS = fptr(ms)
			}
		case strings.Contains(body, "graphs reused ="):
			if p := reGraphs.FindStringSubmatch(body); p != nil {
				n, _ := strconv.Atoi(p[1])
				t.graphsReused = &n
			}
		}
		return
	}
	if strings.Contains(line, "launch_slot_:") {
		if p := reLaunch.FindStringSubmatch(line); p != nil {
			id, _ := strconv.Atoi(p[1])
			taskID, _ := strconv.Atoi(p[2])
			w.task(taskID, id)
		}
		return
	}
	if strings.Contains(line, "release:") {
		if p := reRelease.FindStringSubmatch(line); p != nil {
			id, _ := strconv.Atoi(p[1])
			taskID, _ := strconv.Atoi(p[2])
			ntok, _ := strconv.Atoi(p[3])
			w.finishTask(id, taskID, ntok, w.lineTime(line))
		}
		return
	}
	if strings.Contains(line, "cancel task") && strings.Contains(line, "id_task") {
		if p := reCancel.FindStringSubmatch(line); p != nil {
			taskID, _ := strconv.Atoi(p[1])
			if t := w.tasks[taskID]; t != nil {
				t.cancelled = true
			}
		}
	}
}

func (w *LogWatcher) pyroclastLineTime(h, m, s int) float64 {
	now := w.nowFn()
	day := math.Floor(now/86400) * 86400
	t := day + float64(h*3600+m*60+s)
	if t > now+2 {
		t -= 86400
	}
	return t
}

// addPyroclastAnswer turns one Pyroclast completion summary line into a
// RequestRecord. The line format is:
//
//	01:51:45Z [slot] read FRESH of TOTAL tokens in X.XX s[(R tok/s)][ (conversation restored)] | wrote N at TPS tok/s, STEP per pass[, P% of experts in VRAM][ | ...] | finish
func (w *LogWatcher) addPyroclastAnswer(m []string) {
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	slot := 0
	if m[4] != "" {
		slot, _ = strconv.Atoi(m[4])
	}
	fresh, _ := strconv.Atoi(m[5])
	total, _ := strconv.Atoi(m[6])
	readSec, _ := strconv.ParseFloat(m[7], 64)
	readTPS := 0.0
	if m[8] != "" {
		readTPS, _ = strconv.ParseFloat(m[8], 64)
	} else if readSec > 0 && fresh > 0 {
		readTPS = float64(fresh) / readSec
	}
	wrote, _ := strconv.Atoi(m[9])
	tps, _ := strconv.ParseFloat(m[10], 64)
	finish := ""
	if i := strings.LastIndex(m[12], " | "); i >= 0 {
		finish = strings.TrimSpace(m[12][i+3:])
	}
	status := ""
	note := ""
	switch finish {
	case "stop", "length", "tool_calls":
		status = "Done"
	case "cancelled":
		status = "Stopped"
		note = "cancelled"
	case "broken off":
		status = "Stopped"
		note = "broken off"
	}
	rec := RequestRecord{
		Slot:   slot,
		Time:   w.pyroclastLineTime(h, min, sec),
		Status: status,
		Note:   note,
	}
	rec.PromptTokens = fptr(float64(total))
	if total >= fresh {
		rec.ReusedTokens = fptr(float64(total - fresh))
	}
	rec.OutputTokens = fptr(float64(wrote))
	if tps > 0 {
		rec.TPS = fptr(tps)
	}
	if readSec > 0 || fresh > 0 {
		readMS := readSec * 1000
		rec.PromptEvalMS = fptr(readMS)
		if readTPS > 0 {
			rec.PromptEvalTPS = fptr(readTPS)
		}
	}
	if wrote > 1 && tps > 0 {
		evalMS := float64(wrote-1) / tps * 1000
		rec.EvalMS = fptr(evalMS)
		if rec.PromptEvalMS != nil {
			totalMS := *rec.PromptEvalMS + evalMS
			rec.TotalMS = fptr(totalMS)
			rec.DurationS = fptr(totalMS / 1000.0)
		}
	}
	if total+wrote > 0 {
		rec.CtxAfter = fptr(float64(total + wrote))
	}
	w.recent = append([]RequestRecord{rec}, w.recent...)
	if len(w.recent) > maxRecentLogs {
		w.recent = w.recent[:maxRecentLogs]
	}
}

func (w *LogWatcher) finishTask(slot, taskID, ctxTokens int, when float64) {
	t := w.tasks[taskID]
	delete(w.tasks, taskID)
	if w.lastGenID == taskID {
		w.lastGen, w.lastGen3, w.lastGenID = nil, nil, 0
	}
	if w.lastPromptID == taskID {
		w.lastPrompt, w.lastPromptID = nil, 0
	}
	if t == nil {
		return
	}
	rec := RequestRecord{
		TaskID:   taskID,
		Slot:     slot,
		Time:     when,
		CtxAfter: fptr(float64(ctxTokens)),
	}
	rec.PromptEvalMS = copyF(t.promptEvalMS)
	rec.PromptEvalTPS = copyF(t.promptEvalTPS)
	rec.EvalMS = copyF(t.evalMS)
	rec.GraphsReused = copyI(t.graphsReused)
	if t.totalMS != nil {
		rec.TotalMS = fptr(*t.totalMS)
		rec.DurationS = fptr(*t.totalMS / 1000.0)
	}
	if t.outputTokens != nil {
		rec.OutputTokens = fptr(float64(*t.outputTokens))
	}
	if t.evalTPS != nil {
		rec.TPS = fptr(*t.evalTPS)
	} else if t.outputTokens != nil && t.evalMS != nil && *t.outputTokens >= 2 && *t.evalMS > 0 {
		rec.TPS = fptr(float64(*t.outputTokens) / (*t.evalMS / 1000.0))
	}
	if t.evalMS != nil && !t.cancelled {
		rec.Status = "Done"
	} else {
		rec.Status = "Stopped"
		if t.cancelled {
			rec.Note = "cancelled"
		}
	}
	if rec.OutputTokens != nil {
		out := *rec.OutputTokens
		promptTotal := float64(ctxTokens) - out
		if promptTotal < out {
			promptTotal = out
		}
		rec.PromptTokens = fptr(promptTotal)
		if t.promptEvalTokens != nil {
			reused := promptTotal - float64(*t.promptEvalTokens)
			if reused < 0 {
				reused = 0
			}
			rec.ReusedTokens = fptr(reused)
		}
	}
	w.recent = append([]RequestRecord{rec}, w.recent...)
	if len(w.recent) > maxRecentLogs {
		w.recent = w.recent[:maxRecentLogs]
	}
}

// Recent returns a copy of the completed request log, newest first.
func (w *LogWatcher) Recent() []RequestRecord {
	if w == nil {
		return nil
	}
	out := make([]RequestRecord, len(w.recent))
	for i, r := range w.recent {
		out[i] = copyRequest(r)
	}
	return out
}

// LatestSpeeds returns the most recent prefill/generation speeds seen in the log.
func (w *LogWatcher) LatestSpeeds() (prompt, gen, gen3 *float64) {
	if w == nil {
		return nil, nil, nil
	}
	return copyF(w.lastPrompt), copyF(w.lastGen), copyF(w.lastGen3)
}

// TaskSpeeds returns speeds recorded for a specific task id.
func (w *LogWatcher) TaskSpeeds(taskID int) (prompt, gen, gen3 *float64) {
	if w == nil {
		return nil, nil, nil
	}
	t := w.tasks[taskID]
	if t == nil {
		return nil, nil, nil
	}
	return copyF(t.promptTPS), copyF(t.genTPS), copyF(t.gen3TPS)
}

func (w *LogWatcher) taskKnownGen(taskID int) bool {
	if w == nil {
		return false
	}
	t := w.tasks[taskID]
	return t != nil && t.genTPS != nil
}

// procDetails describes the llama-server process serving the monitored port.
type procDetails struct {
	PID        int
	LogPath    string
	StartEpoch float64
	Cmdline    []string
}

func procStartEpoch(pid int, procRoot string) float64 {
	if procRoot == "" {
		procRoot = "/proc"
	}
	statData, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	s := string(statData)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	fields := strings.Fields(s[i+1:])
	if len(fields) < 20 {
		return 0
	}
	startTicks, err := strconv.ParseFloat(fields[19], 64)
	if err != nil {
		return 0
	}
	procStat, err := os.ReadFile(filepath.Join(procRoot, "stat"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(procStat), "\n") {
		if strings.HasPrefix(line, "btime ") {
			btime, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 64)
			if err != nil {
				return 0
			}
			return btime + startTicks/clockTicks
		}
	}
	return 0
}

func findLlamaProcess(port int, procRoot string) (procDetails, bool) {
	if procRoot == "" {
		procRoot = "/proc"
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return procDetails{}, false
	}
	var pids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err == nil {
			pids = append(pids, pid)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(pids)))
	for _, pid := range pids {
		cmdlineBytes, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cmdline"))
		if err != nil || len(cmdlineBytes) == 0 {
			continue
		}
		parts := bytes.Split(bytes.TrimRight(cmdlineBytes, "\x00"), []byte{0})
		args := make([]string, 0, len(parts))
		for _, p := range parts {
			args = append(args, string(p))
		}
		if len(args) == 0 {
			continue
		}
		base := filepath.Base(args[0])
		if base != "llama-server" && !strings.HasPrefix(base, "llama-server") &&
			base != "bel-server" && !strings.HasPrefix(base, "bel-server") {
			continue
		}
		procPort := 8080
		for i := 1; i < len(args); i++ {
			a := args[i]
			if a == "--port" && i+1 < len(args) {
				if v, err := strconv.Atoi(args[i+1]); err == nil {
					procPort = v
				}
				i++
			} else if strings.HasPrefix(a, "--port=") {
				if v, err := strconv.Atoi(strings.TrimPrefix(a, "--port=")); err == nil {
					procPort = v
				}
			}
		}
		if port != 0 && procPort != port {
			continue
		}
		info := procDetails{PID: pid, Cmdline: args, StartEpoch: procStartEpoch(pid, procRoot)}
		if link, err := os.Readlink(filepath.Join(procRoot, strconv.Itoa(pid), "fd", "1")); err == nil {
			link = strings.TrimSuffix(link, " (deleted)")
			if filepath.IsAbs(link) && !strings.HasPrefix(link, "/dev/") && !strings.HasPrefix(link, "/proc/") {
				if st, err := os.Stat(link); err == nil && st.Mode().IsRegular() {
					info.LogPath = link
				}
			}
		}
		return info, true
	}
	return procDetails{}, false
}

func findStrataProcess(port int, procRoot string) (procDetails, bool) {
	if procRoot == "" {
		procRoot = "/proc"
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return procDetails{}, false
	}
	var pids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err == nil {
			pids = append(pids, pid)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(pids)))
	for _, pid := range pids {
		cmdlineBytes, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cmdline"))
		if err != nil || len(cmdlineBytes) == 0 {
			continue
		}
		parts := bytes.Split(bytes.TrimRight(cmdlineBytes, "\x00"), []byte{0})
		args := make([]string, 0, len(parts))
		for _, p := range parts {
			args = append(args, string(p))
		}
		isServer := false
		for _, a := range args {
			norm := filepath.ToSlash(a)
			if strings.HasSuffix(norm, "/serve/server.py") || norm == "serve/server.py" {
				isServer = true
				break
			}
		}
		if !isServer {
			continue
		}
		procPort := 8095
		for i := 1; i < len(args); i++ {
			a := args[i]
			if a == "--port" && i+1 < len(args) {
				if v, err := strconv.Atoi(args[i+1]); err == nil {
					procPort = v
				}
				i++
			} else if strings.HasPrefix(a, "--port=") {
				if v, err := strconv.Atoi(strings.TrimPrefix(a, "--port=")); err == nil {
					procPort = v
				}
			}
		}
		if port != 0 && procPort != port {
			continue
		}
		info := procDetails{PID: pid, Cmdline: args, StartEpoch: procStartEpoch(pid, procRoot)}
		if link, err := os.Readlink(filepath.Join(procRoot, strconv.Itoa(pid), "fd", "1")); err == nil {
			link = strings.TrimSuffix(link, " (deleted)")
			if filepath.IsAbs(link) && !strings.HasPrefix(link, "/dev/") && !strings.HasPrefix(link, "/proc/") {
				if st, err := os.Stat(link); err == nil && st.Mode().IsRegular() {
					info.LogPath = link
				}
			}
		}
		return info, true
	}
	return procDetails{}, false
}

func findPyroclastProcess(port int, procRoot string) (procDetails, bool) {
	if procRoot == "" {
		procRoot = "/proc"
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return procDetails{}, false
	}
	var pids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err == nil {
			pids = append(pids, pid)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(pids)))
	for _, pid := range pids {
		cmdlineBytes, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cmdline"))
		if err != nil || len(cmdlineBytes) == 0 {
			continue
		}
		parts := bytes.Split(bytes.TrimRight(cmdlineBytes, "\x00"), []byte{0})
		args := make([]string, 0, len(parts))
		for _, p := range parts {
			args = append(args, string(p))
		}
		if len(args) == 0 || filepath.Base(args[0]) != "pyroclast" {
			continue
		}
		isServe := false
		for _, a := range args[1:] {
			if a == "serve" {
				isServe = true
				break
			}
		}
		if !isServe {
			continue
		}
		// Pyroclast listens on a comma-separated list of ports, default 8083,8082.
		ports := map[int]bool{8083: true, 8082: true}
		for i := 1; i < len(args); i++ {
			spec := ""
			if args[i] == "--port" && i+1 < len(args) {
				spec = args[i+1]
				i++
			} else if strings.HasPrefix(args[i], "--port=") {
				spec = strings.TrimPrefix(args[i], "--port=")
			}
			if spec == "" {
				continue
			}
			parsed := map[int]bool{}
			for _, p := range strings.Split(spec, ",") {
				if v, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
					parsed[v] = true
				}
			}
			ports = parsed
		}
		if port != 0 && !ports[port] {
			continue
		}
		info := procDetails{PID: pid, Cmdline: args, StartEpoch: procStartEpoch(pid, procRoot)}
		if link, err := os.Readlink(filepath.Join(procRoot, strconv.Itoa(pid), "fd", "1")); err == nil {
			link = strings.TrimSuffix(link, " (deleted)")
			if filepath.IsAbs(link) && !strings.HasPrefix(link, "/dev/") && !strings.HasPrefix(link, "/proc/") {
				if st, err := os.Stat(link); err == nil && st.Mode().IsRegular() {
					info.LogPath = link
				}
			}
		}
		return info, true
	}
	return procDetails{}, false
}

func fallbackLogPath(paths ...string) string {
	if len(paths) == 0 {
		paths = []string{"/tmp/opencode/muse-model.log", "/tmp/opencode/minicpm5-model.log"}
	}
	type cand struct {
		path string
		mod  time.Time
	}
	var best *cand
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if best == nil || fi.ModTime().After(best.mod) {
			best = &cand{path: p, mod: fi.ModTime()}
		}
	}
	if best == nil {
		return ""
	}
	return best.path
}
