package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const betelTelemetryPrefill = `{
  "schema_version": 1,
  "server": {"state":"processing","phase":"prefill","version":"0.10.1","active_requests":1,"queued_requests":0},
  "model": {"name":"betelgeuse-muse-glimmer-1.5-30b-fq4-g256","path":"/models/betel.gguf","format":"GGUF (FQ4_G256 / MT12)","context_capacity_tokens":524288},
  "performance": {"prompt_tokens_per_second":0.0,"generation_tokens_per_second":0.0,"instant_prompt_tokens_per_second":678.76,"instant_generation_tokens_per_second":0.0,"rolling_prompt_tokens_per_second":680.36,"rolling_generation_tokens_per_second":0.0,"prompt_tokens_total":160293,"prompt_tokens_cached_total":0,"generated_tokens_total":0},
  "context": {"capacity_tokens":524288,"active_tokens":115200,"remaining_tokens":409088},
  "glimmer": {"active":true,"phase":"prefill","last_prompt_tokens":160293,"last_cached_tokens":0,"last_prefill_done":115200,"rolling_prefill_tps":680.36,"rolling_decode_tps":0.0},
  "slots": [{"id":0,"active":true,"phase":"prefill","prompt_tokens":160293,"generated_tokens":0,"context_tokens":115200,"context_capacity_tokens":524288,"timings":{"predicted_per_second":null,"prompt_per_second":null}}],
  "requests": [{"id":0,"task_id":2,"phase":"prefill","prompt_tokens":160293,"generated_tokens":0,"context_capacity_tokens":524288,"timings":{"predicted_per_second":null}}],
  "recent_requests": []
}`

const betelTelemetryDecode = `{
  "schema_version": 1,
  "server": {"state":"processing","phase":"decode","version":"0.10.1","active_requests":1,"queued_requests":0},
  "model": {"name":"betelgeuse-muse-glimmer-1.5-30b-fq4-g256","path":"/models/betel.gguf","format":"GGUF (FQ4_G256 / MT12)","context_capacity_tokens":524288},
  "performance": {"prompt_tokens_per_second":680.74,"generation_tokens_per_second":27.63,"instant_prompt_tokens_per_second":0.0,"instant_generation_tokens_per_second":29.28,"rolling_prompt_tokens_per_second":488.25,"rolling_generation_tokens_per_second":34.65,"prompt_tokens_total":160293,"prompt_tokens_cached_total":0,"generated_tokens_total":141},
  "context": {"capacity_tokens":524288,"active_tokens":160434,"remaining_tokens":363854},
  "glimmer": {"active":true,"phase":"decode","last_prompt_tokens":160293,"last_cached_tokens":0,"last_prefill_done":160293,"rolling_prefill_tps":488.25,"rolling_decode_tps":34.65,"current_generated_tokens":141},
  "slots": [{"id":0,"active":true,"phase":"decode","prompt_tokens":160293,"generated_tokens":141,"context_tokens":160434,"context_capacity_tokens":524288,"timings":{"predicted_per_second":34.65,"prompt_per_second":null}}],
  "requests": [{"id":0,"task_id":2,"phase":"decode","prompt_tokens":160293,"generated_tokens":141,"context_capacity_tokens":524288,"timings":{"predicted_per_second":34.65}}],
  "recent_requests": [{
    "finished_at_ms": 1798389176731,
    "task_id": 7,
    "stop": "eos",
    "prompt_tokens": 76715,
    "cached_tokens": 76554,
    "generated_tokens": 18,
    "prompt_ms": 846.71,
    "generation_ms": 503.52,
    "prompt_tokens_per_second": 190.15,
    "generation_tokens_per_second": 33.76,
    "draft_tokens": 21,
    "draft_accepted": 11
  }]
}`

func newBetelFixture(t *testing.T, body string) *collectFixture {
	t.Helper()
	f := newCollectFixture(t, "", testHW)
	f.srv.setHealth(200, `{"status":"ok"}`)
	f.srv.setProps(`{"default_generation_settings":{"n_ctx":524288,"params":{"max_tokens":16384}},"total_slots":1,"model_alias":"betelgeuse-muse-glimmer-1.5-30b-fq4-g256","model_ftype":"FQ4_G256 MT12","model_path":"/models/betel.gguf"}`)
	// /slots and /metrics time out / fail while the direct engine is busy.
	f.srv.setSlots(`[]`)
	f.srv.setMetrics(500, "")
	f.srv.setTelemetry(body)
	return f
}

