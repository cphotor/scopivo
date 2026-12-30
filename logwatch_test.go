package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const task42Log = `0.01.000.000 I slot launch_slot_: id  0 | task 42 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id  0 | task 42 | prompt processing, n_tokens =   512, progress = 0.50, t =   1.00 s /  512.00 tokens per second
0.02.100.000 I slot print_timing: id  0 | task 42 | prompt processing, n_tokens =  1024, progress = 1.00, t =   2.00 s /  400.00 tokens per second
0.03.000.000 I slot print_timing: id  0 | task 42 | prompt eval time =     500.00 ms /   100 tokens (    5.00 ms per token,   200.00 tokens per second)
0.03.100.000 I slot print_timing: id  0 | task 42 |        eval time =    1000.00 ms /    10 tokens (  100.00 ms per token,    10.00 tokens per second)
0.04.000.000 I slot print_timing: id  0 | task 42 |       total time =    4000.00 ms /   110 tokens
0.04.100.000 I slot print_timing: id  0 | task 42 |   graphs reused =       7
0.06.000.000 I slot print_timing: id  0 | task 42 |        n_gen = 10, tg = 12.50 t/s, tg_3s = 11.50 t/s
`

func TestLogWatcherParseTaskAndRelease(t *testing.T) {
	w, path := testLogWatcher(t, task42Log, 1000)
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	if got := w.Recent(); len(got) != 0 {
		t.Fatalf("task not released yet, recent = %d", len(got))
	}
	p, g, g3 := w.TaskSpeeds(42)
	if p == nil || *p != 400 || g == nil || *g != 12.5 || g3 == nil || *g3 != 11.5 {
		t.Fatalf("task speeds = %v %v %v", p, g, g3)
	}
	if !w.taskKnownGen(42) {
		t.Fatal("task 42 should be known as generating")
	}
	lp, lg, lg3 := w.LatestSpeeds()
	if lp == nil || *lp != 400 || lg == nil || *lg != 12.5 || lg3 == nil || *lg3 != 11.5 {
		t.Fatalf("latest speeds = %v %v %v", lp, lg, lg3)
	}

	appendLog(t, path, "0.07.500.000 I slot      release: id  0 | task 42 | stop processing: n_tokens = 1100, truncated = 0\n")
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	got := w.Recent()
	if len(got) != 1 {
		t.Fatalf("recent = %d, want 1", len(got))
	}
	r := got[0]
	if r.TaskID != 42 || r.Slot != 0 || r.Status != "Done" {
		t.Fatalf("record identity/status = %+v", r)
	}
	if math.Abs(r.Time-(1007.5)) > 1e-9 {
		t.Errorf("time = %v, want 1007.5", r.Time)
	}
	checkF := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	checkF("ctx_after", r.CtxAfter, 1100)
	checkF("output", r.OutputTokens, 10)
	checkF("prompt", r.PromptTokens, 1090)
	checkF("reused", r.ReusedTokens, 990)
	checkF("tps", r.TPS, 10)
	checkF("duration", r.DurationS, 4)
	checkF("prompt_eval_ms", r.PromptEvalMS, 500)
	checkF("prompt_eval_tps", r.PromptEvalTPS, 200)
	checkF("eval_ms", r.EvalMS, 1000)
	checkF("total_ms", r.TotalMS, 4000)
	if r.GraphsReused == nil || *r.GraphsReused != 7 {
		t.Errorf("graphs reused = %v", r.GraphsReused)
	}
	if p, g, g3 := w.TaskSpeeds(42); p != nil || g != nil || g3 != nil {
		t.Errorf("released task speeds should be gone: %v %v %v", p, g, g3)
	}
	if lp, lg, lg3 := w.LatestSpeeds(); lp != nil || lg != nil || lg3 != nil {
		t.Errorf("latest speeds should clear on release: %v %v %v", lp, lg, lg3)
	}
}

