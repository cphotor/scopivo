package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Strata HTTP /metrics JSON shape (Control 0.1.96). Only the fields the
// Overview needs are decoded; absent fields stay nil so the UI shows "--".
type strataMetricsRaw struct {
	Engine struct {
		Model          string          `json:"model"`
		MaxContext     *float64        `json:"max_context"`
		Version        json.RawMessage `json:"version"`
		Experts        *float64        `json:"experts"`
		ExpertSlots    *float64        `json:"expert_slots"`
		ExpertCacheMiB *float64        `json:"expert_cache_mib"`
		Error          json.RawMessage `json:"error"`
	} `json:"engine"`
	Live struct {
		State           string          `json:"state"`
		Queued          *float64        `json:"queued"`
		PromptTokens    *float64        `json:"prompt_tokens"`
		PromptRead      *float64        `json:"prompt_read"`
		PromptTotal     *float64        `json:"prompt_total"`
		Generated       *float64        `json:"generated"`
		MaxTokens       *float64        `json:"max_tokens"`
		TokS            *float64        `json:"tok_s"`
		PrefillTokSMean *float64        `json:"prefill_tok_s_mean"`
		Running         *float64        `json:"running"`
		Waiting         *float64        `json:"waiting"`
		Slots           []strataSlotRaw `json:"slots"`
	} `json:"live"`
	Requests []strataRequestRaw `json:"requests"`
	Totals   struct {
		PromptTokens *float64 `json:"prompt_tokens"`
		Reused       *float64 `json:"reused"`
		OutputTokens *float64 `json:"output_tokens"`
		PromptMS     *float64 `json:"prompt_ms"`
		DecodeMS     *float64 `json:"decode_ms"`
		Requests     *float64 `json:"requests"`
	} `json:"totals"`
	Time *float64 `json:"time"`
}

type strataSlotRaw struct {
	Slot         int      `json:"slot"`
	State        string   `json:"state"`
	PromptTokens *float64 `json:"prompt_tokens"`
	Generated    *float64 `json:"generated"`
	TokS         *float64 `json:"tok_s"`
}

type strataRequestRaw struct {
	ID           string          `json:"id"`
	Time         *float64        `json:"time"`
	DurationS    *float64        `json:"duration_s"`
	Finish       string          `json:"finish"`
	FinishReason string          `json:"finish_reason"`
	Error        json.RawMessage `json:"error"`
	PromptTokens *float64        `json:"prompt_tokens"`
	Reused       *float64        `json:"reused"`
	OutputTokens *float64        `json:"output_tokens"`
	PromptMS     *float64        `json:"prompt_ms"`
	DecodeMS     *float64        `json:"decode_ms"`
	DecodeTokS   *float64        `json:"decode_tok_s"`
}

func rawTruthy(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", "false", "0", `""`:
		return false
	}
	return true
}

func rawString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return str
	}
	return strings.Trim(s, `"`)
}

// parseStrataMetrics converts Strata's JSON /metrics into the counters the
// shared rate calculations use, and returns the raw payload for live/requests.
func parseStrataMetrics(body []byte) (*strataMetricsRaw, Metrics, error) {
	var raw strataMetricsRaw
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, Metrics{}, err
	}
	m := Metrics{Available: true, Values: map[string]float64{}, Help: map[string]string{}}
	t := raw.Totals
	if t.PromptTokens != nil {
		reused := 0.0
		if t.Reused != nil {
			reused = *t.Reused
		}
		read := *t.PromptTokens - reused
		if read < 0 {
			read = 0
		}
		m.Values["llamacpp:prompt_tokens_total"] = read
		m.Values["llamacpp:prompt_tokens_cached_total"] = reused
	}
	if t.PromptMS != nil {
		m.Values["llamacpp:prompt_seconds_total"] = *t.PromptMS / 1000.0
	}
	if t.OutputTokens != nil {
		m.Values["llamacpp:tokens_predicted_total"] = *t.OutputTokens
	}
	if t.DecodeMS != nil {
		m.Values["llamacpp:tokens_predicted_seconds_total"] = *t.DecodeMS / 1000.0
	}
	processing := 0.0
	if raw.Live.Running != nil {
		processing = *raw.Live.Running
	} else if raw.Live.State == "reading" || raw.Live.State == "generating" {
		processing = 1
	}
	m.Values["llamacpp:requests_processing"] = processing
	deferred := 0.0
	if raw.Live.Queued != nil {
		deferred = *raw.Live.Queued
	}
	m.Values["llamacpp:requests_deferred"] = deferred
	if t.Requests != nil {
		m.Values["strata:requests_total"] = *t.Requests
	}
	return &raw, m, nil
}

