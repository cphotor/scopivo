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

	// A tokens_total delta produces a live decode speed while generating,
	// even though /metrics counters only move when the request ends.
	f.clock += 1
	f.srv.setStats(200, strings.Replace(pyroclastStatsGenerating, `"tokens_total":1234`, `"tokens_total":1274`, 1))
	snap2 := f.poll()
	if snap2.Live.State != "Generating" || snap2.Live.Speed == nil || *snap2.Live.Speed != 40 || snap2.Live.SpeedNote != "now" {
		t.Errorf("second poll live = %+v", snap2.Live)
	}
	if snap2.Live.ContextUsed != nil {
		t.Errorf("generation started mid-request has unknown context, got %v", *snap2.Live.ContextUsed)
	}
}

func TestPollPyroclastStatsStateBeatsStatusPhase(t *testing.T) {
	readingStats := `{"active":1,"decoding":0,"slots":1,"queued":0,"agents":[],"prompt":[300,1000,100,500.0],"tokens_total":1234,"read":[200,500.0],"last":null,"learnt":null,"now":1700000200.0}`
	readingStatus := `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"decode","prompt_tokens":0,"generated":0,"model":"Muse"}`
	f := newPyroclastFixture(t, readingStats, readingStatus, pyroclastMetrics)
	snap := f.poll()
	if snap.Live.State != "Reading" || snap.Slots[0].State != "Reading" {
		t.Fatalf("prompt tuple must beat stale status phase: live=%+v slot=%+v", snap.Live, snap.Slots[0])
	}

	f.clock += 1
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":1274,"read":[300,500.0],"last":null,"learnt":null,"now":1700000201.0}`)
	f.srv.setStatusJSON(200, `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"prefill","prompt_tokens":0,"generated":0,"model":"Muse"}`)
	snap = f.poll()
	if snap.Live.State != "Generating" || snap.Slots[0].State != "Generating" {
		t.Fatalf("decoding must beat stale status phase: live=%+v slot=%+v", snap.Live, snap.Slots[0])
	}
}