func TestLogWatcherCancelledAndHalfLine(t *testing.T) {
	w, path := testLogWatcher(t, "", 2000)
	appendLog(t, path, "0.01.000.000 I slot launch_slot_: id 1 | task 77 | processing task, is_child = 0\n")
	appendLog(t, path, "0.02.000.000 I slot print_timing: id 1 | task 77 | prompt processing, n_tokens = 128, progress = 0.50, t = 1.00 s / 128.00 tokens per second\n")
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	// Write a line in two halves; nothing should parse until the newline arrives.
	first := "0.03.000.000 W srv          stop: cancel task, id_task = 77\n0.04.000.000 I slot      release: id 1 | task 77 | stop processing: n_tokens = 200, truncated = 0\n"
	cut := 20
	appendLog(t, path, first[:cut])
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(w.Recent()) != 0 {
		t.Fatalf("half line must not finish a task: %+v", w.Recent())
	}
	appendLog(t, path, first[cut:])
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	got := w.Recent()
	if len(got) != 1 {
		t.Fatalf("recent = %d, want 1", len(got))
	}
	if got[0].Status != "Stopped" || got[0].Note != "cancelled" {
		t.Fatalf("record = %+v", got[0])
	}
	if got[0].OutputTokens != nil || got[0].PromptTokens != nil || got[0].ReusedTokens != nil || got[0].TPS != nil {
		t.Errorf("cancelled task without timings must keep values nil: %+v", got[0])
	}
	if got[0].CtxAfter == nil || *got[0].CtxAfter != 200 {
		t.Errorf("ctx_after = %v, want 200", got[0].CtxAfter)
	}
}

func TestLogWatcherPyroclastAnswers(t *testing.T) {
	log := `01:00:00Z read 198 of 133144 tokens in 0.80 s | wrote 196 at 136.7 tok/s, 9.80 per pass | tool_calls
01:00:05Z read 1635 of 134974 tokens in 5.78 s (282.8 tok/s) | wrote 1164 at 55.0 tok/s, 3.39 per pass, 60% of experts in VRAM | stop
01:00:10Z [2] read 5 of 900 tokens in 0.05 s (conversation restored) | wrote 300 at 240.1 tok/s, 2.90 per pass | 1 picture(s) | stop
01:00:15Z read 1611 of 139116 tokens in 5.81 s | wrote 805 at 54.0 tok/s, 3.35 per pass | cancelled
01:00:20Z read 10 of 20 tokens in 0.10 s | wrote 1 at 0.0 tok/s, 1.00 per pass | stop
`
	w, _ := testLogWatcher(t, log, 0)
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	got := w.Recent()
	if len(got) != 5 {
		t.Fatalf("recent = %d, want 5", len(got))
	}
	check := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 0.05 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	r := got[4]
	if r.Slot != 0 || r.Status != "Done" || r.Time != 3600 {
		t.Errorf("oldest identity = %+v", r)
	}
	check("prompt", r.PromptTokens, 133144)
	check("reused", r.ReusedTokens, 132946)
	check("output", r.OutputTokens, 196)
	check("tps", r.TPS, 136.7)
	check("prompt_ms", r.PromptEvalMS, 800)
	check("prompt_tps", r.PromptEvalTPS, 247.5)
	check("eval_ms", r.EvalMS, 195.0/136.7*1000.0)
	check("duration", r.DurationS, 0.8+195.0/136.7)
	check("ctx", r.CtxAfter, 133340)

	r = got[3]
	if r.Status != "Done" {
		t.Errorf("experts line = %+v", r)
	}
	check("explicit prompt tps", r.PromptEvalTPS, 282.8)
	check("explicit prompt ms", r.PromptEvalMS, 5780)

	r = got[2]
	if r.Slot != 2 || r.Status != "Done" || r.Time != 3610 {
		t.Errorf("multi-slot/restored line = %+v", r)
	}
	check("restored prompt", r.PromptTokens, 900)
	check("restored reused", r.ReusedTokens, 895)
	check("restored prompt tps", r.PromptEvalTPS, 100)
	check("restored ctx", r.CtxAfter, 1200)

	r = got[1]
	if r.Status != "Stopped" || r.Note != "cancelled" {
		t.Errorf("cancelled line = %+v", r)
	}

	r = got[0]
	if r.Status != "Done" || r.Time != 3620 {
		t.Errorf("single-token line = %+v", r)
	}
	if r.TPS != nil || r.EvalMS != nil || r.TotalMS != nil || r.DurationS != nil {
		t.Errorf("single-token write timing must stay nil: %+v", r)
	}
	check("single-token prompt", r.PromptTokens, 20)
	check("single-token output", r.OutputTokens, 1)
}

