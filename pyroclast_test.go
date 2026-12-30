package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pyroclastHealth = `{"status":"ok","engine":"pyroclast","version":"0.7.1","model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS","arch":"muse","shim":"muse-tools","tools":true,"vision":false,"max_ctx":262144,"vram_experts":30,"total_experts":64,"lan":false,"lan_control":true}`

const pyroclastProps = `{"model_path":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS","total_slots":1,"default_generation_settings":{"n_ctx":262144},"modalities":{"vision":false,"audio":false}}`

const pyroclastMetrics = `# HELP llamacpp:prompt_tokens_total Tokens read from prompts.
# TYPE llamacpp:prompt_tokens_total counter
llamacpp:prompt_tokens_total 20
llamacpp:prompt_seconds_total 0.100
llamacpp:tokens_predicted_total 40
llamacpp:tokens_predicted_seconds_total 1.000
llamacpp:prompt_tokens_cached_total 80
llamacpp:requests_processing 1
llamacpp:requests_deferred 0
`

const pyroclastLast = `{"cache_n":80,"prompt_n":20,"prompt_ms":100.0,"prompt_per_second":200.0,"predicted_n":40,"predicted_ms":1000.0,"predicted_per_second":39.0,"draft_n":10,"draft_n_accepted":8,"expert_n":12,"expert_n_vram":10}`

const pyroclastStatsGenerating = `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":1234,"read":[20,100.0],"last":` + pyroclastLast + `,"learnt":null,"now":1700000200.0}`

const pyroclastStatusGenerating = `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"decode","prompt_tokens":20,"generated":40,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`

const pyroclastStatsIdle = `{"active":0,"decoding":0,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":1234,"read":[20,100.0],"last":` + pyroclastLast + `,"learnt":null,"now":1700000200.0}`

const pyroclastStatusIdle = `{"busy":false,"queued":0,"running":0,"slots":1,"phase":"idle","prompt_tokens":20,"generated":40,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`

func newPyroclastFixture(t *testing.T, stats, status, metrics string) *collectFixture {
	t.Helper()
	f := newCollectFixture(t, "", testHW)
	f.srv.setHealth(200, pyroclastHealth)
	f.srv.setProps(pyroclastProps)
	f.srv.setStats(200, stats)
	f.srv.setStatusJSON(200, status)
	f.srv.setMetrics(200, metrics)
	return f
}