func TestPollPyroclastSingleSlotLiveContextAndSpeed(t *testing.T) {
	readingStats := `{"active":1,"decoding":0,"slots":1,"queued":0,"agents":[],"prompt":[300,1000,100,500.0],"tokens_total":1234,"read":[200,500.0],"last":null,"learnt":null,"now":1700000200.0}`
	readingStatus := `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"prefill","prompt_tokens":0,"generated":0,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`
	generatingStatus := `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"decode","prompt_tokens":900,"generated":1500,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`
	f := newPyroclastFixture(t, readingStats, readingStatus, pyroclastMetrics)
	snap := f.poll()
	if snap.Live.State != "Reading" || snap.Live.ContextUsed == nil || *snap.Live.ContextUsed != 1000 {
		t.Fatalf("reading live = %+v", snap.Live)
	}
	if snap.Live.Speed == nil || *snap.Live.Speed != 400 || snap.Live.SpeedNote != "reading the prompt" {
		t.Errorf("reading speed = %v %q", snap.Live.Speed, snap.Live.SpeedNote)
	}
	if len(snap.Slots) != 1 {
		t.Fatalf("slots = %+v", snap.Slots)
	}
	s := snap.Slots[0]
	if s.PromptTokens != 1000 || s.Cache != 100 || s.Processed != 200 || s.CtxUsed == nil || *s.CtxUsed != 1000 {
		t.Errorf("reading slot = %+v", s)
	}
	if s.PromptProgress == nil || math.Abs(*s.PromptProgress-200.0/900.0) > 1e-9 {
		t.Errorf("reading slot progress = %v", s.PromptProgress)
	}
	if s.PromptTPS == nil || *s.PromptTPS != 400 {
		t.Errorf("reading slot prompt tps = %v", s.PromptTPS)
	}

	// Reading has ended; /status prompt_tokens/generated still describe the
	// previous request and must not be mistaken for the current answer.
	f.clock += 1
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":1274,"read":[1100,1000.0],"last":null,"learnt":null,"now":1700000201.0}`)
	f.srv.setStatusJSON(200, generatingStatus)
	snap2 := f.poll()
	if snap2.Live.State != "Generating" {
		t.Fatalf("generating live = %+v", snap2.Live)
	}
	if snap2.Live.ContextUsed == nil || *snap2.Live.ContextUsed != 1040 {
		t.Errorf("generating context = %v, want 1040", snap2.Live.ContextUsed)
	}
	if snap2.Live.Speed != nil || snap2.Live.SpeedNote != "unavailable" {
		t.Errorf("first generating poll speed = %v %q", snap2.Live.Speed, snap2.Live.SpeedNote)
	}
	s = snap2.Slots[0]
	if s.State != "Generating" || !s.IsProcessing || s.PromptTokens != 1000 || s.Cache != 100 || s.Processed != 900 || s.Decoded != 40 {
		t.Errorf("generating slot = %+v", s)
	}
	if s.CtxUsed == nil || *s.CtxUsed != 1040 || s.TG != nil {
		t.Errorf("generating slot context/speed = %+v", s)
	}

	f.clock += 1
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":1314,"read":[1100,1000.0],"last":null,"learnt":null,"now":1700000202.0}`)
	snap3 := f.poll()
	if snap3.Live.ContextUsed == nil || *snap3.Live.ContextUsed != 1080 {
		t.Errorf("second generating context = %v, want 1080", snap3.Live.ContextUsed)
	}
	if snap3.Live.Speed == nil || *snap3.Live.Speed != 40 || snap3.Live.SpeedNote != "now" {
		t.Errorf("second generating speed = %v %q", snap3.Live.Speed, snap3.Live.SpeedNote)
	}
	s = snap3.Slots[0]
	if s.Decoded != 80 || s.CtxUsed == nil || *s.CtxUsed != 1080 || s.TG == nil || *s.TG != 40 {
		t.Errorf("second generating slot = %+v", s)
	}

	// Completion swaps to the recent-request context and idle average.
	f.clock += 1
	last := `{"cache_n":100,"prompt_n":900,"prompt_ms":500.0,"prompt_per_second":1800.0,"predicted_n":80,"predicted_ms":2000.0,"predicted_per_second":40.0,"draft_n":0,"draft_n_accepted":0,"expert_n":0,"expert_n_vram":0}`
	f.srv.setStats(200, `{"active":0,"decoding":0,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":1314,"read":[1100,1000.0],"last":`+last+`,"learnt":null,"now":1700000203.0}`)
	f.srv.setStatusJSON(200, `{"busy":false,"queued":0,"running":0,"slots":1,"phase":"idle","prompt_tokens":900,"generated":80,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`)
	snap4 := f.poll()
	if snap4.Live.State != "Idle" || snap4.Live.ContextUsed == nil || *snap4.Live.ContextUsed != 1080 {
		t.Errorf("idle live = %+v", snap4.Live)
	}
	if snap4.Live.Speed == nil || *snap4.Live.Speed != 40 || snap4.Live.SpeedNote != "average of the run" {
		t.Errorf("idle speed = %v %q", snap4.Live.Speed, snap4.Live.SpeedNote)
	}
	if len(snap4.Slots) != 1 || snap4.Slots[0].IsProcessing {
		t.Errorf("idle slot = %+v", snap4.Slots)
	}
}

