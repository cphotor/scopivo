package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

const strataHealth = `{"status":"ok","max_context":262144,"model":"qwen4-35b-a3b-gsq-rco-iq3_xxs","family":"qwen4","images":true,"loaded":true,"service":"strata"}`

const strataProps = `{"default_generation_settings":{"n_ctx":262144,"params":{"temperature":0.7,"max_tokens":16384}},"total_slots":1,"model_alias":"qwen4-35b-a3b-gsq-rco-iq3_xxs","model_path":"/models/qwen4.gguf","build_info":"Strata 0.1.94","modalities":{"vision":true},"is_sleeping":false}`

const strataSlots = `[{"id":0,"n_ctx":262144,"is_processing":true,"n_prompt_tokens":120000}]`

const strataMetricsGenerating = `{
  "engine": {"model":"qwen4-35b-a3b-gsq-rco-iq3_xxs","max_context":262144,"version":"0.1.94","experts":12000,"expert_slots":7796,"expert_cache_mib":8800},
  "live": {"state":"generating","queued":0,"prompt_tokens":120000,"generated":240,"max_tokens":1000,"tok_s":48.5,"prefill_tok_s_mean":900.0,"running":1,"slots":[{"slot":0,"state":"generating","prompt_tokens":120000,"generated":240,"tok_s":48.5}]},
  "requests": [
    {"id":"a1","time":1700000100,"duration_s":12.3,"finish":"stop","prompt_tokens":9000,"reused":8000,"output_tokens":300,"prompt_ms":2000,"decode_ms":6000,"decode_tok_s":50.0},
    {"id":"a0","time":1700000000,"duration_s":2.0,"finish":"cancelled","prompt_tokens":1000,"reused":500,"output_tokens":10,"prompt_ms":100,"decode_ms":1000}
  ],
  "totals": {"prompt_tokens":10000,"reused":8000,"output_tokens":500,"prompt_ms":2000,"decode_ms":10000,"requests":2},
  "time": 1700000200
}`

const strataMetricsIdle = `{
  "engine": {"model":"qwen4-35b-a3b-gsq-rco-iq3_xxs","max_context":262144,"version":"0.1.94","experts":12000,"expert_slots":7796,"expert_cache_mib":8800},
  "live": {"state":"idle","queued":0,"running":0},
  "requests": [
    {"id":"a1","time":1700000100,"duration_s":12.3,"finish":"stop","prompt_tokens":9000,"reused":8000,"output_tokens":300,"prompt_ms":2000,"decode_ms":6000,"decode_tok_s":50.0}
  ],
  "totals": {"prompt_tokens":10000,"reused":8000,"output_tokens":500,"prompt_ms":2000,"decode_ms":10000,"requests":1},
  "time": 1700000200
}`

func newStrataFixture(t *testing.T, metrics string) *collectFixture {
	t.Helper()
	f := newCollectFixture(t, "", testHW)
	f.srv.setHealth(200, strataHealth)
	f.srv.setProps(strataProps)
	f.srv.setSlots(strataSlots)
	f.srv.setMetrics(200, metrics)
	return f
}