func TestPollPyroclastGenerating(t *testing.T) {
	f := newPyroclastFixture(t, pyroclastStatsGenerating, pyroclastStatusGenerating, pyroclastMetrics)
	snap := f.poll()
	if snap.ConnectionState != "live" || snap.Source != enginePyroclast || snap.URL != f.ts.URL {
		t.Fatalf("snapshot identity = %q %q %q err=%q", snap.ConnectionState, snap.Source, snap.URL, snap.Error)
	}
	if snap.Error != "" {
		t.Fatalf("unexpected error: %q", snap.Error)
	}
	m := snap.Model
	if m.Alias != "Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS" || m.Path != "Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS" || m.Build != "Pyroclast 0.7.1" || !m.Loaded {
		t.Errorf("model = %+v", m)
	}
	if m.NCtx == nil || *m.NCtx != 262144 || m.TotalSlots == nil || *m.TotalSlots != 1 {
		t.Errorf("model ctx/slots = %v %v", m.NCtx, m.TotalSlots)
	}
	if m.Experts == nil || *m.Experts != 64 || m.ExpertSlots == nil || *m.ExpertSlots != 30 {
		t.Errorf("model experts = %+v", m)
	}
	l := snap.Live
	if l.State != "Generating" || l.StateRaw != "generating" || l.PhaseText != "Generating a reply" {
		t.Errorf("live state = %+v", l)
	}
	if l.SlotID == nil || *l.SlotID != 0 || l.Queued != 0 {
		t.Errorf("live ids/queued = %v / %d", l.SlotID, l.Queued)
	}
	if l.ContextMax == nil || *l.ContextMax != 262144 {
		t.Errorf("context max = %v", l.ContextMax)
	}
	// The single-slot /stats payload has no current prompt/output while decoding.
	if l.ContextUsed != nil || l.ProgressDone != nil || l.ProgressTotal != nil || l.ProgressPct != nil {
		t.Errorf("unknown live context/progress must stay nil: %+v", l)
	}
	if l.Speed != nil || l.SpeedNote != "unavailable" {
		t.Errorf("first poll speed = %v %q", l.Speed, l.SpeedNote)
	}
	if len(snap.Slots) != 1 || snap.Slots[0].ID != 0 || !snap.Slots[0].IsProcessing || snap.Slots[0].State != "Generating" || snap.Slots[0].NCtx != 262144 {
		t.Errorf("slots = %+v", snap.Slots)
	}
	if !snap.Metrics.Available {
		t.Fatal("metrics should be available")
	}
	if snap.Rates.AnswerTPS == nil || *snap.Rates.AnswerTPS != 40 || snap.Rates.PromptTPS == nil || *snap.Rates.PromptTPS != 200 {
		t.Errorf("rates = %+v", snap.Rates)
	}
	if snap.Rates.CacheHitPct == nil || *snap.Rates.CacheHitPct != 80 {
		t.Errorf("cache hit = %v", snap.Rates.CacheHitPct)
	}
	if len(snap.Recent) != 1 {
		t.Fatalf("recent = %+v", snap.Recent)
	}
	r := snap.Recent[0]
	if r.Status != "" || r.Time != 0 {
		t.Errorf("unknown status/time should stay blank: %+v", r)
	}
	if r.PromptTokens == nil || *r.PromptTokens != 100 || r.ReusedTokens == nil || *r.ReusedTokens != 80 || r.OutputTokens == nil || *r.OutputTokens != 40 {
		t.Errorf("recent tokens = %+v", r)
	}
	if r.TPS == nil || *r.TPS != 39 || r.DurationS == nil || *r.DurationS != 1.1 || r.CtxAfter == nil || *r.CtxAfter != 140 {
		t.Errorf("recent timing = %+v", r)
	}
	if r.PromptEvalMS == nil || *r.PromptEvalMS != 100 || r.PromptEvalTPS == nil || *r.PromptEvalTPS != 200 || r.EvalMS == nil || *r.EvalMS != 1000 {
		t.Errorf("recent eval = %+v", r)
	}

	// A counter delta produces a live decode speed while generating.
	f.clock += 1
	f.srv.setMetrics(200, strings.Replace(pyroclastMetrics, "tokens_predicted_total 40", "tokens_predicted_total 80", 1))
	snap2 := f.poll()
	if snap2.Live.State != "Generating" || snap2.Live.Speed == nil || *snap2.Live.Speed != 40 || snap2.Live.SpeedNote != "now" {
		t.Errorf("second poll live = %+v", snap2.Live)
	}
}