func TestPollPyroclastRequestBoundaryDoesNotCarryContext(t *testing.T) {
	readingStats := `{"active":1,"decoding":0,"slots":1,"queued":0,"agents":[],"prompt":[100,1000,100,200.0],"tokens_total":500,"read":[0,0.0],"last":null,"learnt":null,"now":1700000200.0}`
	readingStatus := `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"prefill","prompt_tokens":0,"generated":0,"model":"Muse"}`
	generatingStatus := `{"busy":true,"queued":0,"running":1,"slots":1,"phase":"decode","prompt_tokens":0,"generated":0,"model":"Muse"}`
	f := newPyroclastFixture(t, readingStats, readingStatus, pyroclastMetrics)
	f.srv.setStatusJSON(200, generatingStatus)
	f.poll() // reading observed
	f.clock += 1
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":540,"read":[0,0.0],"last":null,"learnt":null,"now":1700000201.0}`)
	snap := f.poll()
	if snap.Live.ContextUsed == nil || *snap.Live.ContextUsed != 1040 {
		t.Fatalf("first answer context = %v", snap.Live.ContextUsed)
	}
	// The first answer ended and a new one already started before the next
	// poll: the old prompt must not be reused for the new answer.
	f.clock += 1
	last := `{"cache_n":0,"prompt_n":100,"prompt_ms":200.0,"prompt_per_second":500.0,"predicted_n":40,"predicted_ms":1000.0,"predicted_per_second":40.0,"draft_n":0,"draft_n_accepted":0,"expert_n":0,"expert_n_vram":0}`
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":820,"read":[0,0.0],"last":`+last+`,"learnt":null,"now":1700000202.0}`)
	// /metrics counters moved because the previous answer finished; that must
	// not be reported as the live speed of the new answer.
	metricsJump := strings.NewReplacer(
		"llamacpp:tokens_predicted_total 40", "llamacpp:tokens_predicted_total 100",
		"llamacpp:tokens_predicted_seconds_total 1.000", "llamacpp:tokens_predicted_seconds_total 2.000",
	).Replace(pyroclastMetrics)
	f.srv.setMetrics(200, metricsJump)
	snap2 := f.poll()
	if snap2.Live.State != "Generating" || snap2.Live.ContextUsed != nil || snap2.Live.Speed != nil || snap2.Live.SpeedNote != "unavailable" {
		t.Errorf("new answer must not carry old context or speed: %+v", snap2.Live)
	}
	if snap2.Slots[0].Decoded != 0 || snap2.Slots[0].CtxUsed != nil {
		t.Errorf("new answer slot = %+v", snap2.Slots[0])
	}
	f.clock += 1
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":1,"queued":0,"agents":[],"prompt":null,"tokens_total":860,"read":[0,0.0],"last":`+last+`,"learnt":null,"now":1700000203.0}`)
	snap3 := f.poll()
	if snap3.Live.ContextUsed != nil {
		t.Errorf("context is still unknown without a prompt tuple, got %v", *snap3.Live.ContextUsed)
	}
	if snap3.Live.Speed == nil || *snap3.Live.Speed != 40 {
		t.Errorf("new answer speed = %v", snap3.Live.Speed)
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

func TestPollPyroclastRecentFromLog(t *testing.T) {
	f := newPyroclastFixture(t, pyroclastStatsIdle, pyroclastStatusIdle, pyroclastMetrics)
	f.clock = 5000
	writeLog(t, f.logPth, `01:00:00Z read 198 of 133144 tokens in 0.80 s | wrote 196 at 136.7 tok/s, 9.80 per pass | tool_calls
01:00:10Z read 1635 of 134974 tokens in 5.78 s | wrote 1164 at 55.0 tok/s, 3.39 per pass | stop
`)
	snap := f.poll()
	if len(snap.Recent) != 2 {
		t.Fatalf("recent = %d, want 2 log rows", len(snap.Recent))
	}
	r := snap.Recent[0]
	if r.Time != 3610 || r.Status != "Done" || r.PromptTokens == nil || *r.PromptTokens != 134974 || r.OutputTokens == nil || *r.OutputTokens != 1164 {
		t.Errorf("newest log row = %+v", r)
	}
	if r.ReusedTokens == nil || *r.ReusedTokens != 133339 || r.TPS == nil || *r.TPS != 55.0 {
		t.Errorf("newest log row tokens/rate = %+v", r)
	}
	if r.DurationS == nil || math.Abs(*r.DurationS-(5.78+1163.0/55.0)) > 0.05 {
		t.Errorf("newest log duration = %v", r.DurationS)
	}
	if r.CtxAfter == nil || *r.CtxAfter != 136138 {
		t.Errorf("newest log context = %v", r.CtxAfter)
	}
	plain := strings.Join(renderLines(snap, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt}), "\n")
	if !strings.Contains(plain, "Done") || !strings.Contains(plain, "134,974") {
		t.Errorf("pyroclast overview missing log recent row:\n%s", plain)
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
	s1 := snap.Slots[1]
	if s1.State != "Reading" || !s1.IsProcessing || s1.PromptTokens != 2000 || s1.Cache != 200 || s1.Processed != 1000 {
		t.Errorf("slot 1 = %+v", s1)
	}
	if s1.PromptProgress == nil || math.Abs(*s1.PromptProgress-1000.0/1800.0) > 1e-9 {
		t.Errorf("slot 1 progress = %v", s1.PromptProgress)
	}
	if s1.PromptTPS == nil || math.Abs(*s1.PromptTPS-1000.0/0.3) > 1e-6 {
		t.Errorf("slot 1 prompt tps = %v", s1.PromptTPS)
	}
	if s1.CtxUsed == nil || *s1.CtxUsed != 2000 {
		t.Errorf("slot 1 context = %v", s1.CtxUsed)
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

func TestPollPyroclastMultiSlotLiveSpeed(t *testing.T) {
	stats := `{"active":2,"decoding":2,"slots":2,"queued":0,"agents":[{"slot":0,"state":"writing","prompt":500,"read":500,"written":42},{"slot":1,"state":"writing","prompt":800,"read":800,"written":100}],"prompt":null,"tokens_total":1234,"read":[20,100.0],"last":` + pyroclastLast + `,"learnt":null,"now":1700000200.0}`
	status := `{"busy":true,"queued":0,"running":2,"slots":2,"phase":"decode","prompt_tokens":20,"generated":40,"model":"Muse-Glimmer-1.5-30B-GSQ-RCO-IQ3_XXS"}`
	f := newPyroclastFixture(t, stats, status, pyroclastMetrics)
	f.srv.setProps(strings.Replace(pyroclastProps, `"total_slots":1`, `"total_slots":2`, 1))
	snap := f.poll()
	if snap.Live.Speed != nil || snap.Live.SpeedNote != "unavailable" {
		t.Fatalf("first multi-slot speed = %v %q", snap.Live.Speed, snap.Live.SpeedNote)
	}
	if len(snap.Slots) != 2 || snap.Slots[0].TG != nil || snap.Slots[1].TG != nil {
		t.Fatalf("first multi-slot slots = %+v", snap.Slots)
	}

	f.clock += 1
	f.srv.setStats(200, `{"active":2,"decoding":2,"slots":2,"queued":0,"agents":[{"slot":0,"state":"writing","prompt":500,"read":500,"written":82},{"slot":1,"state":"writing","prompt":800,"read":800,"written":110}],"prompt":null,"tokens_total":1254,"read":[20,100.0],"last":`+pyroclastLast+`,"learnt":null,"now":1700000201.0}`)
	snap2 := f.poll()
	if snap2.Live.Speed == nil || *snap2.Live.Speed != 40 || snap2.Live.SpeedNote != "now" {
		t.Errorf("multi-slot live speed = %v %q", snap2.Live.Speed, snap2.Live.SpeedNote)
	}
	if snap2.Live.ContextUsed == nil || *snap2.Live.ContextUsed != 582 {
		t.Errorf("multi-slot live context = %v", snap2.Live.ContextUsed)
	}
	if snap2.Slots[0].TG == nil || *snap2.Slots[0].TG != 40 || snap2.Slots[1].TG == nil || *snap2.Slots[1].TG != 10 {
		t.Errorf("multi-slot per-slot speeds = %+v", snap2.Slots)
	}

	// Slot 1 finishes; slot 0 keeps writing and must keep a live speed.
	f.clock += 1
	last2 := `{"cache_n":0,"prompt_n":800,"prompt_ms":1000.0,"prompt_per_second":800.0,"predicted_n":12,"predicted_ms":1000.0,"predicted_per_second":11.0,"draft_n":0,"draft_n_accepted":0,"expert_n":0,"expert_n_vram":0}`
	f.srv.setStats(200, `{"active":1,"decoding":1,"slots":2,"queued":0,"agents":[{"slot":0,"state":"writing","prompt":500,"read":500,"written":122},{"slot":1,"state":"idle","prompt":0,"read":0,"written":0}],"prompt":null,"tokens_total":1274,"read":[20,100.0],"last":`+last2+`,"learnt":null,"now":1700000202.0}`)
	snap3 := f.poll()
	if snap3.Live.Speed == nil || *snap3.Live.Speed != 40 {
		t.Errorf("speed after other slot finished = %v", snap3.Live.Speed)
	}
	if snap3.Live.ContextUsed == nil || *snap3.Live.ContextUsed != 622 {
		t.Errorf("context after other slot finished = %v", snap3.Live.ContextUsed)
	}
	if snap3.Slots[1].State != "Idle" || snap3.Slots[1].IsProcessing {
		t.Errorf("finished slot = %+v", snap3.Slots[1])
	}
}

func TestPyroclastPaceNeedsSteadyWindow(t *testing.T) {
	marks := []pyroclastMark{{At: 100, Tokens: 10}, {At: 100.2, Tokens: 20}}
	if speed := pyroclastPace(marks); speed != nil {
		t.Errorf("too-short window speed = %v", *speed)
	}
	marks = append(marks, pyroclastMark{At: 101, Tokens: 50})
	if speed := pyroclastPace(marks); speed == nil || math.Abs(*speed-40) > 1e-9 {
		t.Errorf("steady speed = %v, want 40", speed)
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
