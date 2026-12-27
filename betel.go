package main

import (
	"encoding/json"
	"strings"
)

// BetelgeuseRDNA2 (bel-server) is a llama.cpp fork whose /metrics and /slots
// endpoints are served through the task queue and can block while the direct
// glimmer engine is generating. Its /betelgeuse/telemetry endpoint answers
// immediately and provides live state, speed, context and recent requests.
type betelTelemetryRaw struct {
	SchemaVersion   int             `json:"schema_version"`
	TimestampUnixMS json.RawMessage `json:"timestamp_unix_ms"`
	Server          struct {
		State          string   `json:"state"`
		Phase          string   `json:"phase"`
		Version        string   `json:"version"`
		UptimeSeconds  *float64 `json:"uptime_seconds"`
		ActiveRequests *float64 `json:"active_requests"`
		QueuedRequests *float64 `json:"queued_requests"`
	} `json:"server"`
	Model struct {
		Name                  string   `json:"name"`
		Path                  string   `json:"path"`
		Format                string   `json:"format"`
		Architecture          string   `json:"architecture"`
		IsMoE                 *bool    `json:"is_moe"`
		ContextCapacityTokens *float64 `json:"context_capacity_tokens"`
	} `json:"model"`
	Performance struct {
		PromptTPS               *float64 `json:"prompt_tokens_per_second"`
		GenerationTPS           *float64 `json:"generation_tokens_per_second"`
		InstantPromptTPS        *float64 `json:"instant_prompt_tokens_per_second"`
		InstantGenerationTPS    *float64 `json:"instant_generation_tokens_per_second"`
		RollingPromptTPS        *float64 `json:"rolling_prompt_tokens_per_second"`
		RollingGenerationTPS    *float64 `json:"rolling_generation_tokens_per_second"`
		PromptTokensTotal       *float64 `json:"prompt_tokens_total"`
		PromptTokensCachedTotal *float64 `json:"prompt_tokens_cached_total"`
		CacheHitRate            *float64 `json:"cache_hit_rate"`
		GeneratedTokensTotal    *float64 `json:"generated_tokens_total"`
	} `json:"performance"`
	Context struct {
		CapacityTokens  *float64 `json:"capacity_tokens"`
		ActiveTokens    *float64 `json:"active_tokens"`
		RemainingTokens *float64 `json:"remaining_tokens"`
		Utilization     *float64 `json:"utilization"`
	} `json:"context"`
	Glimmer struct {
		Active           bool     `json:"active"`
		Mode             string   `json:"mode"`
		DraftName        string   `json:"draft_name"`
		DraftType        string   `json:"draft_type"`
		Phase            string   `json:"phase"`
		Capacity         *float64 `json:"capacity"`
		Pos              *float64 `json:"pos"`
		CurrentGenerated *float64 `json:"current_generated_tokens"`
		RollingDecodeTPS *float64 `json:"rolling_decode_tps"`
		RollingPrefill   *float64 `json:"rolling_prefill_tps"`
		LastPrefillTPS   *float64 `json:"last_prefill_tps"`
		LastRoundTPS     *float64 `json:"last_round_tps"`
		LastPromptTokens *float64 `json:"last_prompt_tokens"`
		LastCachedTokens *float64 `json:"last_cached_tokens"`
		LastPrefillDone  *float64 `json:"last_prefill_done"`
		LastReqDecodeTPS *float64 `json:"last_req_decode_tps"`
		LastReqPromptTPS *float64 `json:"last_req_prompt_tps"`
	} `json:"glimmer"`
	Slots []struct {
		ID                    int      `json:"id"`
		Active                bool     `json:"active"`
		Phase                 string   `json:"phase"`
		PromptTokens          *float64 `json:"prompt_tokens"`
		GeneratedTokens       *float64 `json:"generated_tokens"`
		ContextTokens         *float64 `json:"context_tokens"`
		ContextCapacityTokens *float64 `json:"context_capacity_tokens"`
		Timings               struct {
			PredictedPerSecond *float64 `json:"predicted_per_second"`
			PromptPerSecond    *float64 `json:"prompt_per_second"`
		} `json:"timings"`
	} `json:"slots"`
	Requests []struct {
		ID                    int      `json:"id"`
		TaskID                *float64 `json:"task_id"`
		Phase                 string   `json:"phase"`
		PromptTokens          *float64 `json:"prompt_tokens"`
		GeneratedTokens       *float64 `json:"generated_tokens"`
		ContextCapacityTokens *float64 `json:"context_capacity_tokens"`
		Timings               struct {
			PredictedPerSecond *float64 `json:"predicted_per_second"`
		} `json:"timings"`
	} `json:"requests"`
	RecentRequests []betelRecentRaw `json:"recent_requests"`
}