func TestPollPyroclastReading(t *testing.T) {
	stats := `{"active":1,"decoding":0,"slots":1,"queued":0,"agents":[],"prompt":[150,1000,100,500.0],"tokens_total":1234,"read":[20,100.0],"last":null,"learnt":null,"now":1700000200.0}`
	status := `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"prefill","prompt_tokens":0,"generated":0,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`
	f := newPyroclastFixture(t, stats, status, pyroclastMetrics)
	snap := f.poll()
	l := snap.Live
	if l.State != "Reading" || l.StateRaw != "reading" || l.PhaseText != "Reading prompt" {
		t.Fatalf("live state = %+v", l)
	}
	if l.ProgressDone == nil || *l.ProgressDone != 50 || l.ProgressTotal == nil || *l.ProgressTotal != 900 {
		t.Errorf("progress = %v / %v", l.ProgressDone, l.ProgressTotal)
	}
	if l.ProgressPct == nil || math.Abs(*l.ProgressPct-50.0/900.0*100.0) > 1e-9 {
		t.Errorf("progress pct = %v", l.ProgressPct)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 1000 || l.ContextMax == nil || *l.ContextMax != 262144 {
		t.Errorf("context = %v / %v", l.ContextUsed, l.ContextMax)
	}
	if l.Speed == nil || *l.Speed != 100 || l.SpeedNote != "reading the prompt" {
		t.Errorf("speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.SlotID == nil || *l.SlotID != 0 {
		t.Errorf("slot id = %v", l.SlotID)
	}
	if len(snap.Slots) != 1 {
		t.Fatalf("slots = %+v", snap.Slots)
	}
	s := snap.Slots[0]
	if !s.IsProcessing || s.State != "Reading" || s.PromptTokens != 1000 || s.Processed != 50 || s.Cache != 100 {
		t.Errorf("slot = %+v", s)
	}
	if s.PromptProgress == nil || math.Abs(*s.PromptProgress-50.0/900.0) > 1e-9 {
		t.Errorf("slot progress = %v", s.PromptProgress)
	}
	if s.CtxUsed == nil || *s.CtxUsed != 1000 {
		t.Errorf("slot ctx = %v", s.CtxUsed)
	}
	if len(snap.Recent) != 0 {
		t.Errorf("null last must not create a recent row: %+v", snap.Recent)
	}
}

func TestPollPyroclastIdleAndMetricsFallback(t *testing.T) {
	f := newPyroclastFixture(t, pyroclastStatsIdle, pyroclastStatusIdle, pyroclastMetrics)
	snap := f.poll()
	l := snap.Live
	if l.State != "Idle" || l.PhaseText != "Waiting for a request" {
		t.Fatalf("live = %+v", l)
	}
	if l.Speed == nil || *l.Speed != 40 || l.SpeedNote != "average of the run" {
		t.Errorf("idle speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 140 || l.ContextMax == nil || *l.ContextMax != 262144 {
		t.Errorf("idle context = %v / %v", l.ContextUsed, l.ContextMax)
	}
	if l.ProgressDone != nil || l.ProgressTotal != nil || l.ProgressPct != nil || l.SlotID != nil {
		t.Errorf("idle must not keep progress/slot: %+v", l)
	}
	if len(snap.Slots) != 1 || snap.Slots[0].IsProcessing || snap.Slots[0].State != "Idle" {
		t.Errorf("idle slots = %+v", snap.Slots)
	}

	f.srv.setMetrics(404, "")
	snap2 := f.poll()
	if snap2.Metrics.Available {
		t.Fatal("404 /metrics must be unavailable")
	}
	l2 := snap2.Live
	if l2.State != "Idle" || l2.Speed == nil || *l2.Speed != 39 || l2.SpeedNote != "last request" {
		t.Errorf("last-request fallback = %+v", l2)
	}
	if l2.ContextUsed == nil || *l2.ContextUsed != 140 {
		t.Errorf("idle context fallback = %v", l2.ContextUsed)
	}
}

func TestPollPyroclastLoading(t *testing.T) {
	f := newCollectFixture(t, "", testHW)
	f.srv.setHealth(503, `{"status":"loading","message":"loading model","engine":"pyroclast","version":"0.7.1","model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS","arch":"muse","shim":"muse-tools","tools":true,"vision":false,"max_ctx":0,"vram_experts":0,"total_experts":0,"lan":false,"lan_control":true}`)
	snap := f.poll()
	if snap.ConnectionState != "loading" || snap.Source != enginePyroclast {
		t.Fatalf("snapshot = %q / %q", snap.ConnectionState, snap.Source)
	}
	if snap.Live.State != "Error" || snap.Live.PhaseText != "Loading model" {
		t.Errorf("live = %+v", snap.Live)
	}
	if snap.Metrics.Available {
		t.Error("loading snapshot must not claim metrics")
	}
	if marker := headerMarker(snap, false, snap.SampledAt); marker != "LOADING" {
		t.Errorf("marker = %q", marker)
	}
}

func TestPollPyroclastMultiSlotAndQueued(t *testing.T) {
	stats := `{"active":2,"decoding":1,"slots":2,"queued":0,"agents":[{"slot":0,"state":"writing","prompt":500,"read":500,"written":42},{"slot":1,"state":"reading","prompt":2000,"read":1200,"written":0}],"prompt":[1200,2000,200,300.0],"tokens_total":1234,"read":[20,100.0],"last":` + pyroclastLast + `,"learnt":null,"now":1700000200.0}`
	status := `{"busy":true,"queued":0,"running":2,"slots":2,"phase":"decode","prompt_tokens":20,"generated":40,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`
	f := newPyroclastFixture(t, stats, status, pyroclastMetrics)
	f.srv.setProps(strings.Replace(pyroclastProps, `"total_slots":1`, `"total_slots":2`, 1))
	snap := f.poll()
	l := snap.Live
	if l.State != "Generating" || l.SlotID == nil || *l.SlotID != 0 {
		t.Fatalf("live = %+v", l)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 542 {
		t.Errorf("active context = %v, want 542 from slot 0", l.ContextUsed)
	}
	if len(snap.Slots) != 2 {
		t.Fatalf("slots = %+v", snap.Slots)
	}
	if snap.Slots[0].State != "Generating" || !snap.Slots[0].IsProcessing || snap.Slots[0].Decoded != 42 || snap.Slots[0].CtxUsed == nil || *snap.Slots[0].CtxUsed != 542 {
		t.Errorf("slot 0 = %+v", snap.Slots[0])
	}
	if snap.Slots[1].State != "Reading" || !snap.Slots[1].IsProcessing || snap.Slots[1].PromptTokens != 2000 {
		t.Errorf("slot 1 = %+v", snap.Slots[1])
	}
	plain := strings.Join(renderLines(snap, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt}), "\n")
	for _, want := range []string{"PYROCLAST  Overview", "Experts in VRAM", "30 experts cached"} {
		if !strings.Contains(plain, want) {
			t.Errorf("pyroclast overview missing %q\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Slot busy") {
		t.Error("pyroclast MoE overview must not show Slot busy")
	}

	// All requests queued, no active slot.
	queuedStats := `{"active":2,"decoding":0,"slots":2,"queued":2,"agents":[{"slot":0,"state":"idle","prompt":0,"read":0,"written":0},{"slot":1,"state":"idle","prompt":0,"read":0,"written":0}],"prompt":null,"tokens_total":1234,"read":[20,100.0],"last":null,"learnt":null,"now":1700000200.0}`
	queuedStatus := `{"busy":true,"queued":2,"running":0,"slots":2,"phase":"prefill","prompt_tokens":0,"generated":0,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`
	f.srv.setStats(200, queuedStats)
	f.srv.setStatusJSON(200, queuedStatus)
	queued := f.poll()
	if queued.Live.State != "Queued" || queued.Live.Queued != 2 || queued.Live.PhaseText != "Requests are queued" {
		t.Errorf("queued live = %+v", queued.Live)
	}
	if queued.Live.SlotID != nil {
		t.Errorf("queued live must not name a slot: %v", queued.Live.SlotID)
	}
	busy, total := slotStats(queued)
	if busy != 0 || total == nil || *total != 2 {
		t.Errorf("queued slots busy=%d total=%v", busy, total)
	}
}

func TestPollAutoDetectPyroclastAndHotSwitch(t *testing.T) {
	f := newCollectFixture(t, doneLog, testHW)
	llama := f.poll()
	if llama.Source != engineLlama || llama.Model.Alias != "test-model" {
		t.Fatalf("llama snapshot = %q / %q", llama.Source, llama.Model.Alias)
	}
	if len(llama.History["speed"]) != 1 {
		t.Fatalf("llama history = %v", llama.History["speed"])
	}

	f.srv.setHealth(200, pyroclastHealth)
	f.srv.setProps(pyroclastProps)
	f.srv.setStats(200, pyroclastStatsIdle)
	f.srv.setStatusJSON(200, pyroclastStatusIdle)
	f.srv.setMetrics(200, pyroclastMetrics)
	pyro := f.poll()
	if pyro.Source != enginePyroclast || pyro.Model.Alias != "Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS" {
		t.Fatalf("pyroclast snapshot = %q / %q", pyro.Source, pyro.Model.Alias)
	}
	if pyro.Model.Build != "Pyroclast 0.7.1" || pyro.Model.Ftype != "" {
		t.Errorf("pyroclast model = %+v", pyro.Model)
	}
	if len(pyro.Recent) != 1 {
		t.Errorf("pyroclast recent = %+v", pyro.Recent)
	}
	if len(pyro.History["speed"]) != 1 || pyro.History["speed"][0] == nil || *pyro.History["speed"][0] != 40 {
		t.Errorf("history must reset on engine switch: %v", pyro.History["speed"])
	}
	plain := strings.Join(renderLines(pyro, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: pyro.SampledAt}), "\n")
	if !strings.Contains(plain, "PYROCLAST  Overview") || strings.Contains(plain, "LLAMA.CPP  Overview") {
		t.Errorf("pyroclast overview label wrong:\n%s", plain)
	}

	// Model change inside the same engine resets runtime state and updates alias.
	newName := "Qwen4-35B-A3B-GSQ-RCO-IQ3_XXS"
	f.srv.setHealth(200, strings.Replace(pyroclastHealth, "Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS", newName, 1))
	f.srv.setProps(strings.Replace(pyroclastProps, "Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS", newName, 1))
	f.srv.setStatusJSON(200, strings.Replace(pyroclastStatusIdle, "Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS", newName, 1))
	changed := f.poll()
	if changed.Source != enginePyroclast || changed.Model.Alias != newName {
		t.Fatalf("changed model snapshot = %q / %q", changed.Source, changed.Model.Alias)
	}
	if len(changed.History["speed"]) != 1 {
		t.Errorf("history must reset on model switch: %v", changed.History["speed"])
	}

	// Switch back to llama.cpp: source, model, log recent and history follow automatically.
	f.srv.setHealth(200, `{"status":"ok"}`)
	f.srv.setProps(`{"model_alias":"test-model","model_ftype":"Q4_K_M","model_path":"/models/test.gguf","build_info":"b1","total_slots":1,"default_generation_settings":{"n_ctx":4096,"params":{"max_tokens":128}},"modalities":{"vision":false}}`)
	f.srv.setSlots(`[{"id":0,"is_processing":false,"n_ctx":4096}]`)
	f.srv.setMetrics(200, "llamacpp:prompt_tokens_total 200\nllamacpp:prompt_tokens_cached_total 800\nllamacpp:prompt_seconds_total 4\nllamacpp:tokens_predicted_total 90\nllamacpp:tokens_predicted_seconds_total 3\n")
	back := f.poll()
	if back.Source != engineLlama || back.Model.Alias != "test-model" || len(back.Recent) != 1 {
		t.Fatalf("switched back snapshot = %q / %q / recent %d", back.Source, back.Model.Alias, len(back.Recent))
	}
	if len(back.History["speed"]) != 1 || back.History["speed"][0] == nil || *back.History["speed"][0] != 30 {
		t.Errorf("history after switch back = %v", back.History["speed"])
	}
	backPlain := strings.Join(renderLines(back, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: back.SampledAt}), "\n")
	if !strings.Contains(backPlain, "LLAMA.CPP  Overview") {
		t.Errorf("llama label after switch back missing:\n%s", backPlain)
	}
}

func TestPollPyroclastMissingStatsAndStatusDoesNotFabricate(t *testing.T) {
	f := newPyroclastFixture(t, pyroclastStatsIdle, pyroclastStatusIdle, pyroclastMetrics)
	f.srv.setStats(200, `not json`)
	f.srv.setStatusJSON(200, `not json`)
	snap := f.poll()
	if snap.ConnectionState != "disconnected" || snap.Model.Loaded {
		t.Fatalf("bad stats/status = conn %q model %+v", snap.ConnectionState, snap.Model)
	}

	// If either live endpoint fails, fail instead of silently showing a
	// partial snapshot with fabricated defaults.
	f2 := newPyroclastFixture(t, pyroclastStatsIdle, pyroclastStatusIdle, pyroclastMetrics)
	f2.srv.setStats(404, "")
	snap2 := f2.poll()
	if snap2.ConnectionState != "disconnected" || snap2.Model.Loaded {
		t.Fatalf("missing stats = conn %q model %+v", snap2.ConnectionState, snap2.Model)
	}
	f3 := newPyroclastFixture(t, pyroclastStatsIdle, pyroclastStatusIdle, pyroclastMetrics)
	f3.srv.setStatusJSON(404, "")
	snap3 := f3.poll()
	if snap3.ConnectionState != "disconnected" || snap3.Model.Loaded {
		t.Fatalf("missing status = conn %q model %+v", snap3.ConnectionState, snap3.Model)
	}
}

func makeProcEntry(t *testing.T, proc, pid, cmd string, cmdline []byte, startTicks, logLink string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(proc, pid, "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	mkfile(t, filepath.Join(proc, pid, "cmdline"), string(cmdline))
	fields := make([]string, 22)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[19] = startTicks
	mkfile(t, filepath.Join(proc, pid, "stat"), pid+" ("+cmd+") "+joinFields(fields)+"\n")
	if logLink != "" {
		if err := os.Symlink(logLink, filepath.Join(proc, pid, "fd", "1")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFindPyroclastProcess(t *testing.T) {
	tmp := t.TempDir()
	proc := filepath.Join(tmp, "proc")
	logPath := filepath.Join(tmp, "pyroclast.log")
	mkfile(t, logPath, "")
	mkfile(t, filepath.Join(proc, "stat"), "cpu  1 2 3 4\nbtime 1000\n")
	bin := "/mnt/data/llm/pilots/Pyroclast/target/release/pyroclast"
	// A UI process on the same port must not match; only `serve` is the engine server.
	makeProcEntry(t, proc, "700", "pyroclast", []byte(bin+"\x00ui\x00--port\x008081\x00"), "50", logPath)
	cmd := []byte(bin + "\x00serve\x00--model\x00Muse-Glimmer\x00--port\x008083,8081\x00--ctx\x00262144\x00")
	makeProcEntry(t, proc, "555", "pyroclast", cmd, "200", logPath)
	info, ok := findPyroclastProcess(8081, proc)
	if !ok {
		t.Fatal("Pyroclast server not found")
	}
	if info.PID != 555 || info.StartEpoch != 1002 || info.LogPath != logPath {
		t.Errorf("proc info = %+v", info)
	}
	if len(info.Cmdline) != 8 || info.Cmdline[1] != "serve" {
		t.Errorf("cmdline = %v", info.Cmdline)
	}
	if info, ok := findPyroclastProcess(8083, proc); !ok || info.PID != 555 {
		t.Errorf("second comma-separated port should match: %+v / %v", info, ok)
	}
	if _, ok := findPyroclastProcess(9999, proc); ok {
		t.Error("unexpected match for unused port")
	}

	// Without --port, Pyroclast listens on 8083 and 8082.
	proc2 := filepath.Join(tmp, "proc2")
	mkfile(t, filepath.Join(proc2, "stat"), "cpu  1 2 3 4\nbtime 1000\n")
	mkfile(t, filepath.Join(proc2, "444", "cmdline"), bin+"\x00serve\x00--model\x00Muse-Glimmer\x00")
	if info, ok := findPyroclastProcess(8082, proc2); !ok || info.PID != 444 {
		t.Errorf("default port should match: %+v / %v", info, ok)
	}
}