func strataRequestSpeed(r strataRequestRaw) *float64 {
	if r.DecodeTokS != nil {
		return copyF(r.DecodeTokS)
	}
	if r.OutputTokens != nil && r.DecodeMS != nil && *r.OutputTokens >= 2 && *r.DecodeMS > 0 {
		return fptr(*r.OutputTokens / (*r.DecodeMS / 1000.0))
	}
	return nil
}

func strataRecent(raw *strataMetricsRaw) []RequestRecord {
	if raw == nil {
		return nil
	}
	out := make([]RequestRecord, 0, len(raw.Requests))
	for _, r := range raw.Requests {
		rec := RequestRecord{Time: 0}
		if r.Time != nil {
			rec.Time = *r.Time
		}
		rec.DurationS = copyF(r.DurationS)
		finish := r.FinishReason
		if finish == "" {
			finish = r.Finish
		}
		switch {
		case rawTruthy(r.Error):
			rec.Status = "Error"
			if msg := rawString(r.Error); msg != "" {
				rec.Note = msg
			}
		case finish == "cancelled" || finish == "error" || finish == "abort":
			rec.Status = "Stopped"
			rec.Note = finish
		default:
			rec.Status = "Done"
		}
		rec.PromptTokens = copyF(r.PromptTokens)
		rec.ReusedTokens = copyF(r.Reused)
		rec.OutputTokens = copyF(r.OutputTokens)
		rec.PromptEvalMS = copyF(r.PromptMS)
		rec.EvalMS = copyF(r.DecodeMS)
		if r.DurationS != nil {
			rec.TotalMS = fptr(*r.DurationS * 1000.0)
		} else if r.PromptMS != nil && r.DecodeMS != nil {
			rec.TotalMS = fptr(*r.PromptMS + *r.DecodeMS)
		}
		rec.TPS = strataRequestSpeed(r)
		if r.PromptTokens != nil && r.OutputTokens != nil {
			rec.CtxAfter = fptr(*r.PromptTokens + *r.OutputTokens)
		}
		out = append(out, rec)
	}
	if len(out) > maxRecentLogs {
		out = out[:maxRecentLogs]
	}
	return out
}

func strataModelInfo(props *propsResponse, health healthResponse, raw *strataMetricsRaw, slots []slotRaw, args []string) ModelInfo {
	model := ModelInfo{
		Loaded: true,
		Args:   append([]string(nil), args...),
	}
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
	if model.Alias == "" {
		model.Alias = health.Model
	}
	if raw != nil {
		if model.Alias == "" {
			model.Alias = raw.Engine.Model
		}
		if model.Build == "" {
			if v := rawString(raw.Engine.Version); v != "" {
				model.Build = "Strata " + v
			}
		}
		model.Experts = copyF(raw.Engine.Experts)
		model.ExpertSlots = copyF(raw.Engine.ExpertSlots)
		model.ExpertCacheMiB = copyF(raw.Engine.ExpertCacheMiB)
		if model.NCtx == nil {
			model.NCtx = copyF(raw.Engine.MaxContext)
		}
	}
	if model.NCtx == nil {
		model.NCtx = copyF(health.MaxContext)
	}
	if model.NCtx == nil && len(slots) > 0 && slots[0].NCtx > 0 {
		model.NCtx = fptr(float64(slots[0].NCtx))
	}
	if model.TotalSlots == nil && len(slots) > 0 {
		model.TotalSlots = fptr(float64(len(slots)))
	}
	return model
}

