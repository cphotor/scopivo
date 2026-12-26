package main

import (
	"bufio"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var metricLineRe = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{[^}]*\})?\s+(.+)$`)

// parseMetricsText parses Prometheus text exposition used by llama-server /metrics.
func parseMetricsText(text string) Metrics {
	out := Metrics{Available: true, Values: map[string]float64{}, Help: map[string]string{}}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "#") {
			if strings.HasPrefix(line, "# HELP ") {
				rest := strings.TrimPrefix(line, "# HELP ")
				if i := strings.IndexAny(rest, " \t"); i > 0 {
					out.Help[rest[:i]] = strings.TrimSpace(rest[i+1:])
				}
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := metricLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name, labels, rest := m[1], m[2], m[3]
		valStr := strings.Fields(rest)[0]
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
			if labels != "" {
				out.Labeled = append(out.Labeled, MetricLine{Name: name, Labels: labels})
			}
			continue
		}
		if labels == "" {
			out.Values[name] = val
		} else {
			out.Labeled = append(out.Labeled, MetricLine{Name: name, Labels: labels, Value: fptr(val)})
		}
	}
	return out
}

func metricVal(m Metrics, name string) *float64 {
	if v, ok := m.Values[name]; ok {
		return fptr(v)
	}
	return nil
}

// computeRates derives engine-wide rates/averages from /metrics counters.
func computeRates(m Metrics) Rates {
	var r Rates
	if !m.Available {
		return r
	}
	prompt := metricVal(m, "llamacpp:prompt_tokens_total")
	cached := metricVal(m, "llamacpp:prompt_tokens_cached_total")
	promptSec := metricVal(m, "llamacpp:prompt_seconds_total")
	pred := metricVal(m, "llamacpp:tokens_predicted_total")
	predSec := metricVal(m, "llamacpp:tokens_predicted_seconds_total")
	if pred != nil && predSec != nil && *predSec > 0 && *pred > 0 {
		r.AnswerTPS = fptr(*pred / *predSec)
	}
	if prompt != nil && promptSec != nil && *promptSec > 0 && *prompt > 0 {
		r.PromptTPS = fptr(*prompt / *promptSec)
	}
	if prompt != nil && cached != nil && (*prompt+*cached) > 0 {
		r.CacheHitPct = fptr(*cached / (*prompt + *cached) * 100)
	}
	r.RequestsProcessing = metricVal(m, "llamacpp:requests_processing")
	r.RequestsDeferred = metricVal(m, "llamacpp:requests_deferred")
	return r
}

// MetricsInterval tracks counter values between polls for short-window rates.
type MetricsInterval struct {
	At        float64
	Predicted float64
	Prompt    float64
	Has       bool
}

func (iv *MetricsInterval) Observe(m Metrics, now float64) (decodeRate, promptRate *float64) {
	if !m.Available {
		return nil, nil
	}
	pred := metricVal(m, "llamacpp:tokens_predicted_total")
	prompt := metricVal(m, "llamacpp:prompt_tokens_total")
	if pred == nil || prompt == nil {
		return nil, nil
	}
	if iv.Has && now > iv.At {
		dt := now - iv.At
		if *pred >= iv.Predicted && *prompt >= iv.Prompt {
			if d := (*pred - iv.Predicted) / dt; d > 0 {
				decodeRate = fptr(d)
			}
			if d := (*prompt - iv.Prompt) / dt; d > 0 {
				promptRate = fptr(d)
			}
		}
	}
	iv.At, iv.Predicted, iv.Prompt, iv.Has = now, *pred, *prompt, true
	return decodeRate, promptRate
}
