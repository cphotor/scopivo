package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type staticHW struct{ hw Hardware }

func (s staticHW) Sample(now float64, pid int) Hardware { return s.hw }

type fakeServer struct {
	mu              sync.Mutex
	healthStatus    int
	healthBody      string
	propsStatus     int
	propsBody       string
	slotsStatus     int
	slotsBody       string
	metricsStatus   int
	metricsBody     string
	telemetryStatus int
	telemetryBody   string
	statsStatus     int
	statsBody       string
	statusStatus    int
	statusBody      string
}

func newFakeServer() *fakeServer {
	return &fakeServer{
		healthStatus:  200,
		healthBody:    `{"status":"ok"}`,
		propsStatus:   200,
		propsBody:     `{"model_alias":"test-model","model_ftype":"Q4_K_M","model_path":"/models/test.gguf","build_info":"b1","total_slots":1,"default_generation_settings":{"n_ctx":4096,"params":{"max_tokens":128}},"modalities":{"vision":false}}`,
		slotsStatus:   200,
		slotsBody:     `[{"id":0,"is_processing":false,"n_ctx":4096}]`,
		metricsStatus: 200,
		metricsBody:   "llamacpp:prompt_tokens_total 200\nllamacpp:prompt_tokens_cached_total 800\nllamacpp:prompt_seconds_total 4\nllamacpp:tokens_predicted_total 90\nllamacpp:tokens_predicted_seconds_total 3\nllamacpp:requests_processing 1\nllamacpp:requests_deferred 0\n",
	}
}

func (f *fakeServer) setHealth(code int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.healthStatus, f.healthBody = code, body
}
func (f *fakeServer) setSlots(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slotsBody = body
}
func (f *fakeServer) setMetrics(code int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.metricsStatus, f.metricsBody = code, body
}
func (f *fakeServer) setProps(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.propsBody = body
}
func (f *fakeServer) setTelemetry(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.telemetryStatus, f.telemetryBody = 200, body
}
func (f *fakeServer) clearTelemetry() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.telemetryStatus, f.telemetryBody = 0, ""
}
func (f *fakeServer) setStats(code int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statsStatus, f.statsBody = code, body
}
func (f *fakeServer) setStatusJSON(code int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusStatus, f.statusBody = code, body
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	resp := func(code int, body string) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
	switch r.URL.Path {
	case "/health":
		resp(f.healthStatus, f.healthBody)
	case "/props":
		resp(f.propsStatus, f.propsBody)
	case "/slots":
		resp(f.slotsStatus, f.slotsBody)
	case "/metrics":
		resp(f.metricsStatus, f.metricsBody)
	case "/stats":
		if f.statsStatus == 0 {
			http.NotFound(w, r)
			return
		}
		resp(f.statsStatus, f.statsBody)
	case "/status":
		if f.statusStatus == 0 {
			http.NotFound(w, r)
			return
		}
		resp(f.statusStatus, f.statusBody)
	case "/betelgeuse/telemetry":
		if f.telemetryStatus == 0 {
			http.NotFound(w, r)
			return
		}
		resp(f.telemetryStatus, f.telemetryBody)
	default:
		http.NotFound(w, r)
	}
}

var testHW = Hardware{
	GPU: &GPUInfo{
		Name:         "AMD Radeon RX 6800 XT",
		UtilPct:      fptr(42),
		MemUsedGB:    fptr(2),
		MemTotalGB:   fptr(8),
		TempEdge:     fptr(55),
		TempJunction: fptr(70),
		PowerW:       fptr(150),
		PowerCapW:    fptr(200),
		PCIeGen:      iptr(4),
		PCIeWidth:    iptr(16),
		PCIeMaxGen:   iptr(4),
		PCIeMaxWidth: iptr(16),
	},
	CPU:     CPUInfo{Model: "Test CPU", PCT: fptr(25), Cores: 2, Threads: 4},
	Memory:  MemoryInfo{TotalGB: fptr(8), UsedGB: fptr(2), AvailableGB: fptr(6)},
	Disk:    DiskInfo{Device: "sda1", ReadMBs: fptr(1.5), WriteMBs: fptr(0.5)},
	Process: &ProcessInfo{PID: 123, Cmdline: "llama-server --port 8081"},
}