type betelRecentRaw struct {
	FinishedAtMS           *float64 `json:"finished_at_ms"`
	TaskID                 *int     `json:"task_id"`
	Stop                   string   `json:"stop"`
	PromptTokens           *float64 `json:"prompt_tokens"`
	CachedTokens           *float64 `json:"cached_tokens"`
	GeneratedTokens        *float64 `json:"generated_tokens"`
	PromptMS               *float64 `json:"prompt_ms"`
	GenerationMS           *float64 `json:"generation_ms"`
	PromptTokensPerSecond  *float64 `json:"prompt_tokens_per_second"`
	GenerationTokensPerSec *float64 `json:"generation_tokens_per_second"`
	DraftTokens            *float64 `json:"draft_tokens"`
	DraftAccepted          *float64 `json:"draft_accepted"`
}

func parseBetelTelemetry(body []byte) (*betelTelemetryRaw, bool) {
	var raw betelTelemetryRaw
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, false
	}
	if raw.SchemaVersion <= 0 {
		return nil, false
	}
	if raw.Server.State == "" && raw.Server.Phase == "" && raw.Model.Name == "" && !raw.Glimmer.Active {
		return nil, false
	}
	return &raw, true
}

func positiveF(p *float64) *float64 {
	if p == nil || *p <= 0 {
		return nil
	}
	return copyF(p)
}

func betelMetrics(raw *betelTelemetryRaw) Metrics {
	m := Metrics{Available: true, Values: map[string]float64{}, Help: map[string]string{}}
	if raw == nil {
		return Metrics{Available: false}
	}
	perf := raw.Performance
	promptTotal := 0.0
	if perf.PromptTokensTotal != nil {
		promptTotal = *perf.PromptTokensTotal
	}
	cached := 0.0
	if perf.PromptTokensCachedTotal != nil {
		cached = *perf.PromptTokensCachedTotal
	}
	read := promptTotal - cached
	if read < 0 {
		read = 0
	}
	m.Values["llamacpp:prompt_tokens_total"] = read
	m.Values["llamacpp:prompt_tokens_cached_total"] = cached
	if perf.PromptTPS != nil && *perf.PromptTPS > 0 && promptTotal > 0 {
		m.Values["llamacpp:prompt_seconds_total"] = promptTotal / *perf.PromptTPS
	}
	if perf.GeneratedTokensTotal != nil {
		m.Values["llamacpp:tokens_predicted_total"] = *perf.GeneratedTokensTotal
		if perf.GenerationTPS != nil && *perf.GenerationTPS > 0 && *perf.GeneratedTokensTotal > 0 {
			m.Values["llamacpp:tokens_predicted_seconds_total"] = *perf.GeneratedTokensTotal / *perf.GenerationTPS
		}
	}
	active := 0.0
	if raw.Server.ActiveRequests != nil {
		active = *raw.Server.ActiveRequests
	}
	m.Values["llamacpp:requests_processing"] = active
	deferred := 0.0
	if raw.Server.QueuedRequests != nil {
		deferred = *raw.Server.QueuedRequests
	}
	m.Values["llamacpp:requests_deferred"] = deferred
	return m
}