func TestPollStrataGenerating(t *testing.T) {
	f := newStrataFixture(t, strataMetricsGenerating)
	snap := f.poll()
	if snap.ConnectionState != "live" || snap.Source != "strata" || snap.URL != f.ts.URL {
		t.Fatalf("snapshot identity = %q %q %q", snap.ConnectionState, snap.Source, snap.URL)
	}
	m := snap.Model
	if m.Alias != "qwen4-35b-a3b-gsq-rco-iq3_xxs" || m.Build != "Strata 0.1.94" || m.Path != "/models/qwen4.gguf" || !m.Loaded {
		t.Errorf("model = %+v", m)
	}
	if m.NCtx == nil || *m.NCtx != 262144 || m.TotalSlots == nil || *m.TotalSlots != 1 {
		t.Errorf("model ctx/slots = %v %v", m.NCtx, m.TotalSlots)
	}
	if m.Experts == nil || *m.Experts != 12000 || m.ExpertSlots == nil || *m.ExpertSlots != 7796 || m.ExpertCacheMiB == nil || *m.ExpertCacheMiB != 8800 {
		t.Errorf("model experts = %+v", m)
	}
	l := snap.Live
	if l.State != "Generating" || l.StateRaw != "generating" || l.PhaseText != "Generating a reply" {
		t.Errorf("live state = %+v", l)
	}
	if l.ProgressDone == nil || *l.ProgressDone != 240 || l.ProgressTotal == nil || *l.ProgressTotal != 1000 || l.ProgressPct == nil || *l.ProgressPct != 24 {
		t.Errorf("progress = %v %v %v", l.ProgressDone, l.ProgressTotal, l.ProgressPct)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 120240 || l.ContextMax == nil || *l.ContextMax != 262144 {
		t.Errorf("context = %v / %v", l.ContextUsed, l.ContextMax)
	}
	if l.Speed == nil || *l.Speed != 48.5 || l.SpeedNote != "now" {
		t.Errorf("speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.SlotID == nil || *l.SlotID != 0 {
		t.Errorf("slot id = %v", l.SlotID)
	}
	if !snap.Metrics.Available {
		t.Fatal("metrics should be available")
	}
	if snap.Rates.AnswerTPS == nil || *snap.Rates.AnswerTPS != 50 || snap.Rates.PromptTPS == nil || *snap.Rates.PromptTPS != 1000 {
		t.Errorf("rates = %+v", snap.Rates)
	}
	if snap.Rates.CacheHitPct == nil || *snap.Rates.CacheHitPct != 80 {
		t.Errorf("cache hit = %v", snap.Rates.CacheHitPct)
	}
	if len(snap.Recent) != 2 {
		t.Fatalf("recent = %+v", snap.Recent)
	}
	r0, r1 := snap.Recent[0], snap.Recent[1]
	if r0.Status != "Done" || r0.TPS == nil || *r0.TPS != 50 || r0.DurationS == nil || *r0.DurationS != 12.3 {
		t.Errorf("recent[0] = %+v", r0)
	}
	if r0.PromptTokens == nil || *r0.PromptTokens != 9000 || r0.ReusedTokens == nil || *r0.ReusedTokens != 8000 || r0.OutputTokens == nil || *r0.OutputTokens != 300 {
		t.Errorf("recent[0] tokens = %+v", r0)
	}
	if r0.CtxAfter == nil || *r0.CtxAfter != 9300 {
		t.Errorf("recent[0] ctx = %v", r0.CtxAfter)
	}
	if r1.Status != "Stopped" || r1.Note != "cancelled" || r1.TPS == nil || *r1.TPS != 10 {
		t.Errorf("recent[1] = %+v", r1)
	}
	if len(snap.History["speed"]) != 1 || snap.History["speed"][0] == nil || *snap.History["speed"][0] != 48.5 {
		t.Errorf("speed history = %v", snap.History["speed"])
	}
}

func TestPollStrataIdle(t *testing.T) {
	f := newStrataFixture(t, strataMetricsIdle)
	f.srv.setSlots(`[{"id":0,"n_ctx":262144,"is_processing":false,"n_prompt_tokens":9000}]`)
	snap := f.poll()
	l := snap.Live
	if l.State != "Idle" || l.PhaseText != "Waiting for a request" {
		t.Fatalf("live = %+v", l)
	}
	if l.ProgressDone != nil || l.ProgressTotal != nil || l.ProgressPct != nil {
		t.Errorf("idle progress must be nil: %+v", l)
	}
	if l.Speed == nil || *l.Speed != 50 || l.SpeedNote != "average of the run" {
		t.Errorf("idle speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 9300 || l.ContextMax == nil || *l.ContextMax != 262144 {
		t.Errorf("context = %v / %v", l.ContextUsed, l.ContextMax)
	}
	if l.SlotID != nil {
		t.Errorf("idle slot id should be nil: %v", l.SlotID)
	}
}

func TestPollStrataLoading(t *testing.T) {
	f := newStrataFixture(t, strataMetricsIdle)
	f.srv.setHealth(200, `{"status":"ok","loaded":false,"model":"qwen4-35b-a3b-gsq-rco-iq3_xxs","service":"strata"}`)
	f.srv.setProps(`{"error":{"message":"the engine is not running"}}`)
	f.srv.setSlots(`[]`)
	snap := f.poll()
	if snap.ConnectionState != "loading" || snap.Source != "strata" {
		t.Fatalf("snapshot = %q / %q", snap.ConnectionState, snap.Source)
	}
	if snap.Live.State != "Error" || snap.Live.PhaseText != "Loading model" {
		t.Errorf("live = %+v", snap.Live)
	}
	if snap.Metrics.Available {
		t.Error("loading snapshot must not claim live metrics")
	}
}

func TestPollAutoDetectSwitchesEngineAndModel(t *testing.T) {
	f := newCollectFixture(t, doneLog, testHW)
	snap := f.poll()
	if snap.Source != "llamacpp" || snap.Model.Alias != "test-model" {
		t.Fatalf("llama snapshot = %q / %q", snap.Source, snap.Model.Alias)
	}
	if len(snap.History["speed"]) != 1 {
		t.Fatalf("llama history = %v", snap.History["speed"])
	}

	f.srv.setHealth(200, strataHealth)
	f.srv.setProps(strataProps)
	f.srv.setSlots(strataSlots)
	f.srv.setMetrics(200, strataMetricsGenerating)
	strata := f.poll()
	if strata.Source != "strata" || strata.Model.Alias != "qwen4-35b-a3b-gsq-rco-iq3_xxs" {
		t.Fatalf("strata snapshot = %q / %q", strata.Source, strata.Model.Alias)
	}
	if strata.Model.Ftype != "" || strata.Model.Build != "Strata 0.1.94" {
		t.Errorf("strata model = %+v", strata.Model)
	}
	if len(strata.Recent) != 2 || strata.Recent[0].PromptTokens == nil || *strata.Recent[0].PromptTokens != 9000 {
		t.Errorf("strata recent = %+v", strata.Recent)
	}
	if len(strata.History["speed"]) != 1 || strata.History["speed"][0] == nil || *strata.History["speed"][0] != 48.5 {
		t.Errorf("history must reset on engine switch: %v", strata.History["speed"])
	}
	plain := strings.Join(renderLines(strata, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: strata.SampledAt}), "\n")
	for _, want := range []string{"STRATA  Overview", "Experts in VRAM", "7,796 · 8.6 GB", "7,796 experts cached", "24%"} {
		if !strings.Contains(plain, want) {
			t.Errorf("strata overview missing %q\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Slot busy") {
		t.Error("strata overview must not show llama.cpp Slot busy")
	}

	// Model change inside the same engine resets runtime state and updates alias.
	changedHealth := strings.Replace(strataHealth, "qwen4-35b-a3b-gsq-rco-iq3_xxs", "nemochonk-gsq-rco-iq3_xxs", 1)
	changedProps := strings.Replace(strataProps, "qwen4-35b-a3b-gsq-rco-iq3_xxs", "nemochonk-gsq-rco-iq3_xxs", 1)
	f.srv.setHealth(200, changedHealth)
	f.srv.setProps(changedProps)
	changed := f.poll()
	if changed.Source != "strata" || changed.Model.Alias != "nemochonk-gsq-rco-iq3_xxs" {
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
	if back.Source != "llamacpp" || back.Model.Alias != "test-model" || len(back.Recent) != 1 {
		t.Fatalf("switched back snapshot = %q / %q / recent %d", back.Source, back.Model.Alias, len(back.Recent))
	}
	if len(back.History["speed"]) != 1 || back.History["speed"][0] == nil || *back.History["speed"][0] != 30 {
		t.Errorf("history after switch back = %v", back.History["speed"])
	}
}

func TestStrataOverviewLayouts(t *testing.T) {
	f := newStrataFixture(t, strataMetricsGenerating)
	snap := f.poll()
	for _, sz := range [][2]int{{110, 36}, {80, 24}, {60, 20}, {40, 18}} {
		for _, glyphs := range []string{"unicode", "ascii"} {
			lines := renderLines(snap, renderOptions{width: sz[0], height: sz[1], theme: "dark", glyphs: glyphs, color: false, now: snap.SampledAt})
			if len(lines) > sz[1] {
				t.Errorf("%dx%d %s: %d lines > height", sz[0], sz[1], glyphs, len(lines))
			}
			plain := strings.Join(lines, "\n")
			for i, line := range lines {
				if w := lipgloss.Width(line); w != sz[0] {
					t.Errorf("%dx%d %s line %d width=%d want %d", sz[0], sz[1], glyphs, i, w, sz[0])
				}
			}
			if glyphs == "ascii" {
				for _, r := range plain {
					if r > 127 {
						t.Fatalf("%dx%d ascii contains non-ASCII %q", sz[0], sz[1], r)
					}
				}
			}
		}
	}
}

func TestStrataRecentStatusAndReadingState(t *testing.T) {
	raw := &strataMetricsRaw{
		Requests: []strataRequestRaw{
			{Time: fptr(3), Finish: "stop", FinishReason: "length", PromptTokens: fptr(10), OutputTokens: fptr(5), DurationS: fptr(1.5)},
			{Time: fptr(2), Finish: "abort", OutputTokens: fptr(1), DecodeMS: fptr(400)},
			{Time: fptr(1), Error: []byte(`"engine died"`), Finish: "stop"},
		},
	}
	recent := strataRecent(raw)
	if len(recent) != 3 {
		t.Fatalf("recent = %d", len(recent))
	}
	if recent[0].Status != "Done" || recent[0].TotalMS == nil || *recent[0].TotalMS != 1500 {
		t.Errorf("finish_reason length = %+v", recent[0])
	}
	if recent[1].Status != "Stopped" || recent[1].TPS != nil {
		t.Errorf("abort = %+v", recent[1])
	}
	if recent[2].Status != "Error" || recent[2].Note != "engine died" {
		t.Errorf("error = %+v", recent[2])
	}

	m := &strataMetricsRaw{}
	m.Live.State = "reading"
	m.Live.Queued = fptr(2)
	m.Live.PromptRead = fptr(50)
	m.Live.PromptTotal = fptr(200)
	m.Live.PrefillTokSMean = fptr(750)
	m.Totals.OutputTokens = fptr(100)
	m.Totals.DecodeMS = fptr(5000)
	model := ModelInfo{NCtx: fptr(4096)}
	live := deriveStrataLive(model, m, nil, nil)
	if live.State != "Reading" || live.Queued != 2 || live.PhaseText != "Reading prompt" {
		t.Errorf("reading live = %+v", live)
	}
	if live.ProgressDone == nil || *live.ProgressDone != 50 || live.ProgressTotal == nil || *live.ProgressTotal != 200 || live.ProgressPct == nil || *live.ProgressPct != 25 {
		t.Errorf("reading progress = %v %v %v", live.ProgressDone, live.ProgressTotal, live.ProgressPct)
	}
	if live.Speed == nil || *live.Speed != 750 || live.SpeedNote != "reading the prompt" {
		t.Errorf("reading speed = %v %q", live.Speed, live.SpeedNote)
	}

	m.Live.State = "idle"
	m.Live.PrefillTokSMean = nil
	live = deriveStrataLive(model, m, nil, nil)
	if live.State != "Queued" || live.PhaseText != "Requests are queued" {
		t.Errorf("queued live = %+v", live)
	}
	if live.Speed == nil || *live.Speed != 20 || live.SpeedNote != "average of the run" {
		t.Errorf("queued speed = %v %q", live.Speed, live.SpeedNote)
	}

	m.Engine.Error = []byte(`"boom"`)
	live = deriveStrataLive(model, m, nil, nil)
	if live.State != "Error" || live.PhaseText != "Model unavailable" {
		t.Errorf("error live = %+v", live)
	}
}

func TestFindStrataProcess(t *testing.T) {
	tmp := t.TempDir()
	proc := filepath.Join(tmp, "proc")
	logPath := filepath.Join(tmp, "strata-model.log")
	mkfile(t, logPath, "")
	mkfile(t, filepath.Join(proc, "stat"), "cpu  1 2 3 4\nbtime 1000\n")
	bin := "/opt/strata/python/bin/python3.12"
	script := "/opt/strata/serve/server.py"
	cmd := []byte(bin + "\x00" + script + "\x00--engine\x00strata\x00--port\x008081\x00")
	mkfile(t, filepath.Join(proc, "444", "cmdline"), string(cmd))
	fields := make([]string, 22)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[19] = "200"
	mkfile(t, filepath.Join(proc, "444", "stat"), "444 (python3.12) "+joinFields(fields)+"\n")
	if err := os.MkdirAll(filepath.Join(proc, "444", "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(logPath, filepath.Join(proc, "444", "fd", "1")); err != nil {
		t.Fatal(err)
	}
	info, ok := findStrataProcess(8081, proc)
	if !ok {
		t.Fatal("Strata server not found")
	}
	if info.PID != 444 || info.StartEpoch != 1002 || info.LogPath != logPath {
		t.Errorf("proc info = %+v", info)
	}
	if _, ok := findStrataProcess(9999, proc); ok {
		t.Error("unexpected match for unused port")
	}
}