func TestPollBetelTelemetryPrefillAndDecode(t *testing.T) {
	f := newBetelFixture(t, betelTelemetryPrefill)
	snap := f.poll()
	if snap.ConnectionState != "live" || snap.Source != engineBetelgeuse {
		t.Fatalf("identity = %q / %q / err=%q", snap.ConnectionState, snap.Source, snap.Error)
	}
	if snap.Error != "" {
		t.Fatalf("unexpected error: %q", snap.Error)
	}
	l := snap.Live
	if l.State != "Reading" || l.PhaseText != "Reading prompt" {
		t.Fatalf("live = %+v", l)
	}
	if l.Speed == nil || *l.Speed != 680.36 || l.SpeedNote != "reading the prompt" {
		t.Errorf("speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.ProgressDone == nil || *l.ProgressDone != 115200 || l.ProgressTotal == nil || *l.ProgressTotal != 160293 {
		t.Errorf("progress = %v / %v", l.ProgressDone, l.ProgressTotal)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 115200 || l.ContextMax == nil || *l.ContextMax != 524288 {
		t.Errorf("context = %v / %v", l.ContextUsed, l.ContextMax)
	}
	if !snap.Metrics.Available {
		t.Error("telemetry metrics should be available")
	}
	if snap.Model.Alias != "betelgeuse-muse-glimmer-1.5-30b-fq4-g256" || snap.Model.NCtx == nil || *snap.Model.NCtx != 524288 {
		t.Errorf("model = %+v", snap.Model)
	}
	if len(snap.Slots) != 1 || !snap.Slots[0].IsProcessing || snap.Slots[0].State != "Reading" || snap.Slots[0].TaskID == nil || *snap.Slots[0].TaskID != 2 {
		t.Errorf("slots = %+v", snap.Slots)
	}

	f.srv.setTelemetry(betelTelemetryDecode)
	snap = f.poll()
	l = snap.Live
	if l.State != "Generating" || l.PhaseText != "Generating a reply" {
		t.Fatalf("decode state = %+v", l)
	}
	if l.Speed == nil || *l.Speed != 34.65 || l.SpeedNote != "now" {
		t.Errorf("decode speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 160434 {
		t.Errorf("decode context = %v", l.ContextUsed)
	}
	if len(snap.Recent) != 1 {
		t.Fatalf("recent = %+v", snap.Recent)
	}
	r := snap.Recent[0]
	if r.TaskID != 7 || r.Status != "Done" || r.TPS == nil || *r.TPS != 33.76 || r.DurationS == nil {
		t.Errorf("recent record = %+v", r)
	}
	if r.PromptTokens == nil || *r.PromptTokens != 76715 || r.ReusedTokens == nil || *r.ReusedTokens != 76554 || r.OutputTokens == nil || *r.OutputTokens != 18 {
		t.Errorf("recent tokens = %+v", r)
	}
	if r.CtxAfter == nil || *r.CtxAfter != 76733 {
		t.Errorf("recent ctx = %v", r.CtxAfter)
	}
	if *r.DurationS != (846.71+503.52)/1000.0 {
		t.Errorf("recent duration = %v", *r.DurationS)
	}
	plain := strings.Join(renderLines(snap, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: snap.SampledAt}), "\n")
	if !strings.Contains(plain, "[LIVE]") || !strings.Contains(plain, "34.6 tok/s") || !strings.Contains(plain, "BETELGEUSE  Overview") {
		t.Errorf("overview missing live speed or engine label:\n%s", plain)
	}
}

func TestPollBetelIdle(t *testing.T) {
	body := `{
	  "schema_version": 1,
	  "server": {"state":"idle","phase":"idle","version":"0.10.1","active_requests":0,"queued_requests":0},
	  "model": {"name":"betel","context_capacity_tokens":4096},
	  "performance": {"generation_tokens_per_second":27.63,"rolling_prompt_tokens_per_second":0,"rolling_generation_tokens_per_second":0},
	  "context": {"capacity_tokens":4096,"active_tokens":0},
	  "glimmer": {"active":true,"phase":"idle","last_req_decode_tps":25.5},
	  "slots": [{"id":0,"active":false,"phase":"idle","context_capacity_tokens":4096}],
	  "requests": [],
	  "recent_requests": [{"finished_at_ms": 1798389176731,"task_id": 8,"stop":"eos","prompt_tokens":100,"cached_tokens":80,"generated_tokens":10,"prompt_ms":20,"generation_ms":400,"prompt_tokens_per_second":500,"generation_tokens_per_second":25}]
	}`
	f := newBetelFixture(t, body)
	snap := f.poll()
	l := snap.Live
	if l.State != "Idle" {
		t.Fatalf("state = %+v", l)
	}
	if l.Speed == nil || *l.Speed != 27.63 || l.SpeedNote != "average of the run" {
		t.Errorf("idle speed = %v %q", l.Speed, l.SpeedNote)
	}
	if l.ContextUsed == nil || *l.ContextUsed != 110 {
		t.Errorf("idle context = %v", l.ContextUsed)
	}
	if len(snap.Recent) != 1 || snap.Recent[0].TaskID != 8 {
		t.Errorf("recent = %+v", snap.Recent)
	}
}

func TestPollAutoDetectBetelAndLlama(t *testing.T) {
	f := newCollectFixture(t, doneLog, testHW)
	llama := f.poll()
	if llama.Source != engineLlama {
		t.Fatalf("llama source = %q", llama.Source)
	}
	if lines := strings.Join(renderLines(llama, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: llama.SampledAt}), "\n"); !strings.Contains(lines, "LLAMA.CPP  Overview") {
		t.Errorf("llama label missing:\n%s", lines)
	}

	f.srv.setTelemetry(betelTelemetryDecode)
	betel := f.poll()
	if betel.Source != engineBetelgeuse || betel.Live.State != "Generating" {
		t.Fatalf("betel snapshot = %q / %+v", betel.Source, betel.Live)
	}
	if len(betel.History["speed"]) != 1 || betel.History["speed"][0] == nil || *betel.History["speed"][0] != 34.65 {
		t.Errorf("betel history = %v", betel.History["speed"])
	}
	lines := strings.Join(renderLines(betel, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: betel.SampledAt}), "\n")
	if !strings.Contains(lines, "BETELGEUSE  Overview") || strings.Contains(lines, "LLAMA.CPP  Overview") {
		t.Errorf("betel overview label wrong:\n%s", lines)
	}

	f.srv.clearTelemetry()
	back := f.poll()
	if back.Source != engineLlama || back.Model.Alias != "test-model" || len(back.Recent) != 1 {
		t.Fatalf("back to llama snapshot = %q / %q / recent %d", back.Source, back.Model.Alias, len(back.Recent))
	}
	if lines := strings.Join(renderLines(back, renderOptions{width: 110, height: 36, theme: "dark", glyphs: "unicode", color: false, now: back.SampledAt}), "\n"); !strings.Contains(lines, "LLAMA.CPP  Overview") {
		t.Errorf("llama label after switch back missing:\n%s", lines)
	}
}