func betelModelInfo(props *propsResponse, raw *betelTelemetryRaw, args []string) ModelInfo {
	model := ModelInfo{Loaded: true, Args: append([]string(nil), args...)}
	if props != nil {
		model.Alias = props.ModelAlias
		model.Ftype = props.ModelFtype
		model.Path = props.ModelPath
		model.Build = props.BuildInfo
		model.Modalities = props.Modalities
		model.Params = props.DefaultGenerationSettings.Params
		if props.DefaultGenerationSettings.NCtx != nil {
			model.NCtx = copyF(props.DefaultGenerationSettings.NCtx)
		}
		if props.TotalSlots != nil {
			model.TotalSlots = copyF(props.TotalSlots)
		}
	}
	if raw == nil {
		return model
	}
	if model.Alias == "" {
		model.Alias = raw.Model.Name
	}
	if model.Path == "" {
		model.Path = raw.Model.Path
	}
	if model.Ftype == "" {
		model.Ftype = raw.Model.Format
	}
	if model.Build == "" && raw.Server.Version != "" {
		model.Build = "Betelgeuse " + raw.Server.Version
	}
	if model.NCtx == nil {
		if raw.Context.CapacityTokens != nil {
			model.NCtx = copyF(raw.Context.CapacityTokens)
		} else if raw.Model.ContextCapacityTokens != nil {
			model.NCtx = copyF(raw.Model.ContextCapacityTokens)
		} else if raw.Glimmer.Capacity != nil {
			model.NCtx = copyF(raw.Glimmer.Capacity)
		}
	}
	if model.TotalSlots == nil {
		if n := len(raw.Slots); n > 0 {
			model.TotalSlots = fptr(float64(n))
		} else if len(raw.Requests) > 0 {
			model.TotalSlots = fptr(1)
		}
	}
	return model
}

func (raw *betelTelemetryRaw) buildSlots() []Slot {
	if raw == nil {
		return nil
	}
	taskBySlot := map[int]int{}
	for _, r := range raw.Requests {
		if r.TaskID != nil {
			taskBySlot[r.ID] = int(*r.TaskID)
		}
	}
	out := make([]Slot, 0, len(raw.Slots))
	for _, r := range raw.Slots {
		s := Slot{ID: r.ID, IsProcessing: r.Active}
		if r.ContextCapacityTokens != nil {
			s.NCtx = int(*r.ContextCapacityTokens)
		}
		if r.PromptTokens != nil {
			s.PromptTokens = int(*r.PromptTokens)
		}
		if r.GeneratedTokens != nil {
			s.Decoded = int(*r.GeneratedTokens)
		}
		if task, ok := taskBySlot[r.ID]; ok && task > 0 {
			s.TaskID = iptr(task)
		}
		if s.IsProcessing {
			phase := strings.ToLower(r.Phase)
			if s.Decoded > 0 || phase == "decode" || phase == "generating" {
				s.State = "Generating"
			} else {
				s.State = "Reading"
			}
			if r.ContextTokens != nil && *r.ContextTokens > 0 {
				s.CtxUsed = copyF(r.ContextTokens)
				if s.NCtx > 0 {
					s.CtxPct = fptr(*r.ContextTokens / float64(s.NCtx) * 100)
				}
			}
			if s.State == "Reading" && r.PromptTokens != nil && *r.PromptTokens > 0 {
				total := *r.PromptTokens
				done := 0.0
				if raw.Glimmer.LastPrefillDone != nil {
					done = *raw.Glimmer.LastPrefillDone
				}
				if done < 0 {
					done = 0
				}
				if done > total {
					done = total
				}
				s.PromptProgress = fptr(done / total)
			}
			if sp := positiveF(r.Timings.PromptPerSecond); sp != nil && s.State == "Reading" {
				s.PromptTPS = sp
			}
			if sp := positiveF(r.Timings.PredictedPerSecond); sp != nil && s.State == "Generating" {
				s.TG = sp
			}
		} else {
			s.State = "Idle"
		}
		out = append(out, s)
	}
	return out
}