func deriveStrataLive(model ModelInfo, raw *strataMetricsRaw, slots []Slot, recent []RequestRecord) LiveState {
	if raw == nil {
		active := -1
		for i := range slots {
			if slots[i].IsProcessing {
				active = i
				break
			}
		}
		state := "Idle"
		if active >= 0 {
			state = slots[active].State
			if state == "" || state == "Idle" {
				state = "Reading"
			}
		}
		phase := map[string]string{
			"Idle":       "Waiting for a request",
			"Reading":    "Reading prompt",
			"Generating": "Generating a reply",
			"Queued":     "Requests are queued",
			"Error":      "Model unavailable",
		}[state]
		live := LiveState{State: state, StateRaw: strings.ToLower(state), PhaseText: phase}
		if active >= 0 {
			sid := slots[active].ID
			live.SlotID = &sid
			if ctxMax := model.NCtx; ctxMax != nil {
				live.ContextMax = copyF(ctxMax)
			}
			if slots[active].PromptTokens > 0 {
				live.ContextUsed = fptr(float64(slots[active].PromptTokens))
			}
		} else {
			live.ContextMax = copyF(model.NCtx)
			if len(recent) > 0 && recent[0].CtxAfter != nil {
				live.ContextUsed = fptr(*recent[0].CtxAfter)
			}
		}
		if len(recent) > 0 && recent[0].TPS != nil {
			live.Speed = copyF(recent[0].TPS)
			live.SpeedNote = "last request"
		} else {
			live.SpeedNote = "unavailable"
		}
		return live
	}

	stateRaw := strings.ToLower(raw.Live.State)
	if stateRaw == "" {
		stateRaw = "idle"
	}
	queued := 0
	if raw.Live.Queued != nil && *raw.Live.Queued > 0 {
		queued = int(*raw.Live.Queued)
	}
	state := "Idle"
	switch {
	case stateRaw == "error" || rawTruthy(raw.Engine.Error):
		state = "Error"
	case stateRaw == "reading":
		state = "Reading"
	case stateRaw == "generating":
		state = "Generating"
	case queued > 0:
		state = "Queued"
	}
	phase := map[string]string{
		"Idle":       "Waiting for a request",
		"Reading":    "Reading prompt",
		"Generating": "Generating a reply",
		"Queued":     "Requests are queued",
		"Error":      "Model unavailable",
	}[state]
	live := LiveState{
		State:      state,
		StateRaw:   stateRaw,
		Queued:     queued,
		PhaseText:  phase,
		ContextMax: copyF(model.NCtx),
	}
	active := state == "Reading" || state == "Generating"
	if state == "Reading" && raw.Live.PromptTotal != nil && *raw.Live.PromptTotal > 0 {
		done := 0.0
		if raw.Live.PromptRead != nil {
			done = *raw.Live.PromptRead
		}
		live.ProgressDone = fptr(done)
		live.ProgressTotal = copyF(raw.Live.PromptTotal)
		live.ProgressPct = fptr(done / *raw.Live.PromptTotal * 100.0)
	} else if state == "Generating" && raw.Live.MaxTokens != nil && *raw.Live.MaxTokens > 0 {
		done := 0.0
		if raw.Live.Generated != nil {
			done = *raw.Live.Generated
		}
		live.ProgressDone = fptr(done)
		live.ProgressTotal = copyF(raw.Live.MaxTokens)
		live.ProgressPct = fptr(done / *raw.Live.MaxTokens * 100.0)
	}
	if active && raw.Live.PromptTokens != nil && raw.Live.Generated != nil {
		live.ContextUsed = fptr(*raw.Live.PromptTokens + *raw.Live.Generated)
	} else if len(recent) > 0 && recent[0].CtxAfter != nil {
		live.ContextUsed = fptr(*recent[0].CtxAfter)
	}
	switch {
	case state == "Generating" && raw.Live.TokS != nil:
		live.Speed = copyF(raw.Live.TokS)
		live.SpeedNote = "now"
	case state == "Reading" && raw.Live.PrefillTokSMean != nil:
		live.Speed = copyF(raw.Live.PrefillTokSMean)
		live.SpeedNote = "reading the prompt"
	default:
		var speed *float64
		if t := raw.Totals; t.OutputTokens != nil && t.DecodeMS != nil && *t.OutputTokens >= 2 && *t.DecodeMS > 0 {
			speed = fptr(*t.OutputTokens / (*t.DecodeMS / 1000.0))
		}
		if speed != nil {
			live.Speed = speed
			live.SpeedNote = "average of the run"
		} else if len(recent) > 0 && recent[0].TPS != nil {
			live.Speed = copyF(recent[0].TPS)
			live.SpeedNote = "last request"
		} else {
			live.SpeedNote = "unavailable"
		}
	}
	if active {
		slotID := 0
		for _, s := range raw.Live.Slots {
			if s.State == "reading" || s.State == "generating" {
				slotID = s.Slot
				break
			}
		}
		live.SlotID = &slotID
	}
	return live
}

func strataExpertValue(model ModelInfo, ascii bool) (string, *float64) {
	if model.ExpertSlots == nil {
		return "--", nil
	}
	sep := " · "
	if ascii {
		sep = " - "
	}
	val := fmtComma(model.ExpertSlots, 0)
	if model.ExpertCacheMiB != nil {
		val += sep + fmt.Sprintf("%.1f GB", *model.ExpertCacheMiB/1024.0)
	}
	var frac *float64
	if model.Experts != nil && *model.Experts > 0 {
		f := *model.ExpertSlots / *model.Experts
		frac = &f
	}
	return val, frac
}
