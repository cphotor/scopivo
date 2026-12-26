package main

import (
	"math"
	"testing"
)

const sampleMetrics = `# HELP llamacpp:prompt_tokens_total Number of prompt tokens processed
# TYPE llamacpp:prompt_tokens_total counter
llamacpp:prompt_tokens_total 200
llamacpp:prompt_tokens_cached_total 800
llamacpp:prompt_seconds_total 4
llamacpp:tokens_predicted_total 90
llamacpp:tokens_predicted_seconds_total 3
llamacpp:requests_processing 1
llamacpp:requests_deferred 2
llamacpp:n_decode_total{foo="bar"} 7
llamacpp:bad_value NaN
llamacpp:unavailable_metric 0
`

func TestParseMetricsAndRates(t *testing.T) {
	m := parseMetricsText(sampleMetrics)
	if !m.Available {
		t.Fatal("metrics should be available")
	}
	if got := m.Values["llamacpp:prompt_tokens_total"]; got != 200 {
		t.Fatalf("prompt total = %v, want 200", got)
	}
	if len(m.Labeled) != 1 || m.Labeled[0].Name != "llamacpp:n_decode_total" || m.Labeled[0].Value == nil || *m.Labeled[0].Value != 7 {
		t.Fatalf("labeled metrics = %+v", m.Labeled)
	}
	if got := m.Help["llamacpp:prompt_tokens_total"]; got != "Number of prompt tokens processed" {
		t.Fatalf("help = %q", got)
	}
	if _, ok := m.Values["llamacpp:bad_value"]; ok {
		t.Fatal("NaN must not be stored as a value")
	}

	r := computeRates(m)
	want := map[string]struct {
		got  *float64
		want float64
	}{
		"answer_tps":    {r.AnswerTPS, 30},
		"prompt_tps":    {r.PromptTPS, 50},
		"cache_hit_pct": {r.CacheHitPct, 80},
		"processing":    {r.RequestsProcessing, 1},
		"deferred":      {r.RequestsDeferred, 2},
	}
	for name, c := range want {
		if c.got == nil || math.Abs(*c.got-c.want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
}

func TestComputeRatesNoMetrics(t *testing.T) {
	r := computeRates(Metrics{Available: false})
	if r.AnswerTPS != nil || r.PromptTPS != nil || r.CacheHitPct != nil || r.RequestsProcessing != nil || r.RequestsDeferred != nil {
		t.Fatalf("missing metrics must not invent values: %+v", r)
	}
}

func TestMetricsIntervalObserve(t *testing.T) {
	var iv MetricsInterval
	m1 := parseMetricsText("llamacpp:tokens_predicted_total 100\nllamacpp:prompt_tokens_total 200\n")
	if d, p := iv.Observe(m1, 10); d != nil || p != nil {
		t.Fatalf("first sample cannot have a rate: %v %v", d, p)
	}
	m2 := parseMetricsText("llamacpp:tokens_predicted_total 150\nllamacpp:prompt_tokens_total 300\n")
	d, p := iv.Observe(m2, 12)
	if d == nil || *d != 25 || p == nil || *p != 50 {
		t.Fatalf("interval rates = %v %v, want 25 50", d, p)
	}
	// Counter reset: no negative rate, and the new baseline is kept.
	m3 := parseMetricsText("llamacpp:tokens_predicted_total 10\nllamacpp:prompt_tokens_total 20\n")
	if d, p := iv.Observe(m3, 13); d != nil || p != nil {
		t.Fatalf("counter reset produced a rate: %v %v", d, p)
	}
	m4 := parseMetricsText("llamacpp:tokens_predicted_total 30\nllamacpp:prompt_tokens_total 40\n")
	d, p = iv.Observe(m4, 14)
	if d == nil || *d != 20 || p == nil || *p != 20 {
		t.Fatalf("after reset rates = %v %v, want 20 20", d, p)
	}
	if d, p := iv.Observe(Metrics{Available: false}, 15); d != nil || p != nil {
		t.Fatalf("unavailable metrics gave rates: %v %v", d, p)
	}
}