type collectFixture struct {
	t      *testing.T
	srv    *fakeServer
	ts     *httptest.Server
	col    *Collector
	logPth string
	clock  float64
}

func newCollectFixture(t *testing.T, logContent string, hw Hardware) *collectFixture {
	t.Helper()
	fs := newFakeServer()
	ts := httptest.NewServer(fs)
	logPath := filepath.Join(t.TempDir(), "llama.log")
	writeLog(t, logPath, logContent)
	col := NewCollector(Config{URL: ts.URL, LogPath: logPath, Interval: time.Second})
	f := &collectFixture{t: t, srv: fs, ts: ts, col: col, logPth: logPath, clock: 2000}
	col.now = func() float64 { return f.clock }
	col.hw = staticHW{hw: hw}
	t.Cleanup(ts.Close)
	return f
}

func (f *collectFixture) poll() Snapshot {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	snap, err := f.col.Poll(ctx)
	if err != nil {
		f.t.Fatalf("Poll error: %v", err)
	}
	return snap
}

const readingSlots = `[{"id":0,"is_processing":true,"id_task":11,"n_ctx":4096,"n_prompt_tokens":1000,"n_prompt_tokens_processed":250,"n_prompt_tokens_cache":500,"params":{"max_tokens":128},"next_token":[{"has_next_token":false,"n_remain":-1,"n_decoded":0}]}]`