func TestFindLlamaProcessMatchesBelServer(t *testing.T) {
	tmp := t.TempDir()
	proc := filepath.Join(tmp, "proc")
	logPath := filepath.Join(tmp, "betel.log")
	mkfile(t, logPath, "")
	mkfile(t, filepath.Join(proc, "stat"), "cpu  1 2 3 4\nbtime 1000\n")
	bin := "/mnt/data/llm/BetelgeuseRDNA2/build-hip/bin/bel-server"
	cmd := []byte(bin + "\x00--host\x00127.0.0.1\x00--port\x008081\x00--metrics\x00")
	mkfile(t, filepath.Join(proc, "682276", "cmdline"), string(cmd))
	fields := make([]string, 22)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "R"
	fields[19] = "100"
	mkfile(t, filepath.Join(proc, "682276", "stat"), "682276 (bel-server) "+joinFields(fields)+"\n")
	if err := os.MkdirAll(filepath.Join(proc, "682276", "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(logPath, filepath.Join(proc, "682276", "fd", "1")); err != nil {
		t.Fatal(err)
	}
	info, ok := findLlamaProcess(8081, proc)
	if !ok {
		t.Fatal("bel-server not found")
	}
	if info.PID != 682276 || info.StartEpoch != 1001 || info.LogPath != logPath {
		t.Errorf("proc info = %+v", info)
	}
	if len(info.Cmdline) != 6 || info.Cmdline[0] != bin {
		t.Errorf("cmdline = %v", info.Cmdline)
	}
}