func (raw *betelTelemetryRaw) recentRequests() []RequestRecord {
	if raw == nil {
		return nil
	}
	out := make([]RequestRecord, 0, len(raw.RecentRequests))
	for _, r := range raw.RecentRequests {
		rec := RequestRecord{
			Slot:          0,
			PromptTokens:  copyF(r.PromptTokens),
			ReusedTokens:  copyF(r.CachedTokens),
			OutputTokens:  copyF(r.GeneratedTokens),
			PromptEvalMS:  copyF(r.PromptMS),
			EvalMS:        copyF(r.GenerationMS),
			PromptEvalTPS: copyF(r.PromptTokensPerSecond),
			TPS:           positiveF(r.GenerationTokensPerSec),
			DurationS:     nil,
			Time:          0,
			Status:        "Done",
			GraphsReused:  nil,
			Note:          "",
		}
		if r.TaskID != nil {
			rec.TaskID = *r.TaskID
		}
		if r.FinishedAtMS != nil && *r.FinishedAtMS > 0 {
			rec.Time = *r.FinishedAtMS / 1000.0
		}
		stop := strings.ToLower(r.Stop)
		if stop == "cancel" || stop == "cancelled" || stop == "abort" || stop == "error" {
			rec.Status = "Stopped"
			if stop == "error" {
				rec.Status = "Error"
			}
			rec.Note = stop
		}
		if r.PromptMS != nil && r.GenerationMS != nil {
			totalMS := *r.PromptMS + *r.GenerationMS
			rec.TotalMS = fptr(totalMS)
			rec.DurationS = fptr(totalMS / 1000.0)
		}
		if r.PromptTokens != nil && r.GeneratedTokens != nil {
			rec.CtxAfter = fptr(*r.PromptTokens + *r.GeneratedTokens)
		}
		out = append(out, rec)
	}
	if len(out) > maxRecentLogs {
		out = out[:maxRecentLogs]
	}
	return out
}