func TestLogWatcherTruncateAndRotate(t *testing.T) {
	w, path := testLogWatcher(t, task42Log+"0.07.500.000 I slot      release: id  0 | task 42 | stop processing: n_tokens = 1100, truncated = 0\n", 1000)
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(w.Recent()) != 1 {
		t.Fatalf("recent = %d, want 1", len(w.Recent()))
	}
	// Truncate the same file (smaller than offset) and write a new task.
	newContent := `0.01.000.000 I slot launch_slot_: id 0 | task 50 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id 0 | task 50 |        eval time = 500.00 ms / 5 tokens ( 100.00 ms per token, 10.00 tokens per second)
0.03.000.000 I slot print_timing: id 0 | task 50 |       total time = 1500.00 ms / 5 tokens
0.04.000.000 I slot      release: id 0 | task 50 | stop processing: n_tokens = 305, truncated = 0
`
	writeLog(t, path, newContent)
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	got := w.Recent()
	if len(got) != 2 || got[0].TaskID != 50 {
		t.Fatalf("after truncate recent = %+v", got)
	}
	if got[0].PromptTokens == nil || *got[0].PromptTokens != 300 || got[0].ReusedTokens != nil {
		t.Errorf("task 50 tokens without prompt_eval line = %+v", got[0])
	}
	if got[0].CtxAfter == nil || *got[0].CtxAfter != 305 {
		t.Errorf("task 50 ctx = %v", got[0].CtxAfter)
	}

	// Rotate: move the file away and create a new inode at the old path.
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	writeLog(t, path, `0.01.000.000 I slot launch_slot_: id 0 | task 60 | processing task, is_child = 0
0.02.000.000 I slot print_timing: id 0 | task 60 |        eval time = 1000.00 ms / 2 tokens ( 500.00 ms per token, 2.00 tokens per second)
0.03.000.000 I slot print_timing: id 0 | task 60 |       total time = 1000.00 ms / 2 tokens
0.04.000.000 I slot      release: id 0 | task 60 | stop processing: n_tokens = 102, truncated = 0
`)
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	got = w.Recent()
	if len(got) != 3 || got[0].TaskID != 60 || got[1].TaskID != 50 {
		t.Fatalf("after rotate recent = %+v", got)
	}
	if got[0].TPS == nil || *got[0].TPS != 2 {
		t.Errorf("task 60 tps = %v", got[0].TPS)
	}
}

func TestLogWatcherBackfillTail(t *testing.T) {
	// Fill more than 512 KiB with irrelevant earlier lines, then end with a real request.
	var b strings.Builder
	line := strings.Repeat("x", 200) + "\n"
	for b.Len() < logTailBytes+1024 {
		b.WriteString(line)
	}
	b.WriteString("0.01.000.000 I slot launch_slot_: id 0 | task 99 | processing task, is_child = 0\n")
	b.WriteString("0.02.000.000 I slot print_timing: id 0 | task 99 |        eval time = 100.00 ms / 1 tokens ( 100.00 ms per token, 10.00 tokens per second)\n")
	b.WriteString("0.03.000.000 I slot      release: id 0 | task 99 | stop processing: n_tokens = 101, truncated = 0\n")
	p := filepath.Join(t.TempDir(), "big.log")
	writeLog(t, p, b.String())
	w := newLogWatcher(p, 0, func() float64 { return float64(time.Now().Unix()) })
	if err := w.Poll(); err != nil {
		t.Fatal(err)
	}
	got := w.Recent()
	if len(got) != 1 || got[0].TaskID != 99 {
		t.Fatalf("backfill recent = %+v", got)
	}
	if got[0].OutputTokens == nil || *got[0].OutputTokens != 1 {
		t.Errorf("backfill output = %v", got[0].OutputTokens)
	}
}