func TestPollReadingState(t *testing.T) {
	log := `0.01.000.000 I slot launch_slot_: id  0 | task 11 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id  0 | task 11 | prompt processing, n_tokens = 512, progress = 0.50, t = 2.00 s / 100.00 tokens per second
`
	f := newCollectFixture(t, log, testHW)
	f.srv.setSlots(readingSlots)
	snap := f.poll()

	if snap.ConnectionState != "live" || snap.Source != "llamacpp" || snap.URL != f.ts.URL {
		t.Fatalf("snapshot identity = %q %q %q", snap.ConnectionState, snap.Source, snap.URL)
	}
	m := snap.Model
	if m.Alias != "test-model" || m.Ftype != "Q4_K_M" || m.Build != "b1" || m.Path != "/models/test.gguf" || !m.Loaded {
		t.Errorf("model = %+v", m)
	}
	if m.NCtx == nil || *m.NCtx != 4096 || m.TotalSlots == nil || *m.TotalSlots != 1 {
		t.Errorf("model ctx/slots = %v %v", m.NCtx, m.TotalSlots)
	}
	l := snap.Live
	if l.State != "Reading" || l.StateRaw != "reading" || l.PhaseText != "Reading prompt" {
		t.Errorf("live state = %+v", l)
	}
	if l.ProgressDone == nil || *l.ProgressDone != 250 || l.ProgressTotal == nil || *l.ProgressTotal != 500 || l.ProgressPct == nil || *l.ProgressPct != 50 {
		t.Errorf("progress = %v %v %v", l.ProgressDone, l.ProgressTotal, l.ProgressPct)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 1000 || l.ContextMax == nil || *l.ContextMax != 4096 {
		t.Errorf("context = %v %v", l.ContextUsed, l.ContextMax)
	}
	if l.Speed == nil || *l.Speed != 100 || l.SpeedNote != "reading the prompt" {
		t.Errorf("speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.SlotID == nil || *l.SlotID != 0 || l.TaskID == nil || *l.TaskID != 11 {
		t.Errorf("ids = %v %v", l.SlotID, l.TaskID)
	}
	if len(snap.Slots) != 1 || snap.Slots[0].State != "Reading" || snap.Slots[0].PromptTPS == nil || *snap.Slots[0].PromptTPS != 100 {
		t.Errorf("slots = %+v", snap.Slots)
	}
	if !snap.Metrics.Available || snap.Rates.AnswerTPS == nil || *snap.Rates.AnswerTPS != 30 || snap.Rates.CacheHitPct == nil || *snap.Rates.CacheHitPct != 80 {
		t.Errorf("metrics/rates = %+v / %+v", snap.Metrics, snap.Rates)
	}
	if snap.Hardware.GPU == nil || *snap.Hardware.GPU.UtilPct != 42 || *snap.Hardware.CPU.PCT != 25 {
		t.Errorf("hardware not passed through: %+v", snap.Hardware)
	}
	if snap.Hardware.Process == nil || snap.Hardware.Process.LogPath != f.logPth || snap.LogPath != f.logPth {
		t.Errorf("log path = %q / %+v", snap.LogPath, snap.Hardware.Process)
	}
	if len(snap.History["speed"]) != 1 || snap.History["speed"][0] == nil || *snap.History["speed"][0] != 100 {
		t.Errorf("speed history = %v", snap.History["speed"])
	}
	if len(snap.History["gpu_util"]) != 1 || snap.History["gpu_util"][0] == nil || *snap.History["gpu_util"][0] != 42 {
		t.Errorf("gpu history = %v", snap.History["gpu_util"])
	}
	// Second poll gets an interval prompt rate from the unchanged counters (zero delta -> nil).
	snap2 := f.poll()
	if snap2.Rates.IntervalPromptTPS != nil || snap2.Rates.IntervalDecodeTPS != nil {
		t.Errorf("unchanged counters must not invent interval rates: %+v", snap2.Rates)
	}
}

func TestPollGeneratingState(t *testing.T) {
	log := `0.01.000.000 I slot launch_slot_: id  0 | task 12 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id  0 | task 12 | prompt processing, n_tokens = 512, progress = 0.50, t = 2.00 s / 100.00 tokens per second
0.03.000.000 I slot print_timing: id  0 | task 12 |         n_gen = 20, tg = 12.50 t/s, tg_3s = 11.50 t/s
`
	f := newCollectFixture(t, log, testHW)
	f.srv.setSlots(`[{"id":0,"is_processing":true,"id_task":12,"n_ctx":4096,"n_prompt_tokens":1000,"n_prompt_tokens_processed":500,"n_prompt_tokens_cache":500,"params":{"max_tokens":128},"next_token":[{"has_next_token":true,"n_remain":80,"n_decoded":20}]}]`)
	snap := f.poll()
	l := snap.Live
	if l.State != "Generating" || l.PhaseText != "Generating a reply" {
		t.Fatalf("state = %+v", l)
	}
	if l.ProgressDone == nil || *l.ProgressDone != 20 || l.ProgressTotal == nil || *l.ProgressTotal != 100 || l.ProgressPct == nil || *l.ProgressPct != 20 {
		t.Errorf("progress = %v / %v = %v", l.ProgressDone, l.ProgressTotal, l.ProgressPct)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 1000 {
		t.Errorf("context used = %v", l.ContextUsed)
	}
	if l.Speed == nil || *l.Speed != 11.5 || l.SpeedNote != "now" {
		t.Errorf("speed = %v %q", l.Speed, l.SpeedNote)
	}
	if len(snap.Slots) != 1 || snap.Slots[0].State != "Generating" || snap.Slots[0].TG == nil || *snap.Slots[0].TG != 12.5 || snap.Slots[0].TG3 == nil || *snap.Slots[0].TG3 != 11.5 {
		t.Errorf("slots = %+v", snap.Slots)
	}
}

func TestPollGeneratingMaxTokensFallback(t *testing.T) {
	log := `0.01.000.000 I slot launch_slot_: id 0 | task 13 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id 0 | task 13 |         n_gen = 5, tg = 9.00 t/s, tg_3s = 9.50 t/s
`
	f := newCollectFixture(t, log, testHW)
	f.srv.setSlots(`[{"id":0,"is_processing":true,"id_task":13,"n_ctx":4096,"n_prompt_tokens":1000,"params":{"max_tokens":50},"next_token":[{"has_next_token":true,"n_remain":-1,"n_decoded":5}]}]`)
	snap := f.poll()
	l := snap.Live
	if l.State != "Generating" {
		t.Fatalf("state = %+v", l)
	}
	if l.ProgressDone == nil || *l.ProgressDone != 5 || l.ProgressTotal == nil || *l.ProgressTotal != 50 || l.ProgressPct == nil || *l.ProgressPct != 10 {
		t.Errorf("progress = %v / %v = %v", l.ProgressDone, l.ProgressTotal, l.ProgressPct)
	}
	if l.Speed == nil || *l.Speed != 9.5 {
		t.Errorf("speed = %v", l.Speed)
	}
}

const doneLog = `0.01.000.000 I slot launch_slot_: id 0 | task 20 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id 0 | task 20 | prompt eval time = 500.00 ms / 100 tokens ( 5.00 ms per token, 200.00 tokens per second)
0.03.000.000 I slot print_timing: id 0 | task 20 |        eval time = 1000.00 ms / 10 tokens ( 100.00 ms per token, 10.00 tokens per second)
0.04.000.000 I slot print_timing: id 0 | task 20 |       total time = 1500.00 ms / 10 tokens
0.05.000.000 I slot      release: id 0 | task 20 | stop processing: n_tokens = 1100, truncated = 0
`

func TestPollIdleSpeedAndContext(t *testing.T) {
	f := newCollectFixture(t, doneLog, testHW)
	snap := f.poll()
	l := snap.Live
	if l.State != "Idle" || l.PhaseText != "Waiting for a request" {
		t.Fatalf("state = %+v", l)
	}
	if l.Speed == nil || *l.Speed != 30 || l.SpeedNote != "average of the run" {
		t.Errorf("idle speed = %v %q, want 30 average of the run", l.Speed, l.SpeedNote)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 1100 || l.ContextMax == nil || *l.ContextMax != 4096 {
		t.Errorf("context = %v / %v", l.ContextUsed, l.ContextMax)
	}
	if l.ProgressDone != nil || l.ProgressTotal != nil || l.ProgressPct != nil {
		t.Errorf("idle progress must be nil: %v %v %v", l.ProgressDone, l.ProgressTotal, l.ProgressPct)
	}
	recent := snap.Recent
	if len(recent) != 1 || recent[0].TaskID != 20 || recent[0].Status != "Done" {
		t.Fatalf("recent = %+v", recent)
	}
	r := recent[0]
	if r.PromptTokens == nil || *r.PromptTokens != 1090 || r.ReusedTokens == nil || *r.ReusedTokens != 990 || r.OutputTokens == nil || *r.OutputTokens != 10 {
		t.Errorf("recent tokens = %+v", r)
	}
	if r.TPS == nil || *r.TPS != 10 || r.DurationS == nil || *r.DurationS != 1.5 || r.CtxAfter == nil || *r.CtxAfter != 1100 {
		t.Errorf("recent timing = %+v", r)
	}

	// Without /metrics the idle speed falls back to the last request's speed.
	f.srv.setMetrics(404, "not found")
	snap2 := f.poll()
	if snap2.Metrics.Available {
		t.Fatal("404 /metrics must be unavailable")
	}
	l2 := snap2.Live
	if l2.State != "Idle" || l2.Speed == nil || *l2.Speed != 10 || l2.SpeedNote != "last request" {
		t.Errorf("fallback speed = %v %q state %q", l2.Speed, l2.SpeedNote, l2.State)
	}
	if l2.ContextUsed == nil || *l2.ContextUsed != 1100 {
		t.Errorf("idle context fallback = %v", l2.ContextUsed)
	}
}

func TestPollQueuedAndNoData(t *testing.T) {
	f := newCollectFixture(t, "", Hardware{})
	f.srv.setMetrics(200, "llamacpp:prompt_tokens_total 200\nllamacpp:tokens_predicted_total 90\nllamacpp:tokens_predicted_seconds_total 3\nllamacpp:requests_deferred 3\n")
	f.srv.setSlots(`[{"id":0,"is_processing":false,"n_ctx":4096}]`)
	snap := f.poll()
	l := snap.Live
	if l.State != "Queued" || l.Queued != 3 || l.PhaseText != "Requests are queued" {
		t.Errorf("queued live = %+v", l)
	}
	if l.Speed == nil || *l.Speed != 30 || l.SpeedNote != "average of the run" {
		t.Errorf("speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.ContextUsed != nil || l.ProgressDone != nil {
		t.Errorf("no context/progress must be nil: %v %v", l.ContextUsed, l.ProgressDone)
	}
	if snap.Hardware.GPU != nil {
		t.Errorf("empty hardware should have no GPU: %+v", snap.Hardware.GPU)
	}
	if snap.Recent == nil {
		// nil or empty both render as no requests
	}
	// Idle with no metrics and no recent request: no invented speed.
	f.srv.setMetrics(404, "")
	f.srv.setSlots(`[{"id":0,"is_processing":false,"n_ctx":4096}]`)
	snap2 := f.poll()
	if snap2.Live.State != "Idle" || snap2.Live.Speed != nil || snap2.Live.SpeedNote != "unavailable" {
		t.Errorf("idle without data = %+v", snap2.Live)
	}
}

func TestPollStaleAndDisconnected(t *testing.T) {
	f := newCollectFixture(t, doneLog, testHW)
	f.clock = 1000
	snap := f.poll()
	if snap.ConnectionState != "live" || snap.Live.State != "Idle" {
		t.Fatalf("initial = %+v", snap.Live)
	}
	f.ts.Close()

	// Within five seconds of the last success the last snapshot is kept as stale.
	f.clock = 1002
	stale := f.poll()
	if stale.ConnectionState != "stale" {
		t.Fatalf("connection = %q, want stale", stale.ConnectionState)
	}
	if stale.Live.State != "Idle" || stale.Live.ContextUsed == nil || *stale.Live.ContextUsed != 1100 {
		t.Errorf("stale live should be retained: %+v", stale.Live)
	}
	if len(stale.Recent) != 1 || stale.Recent[0].TaskID != 20 {
		t.Errorf("stale recent should be retained: %+v", stale.Recent)
	}
	if stale.Error == "" {
		t.Error("stale snapshot should carry the connection error")
	}
	if stale.Hardware.GPU == nil {
		t.Error("hardware should still be sampled while stale")
	}

	f.clock = 1006
	disc := f.poll()
	if disc.ConnectionState != "disconnected" {
		t.Fatalf("connection = %q, want disconnected", disc.ConnectionState)
	}
	if disc.Live.State != "Error" || disc.Live.PhaseText != "Model unavailable" {
		t.Errorf("disconnected live = %+v", disc.Live)
	}
	if disc.Live.Speed != nil || disc.Live.ContextUsed != nil || disc.Live.ProgressDone != nil {
		t.Errorf("disconnected live must not keep stale numbers: %+v", disc.Live)
	}
	if len(disc.Recent) != 1 {
		t.Errorf("disconnected should retain recent requests: %+v", disc.Recent)
	}
	if len(disc.History["speed"]) != 3 {
		t.Errorf("history should grow on every poll: %d", len(disc.History["speed"]))
	}
}

func TestPollDisconnectedWithoutPriorSnapshot(t *testing.T) {
	f := newCollectFixture(t, "", Hardware{})
	f.ts.Close()
	snap := f.poll()
	if snap.ConnectionState != "disconnected" {
		t.Fatalf("connection = %q", snap.ConnectionState)
	}
	if snap.Live.State != "Error" || snap.Live.PhaseText != "Model unavailable" || snap.Error == "" {
		t.Errorf("live/error = %+v / %q", snap.Live, snap.Error)
	}
	// No optional numeric field may claim a zero value.
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	liveObj, _ := obj["live"].(map[string]any)
	for _, k := range []string{"speed", "context_used", "progress_done", "progress_total", "progress_pct"} {
		if _, ok := liveObj[k]; ok {
			t.Errorf("live.%s should be omitted without data: %s", k, raw)
		}
	}
	hwObj, _ := obj["hardware"].(map[string]any)
	diskObj, _ := hwObj["disk"].(map[string]any)
	if _, ok := diskObj["read_mb_s"]; ok {
		t.Errorf("unknown disk read must be omitted: %s", raw)
	}
	if strings.Contains(string(raw), `"gpu":`) {
		t.Errorf("missing GPU must be omitted: %s", raw)
	}
	if _, ok := obj["error"]; !ok {
		t.Errorf("disconnect error should be present: %s", raw)
	}
}

func TestPollLoadingState(t *testing.T) {
	f := newCollectFixture(t, "", testHW)
	f.srv.setHealth(503, `{"error":{"message":"Loading model","code":503}}`)
	snap := f.poll()
	if snap.ConnectionState != "loading" {
		t.Fatalf("connection = %q, want loading", snap.ConnectionState)
	}
	if snap.Live.State != "Error" || snap.Live.PhaseText != "Loading model" {
		t.Errorf("live = %+v", snap.Live)
	}
	marker := headerMarker(snap, false, snap.SampledAt)
	if marker != "LOADING" {
		t.Errorf("marker = %q, want LOADING", marker)
	}
}

func TestPollBadPropsOrSlotsDoesNotFabricate(t *testing.T) {
	f := newCollectFixture(t, "", Hardware{})
	f.srv.setProps(`{bad json`)
	snap := f.poll()
	if snap.ConnectionState != "disconnected" {
		t.Fatalf("connection = %q, want disconnected", snap.ConnectionState)
	}
	if snap.Model.Alias != "" || snap.Model.NCtx != nil || snap.Live.ContextMax != nil {
		t.Errorf("bad props produced model data: %+v live %+v", snap.Model, snap.Live)
	}
	f2 := newCollectFixture(t, "", Hardware{})
	f2.srv.setSlots(`not json`)
	snap2 := f2.poll()
	if snap2.ConnectionState != "disconnected" || snap2.Model.Loaded {
		t.Errorf("bad slots = conn %q model %+v", snap2.ConnectionState, snap2.Model)
	}
}

func TestHistoryBoundedAndMissingPCIe(t *testing.T) {
	c := NewCollector(Config{URL: "http://127.0.0.1:1"})
	for i := 0; i < 70; i++ {
		v := float64(i)
		c.pushHistory(historyValues(&v, Hardware{GPU: &GPUInfo{UtilPct: &v, MemUsedGB: &v, TempEdge: &v, PowerW: &v}}), float64(i))
	}
	h := c.historyCopy()
	if len(h) != len(historyKeys) {
		t.Fatalf("history keys = %d, want %d", len(h), len(historyKeys))
	}
	for _, k := range []string{"speed", "gpu_util", "vram_used", "gpu_temp", "gpu_power"} {
		if len(h[k]) != 60 {
			t.Errorf("history[%s] len = %d, want 60", k, len(h[k]))
		}
		if h[k][0] == nil || *h[k][0] != 10 || h[k][59] == nil || *h[k][59] != 69 {
			t.Errorf("history[%s] window = first %v last %v", k, h[k][0], h[k][59])
		}
	}
	for _, k := range []string{"pcie_rx", "cpu", "disk_read"} {
		if len(h[k]) != 60 {
			t.Errorf("history[%s] len = %d, want 60", k, len(h[k]))
		}
		for i, v := range h[k] {
			if v != nil {
				t.Errorf("%s[%d] = %v, must stay missing", k, i, *v)
			}
		}
	}
}

func TestUnavailableMetricsVia500(t *testing.T) {
	f := newCollectFixture(t, "", testHW)
	f.srv.setMetrics(500, "")
	snap := f.poll()
	if snap.Metrics.Available {
		t.Fatal("500 /metrics must be unavailable")
	}
	if snap.Metrics.Values != nil {
		t.Errorf("unavailable metrics must not carry values: %+v", snap.Metrics)
	}
	if snap.Live.Speed != nil {
		t.Errorf("no speed without data: %v", *snap.Live.Speed)
	}
}