func deriveBetelLive(model ModelInfo, raw *betelTelemetryRaw, slots []Slot, recent []RequestRecord) LiveState {
	if raw == nil {
		return errorLive(LiveState{}, "Model unavailable")
	}
	phase := strings.ToLower(raw.Server.Phase)
	if raw.Glimmer.Active && raw.Glimmer.Phase != "" {
		phase = strings.ToLower(raw.Glimmer.Phase)
	}
	queued := 0
	if raw.Server.QueuedRequests != nil && *raw.Server.QueuedRequests > 0 {
		queued = int(*raw.Server.QueuedRequests)
	}
	activeReq := raw.Server.ActiveRequests != nil && *raw.Server.ActiveRequests > 0
	if phase == "" && len(raw.Requests) > 0 {
		phase = strings.ToLower(raw.Requests[0].Phase)
		activeReq = true
	}
	state := "Idle"
	switch {
	case phase == "prefill" || phase == "reading":
		state = "Reading"
	case phase == "decode" || phase == "generating":
		state = "Generating"
	case queued > 0:
		state = "Queued"
	}
	if state == "Idle" && activeReq {
		for _, s := range slots {
			if s.IsProcessing {
				state = s.State
				break
			}
		}
	}
	phaseText := map[string]string{
		"Idle":       "Waiting for a request",
		"Reading":    "Reading prompt",
		"Generating": "Generating a reply",
		"Queued":     "Requests are queued",
		"Error":      "Model unavailable",
	}[state]
	live := LiveState{
		State:      state,
		StateRaw:   strings.ToLower(state),
		Queued:     queued,
		PhaseText:  phaseText,
		ContextMax: copyF(model.NCtx),
	}
	if live.ContextMax == nil {
		if raw.Context.CapacityTokens != nil {
			live.ContextMax = copyF(raw.Context.CapacityTokens)
		} else if raw.Model.ContextCapacityTokens != nil {
			live.ContextMax = copyF(raw.Model.ContextCapacityTokens)
		}
	}
	active := state == "Reading" || state == "Generating"
	if active {
		if raw.Context.ActiveTokens != nil {
			live.ContextUsed = copyF(raw.Context.ActiveTokens)
		} else if len(slots) > 0 && slots[0].CtxUsed != nil {
			live.ContextUsed = copyF(slots[0].CtxUsed)
		}
		if len(slots) > 0 {
			sid := slots[0].ID
			live.SlotID = &sid
			if slots[0].TaskID != nil {
				tid := *slots[0].TaskID
				live.TaskID = &tid
			}
		}
	} else if len(recent) > 0 && recent[0].CtxAfter != nil {
		live.ContextUsed = fptr(*recent[0].CtxAfter)
	}
	switch state {
	case "Reading":
		total := 0.0
		if raw.Glimmer.LastPromptTokens != nil {
			total = *raw.Glimmer.LastPromptTokens
		} else if len(slots) > 0 && slots[0].PromptTokens > 0 {
			total = float64(slots[0].PromptTokens)
		}
		if total > 0 {
			done := 0.0
			if raw.Glimmer.LastPrefillDone != nil {
				done = *raw.Glimmer.LastPrefillDone
			} else if raw.Context.ActiveTokens != nil {
				done = *raw.Context.ActiveTokens
				if raw.Glimmer.LastCachedTokens != nil {
					done -= *raw.Glimmer.LastCachedTokens
				}
			}
			if done < 0 {
				done = 0
			}
			if done > total {
				done = total
			}
			live.ProgressDone = fptr(done)
			live.ProgressTotal = fptr(total)
			live.ProgressPct = fptr(done / total * 100)
		}
		speed := positiveF(raw.Performance.RollingPromptTPS)
		if speed == nil {
			speed = positiveF(raw.Performance.InstantPromptTPS)
		}
		if speed == nil {
			speed = positiveF(raw.Glimmer.RollingPrefill)
		}
		if speed == nil {
			speed = positiveF(raw.Glimmer.LastPrefillTPS)
		}
		if speed == nil {
			speed = positiveF(raw.Glimmer.LastReqPromptTPS)
		}
		if speed == nil && len(slots) > 0 && slots[0].PromptTPS != nil {
			speed = copyF(slots[0].PromptTPS)
		}
		live.Speed = speed
		live.SpeedNote = "reading the prompt"
		if speed == nil {
			live.SpeedNote = "unavailable"
		}
	case "Generating":
		speed := positiveF(raw.Performance.RollingGenerationTPS)
		if speed == nil {
			speed = positiveF(raw.Performance.InstantGenerationTPS)
		}
		if speed == nil {
			speed = positiveF(raw.Glimmer.RollingDecodeTPS)
		}
		if speed == nil {
			speed = positiveF(raw.Glimmer.LastRoundTPS)
		}
		if speed == nil && len(slots) > 0 && slots[0].TG != nil {
			speed = copyF(slots[0].TG)
		}
		live.Speed = speed
		live.SpeedNote = "now"
		if speed == nil {
			live.SpeedNote = "unavailable"
		}
	default:
		speed := positiveF(raw.Performance.GenerationTPS)
		note := "average of the run"
		if speed == nil {
			speed = positiveF(raw.Glimmer.LastReqDecodeTPS)
			note = "last request"
		}
		if speed == nil && len(recent) > 0 && recent[0].TPS != nil {
			speed = copyF(recent[0].TPS)
			note = "last request"
		}
		live.Speed = speed
		live.SpeedNote = note
		if speed == nil {
			live.SpeedNote = "unavailable"
		}
	}
	return live
}
