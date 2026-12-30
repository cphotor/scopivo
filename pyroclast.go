package main

import "strings"

// Pyroclast HTTP JSON shapes (/stats, /status). Only fields used by the
// Overview are decoded; absent fields stay nil so the UI shows "--".
type pyroclastStatsRaw struct {
	Active      *float64             `json:"active"`
	Decoding    *float64             `json:"decoding"`
	Slots       *float64             `json:"slots"`
	Queued      *float64             `json:"queued"`
	Agents      []pyroclastAgentRaw  `json:"agents"`
	Prompt      []float64            `json:"prompt"`
	TokensTotal *float64             `json:"tokens_total"`
	Read        []float64            `json:"read"`
	Last        *pyroclastTimingsRaw `json:"last"`
	Now         *float64             `json:"now"`
}

type pyroclastAgentRaw struct {
	Slot    int      `json:"slot"`
	State   string   `json:"state"` // idle | reading | writing | waiting
	Prompt  *float64 `json:"prompt"`
	Read    *float64 `json:"read"`
	Written *float64 `json:"written"`
}

// pyroclastTimingsRaw is the /stats "last" object (timings of the most
// recently completed request).
type pyroclastTimingsRaw struct {
	CacheN             *float64 `json:"cache_n"`
	PromptN            *float64 `json:"prompt_n"`
	PromptMS           *float64 `json:"prompt_ms"`
	PromptPerSecond    *float64 `json:"prompt_per_second"`
	PredictedN         *float64 `json:"predicted_n"`
	PredictedMS        *float64 `json:"predicted_ms"`
	PredictedPerSecond *float64 `json:"predicted_per_second"`
	DraftN             *float64 `json:"draft_n"`
	DraftNAccepted     *float64 `json:"draft_n_accepted"`
	ExpertN            *float64 `json:"expert_n"`
	ExpertNVram        *float64 `json:"expert_n_vram"`
}

type pyroclastStatusRaw struct {
	Busy         *bool    `json:"busy"`
	Queued       *float64 `json:"queued"`
	Running      *float64 `json:"running"`
	Slots        *float64 `json:"slots"`
	Phase        string   `json:"phase"` // idle | prefill | decode
	PromptTokens *float64 `json:"prompt_tokens"`
	Generated    *float64 `json:"generated"`
	Model        string   `json:"model"`
}

func pyroclastRecent(raw *pyroclastStatsRaw) []RequestRecord {
	if raw == nil || raw.Last == nil {
		return nil
	}
	last := raw.Last
	rec := RequestRecord{}
	if last.PromptN != nil || last.CacheN != nil {
		total := 0.0
		if last.CacheN != nil {
			total += *last.CacheN
		}
		if last.PromptN != nil {
			total += *last.PromptN
		}
		rec.PromptTokens = fptr(total)
	}
	rec.ReusedTokens = copyF(last.CacheN)
	rec.OutputTokens = copyF(last.PredictedN)
	rec.PromptEvalMS = copyF(last.PromptMS)
	rec.PromptEvalTPS = copyF(last.PromptPerSecond)
	rec.EvalMS = copyF(last.PredictedMS)
	rec.TPS = copyF(last.PredictedPerSecond)
	if last.PromptMS != nil && last.PredictedMS != nil {
		totalMS := *last.PromptMS + *last.PredictedMS
		rec.TotalMS = fptr(totalMS)
		rec.DurationS = fptr(totalMS / 1000.0)
	}
	if last.CacheN != nil && last.PromptN != nil && last.PredictedN != nil {
		rec.CtxAfter = fptr(*last.CacheN + *last.PromptN + *last.PredictedN)
	}
	return []RequestRecord{rec}
}

func pyroclastModelInfo(props *propsResponse, health healthResponse, stats *pyroclastStatsRaw, status *pyroclastStatusRaw, args []string) ModelInfo {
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
		if props.DefaultGenerationSettings.NCtx != nil && *props.DefaultGenerationSettings.NCtx > 0 {
			model.NCtx = copyF(props.DefaultGenerationSettings.NCtx)
		}
		if props.TotalSlots != nil && *props.TotalSlots > 0 {
			model.TotalSlots = copyF(props.TotalSlots)
		}
	}
	if model.Alias == "" {
		model.Alias = health.Model
	}
	if model.Alias == "" && status != nil {
		model.Alias = status.Model
	}
	if model.Build == "" && health.Version != "" {
		model.Build = "Pyroclast " + health.Version
	}
	if model.NCtx == nil && health.MaxCtx != nil && *health.MaxCtx > 0 {
		model.NCtx = copyF(health.MaxCtx)
	}
	if model.TotalSlots == nil {
		if status != nil && status.Slots != nil && *status.Slots > 0 {
			model.TotalSlots = copyF(status.Slots)
		} else if stats != nil && stats.Slots != nil && *stats.Slots > 0 {
			model.TotalSlots = copyF(stats.Slots)
		}
	}
	if health.TotalExperts != nil && *health.TotalExperts > 0 {
		model.Experts = copyF(health.TotalExperts)
		if health.VramExperts != nil {
			model.ExpertSlots = copyF(health.VramExperts)
		}
	}
	return model
}

func pyroclastSlots(model ModelInfo, stats *pyroclastStatsRaw, status *pyroclastStatusRaw) []Slot {
	nctx := 0
	if model.NCtx != nil && *model.NCtx > 0 {
		nctx = int(*model.NCtx)
	}
	if stats != nil && len(stats.Agents) > 0 {
		out := make([]Slot, 0, len(stats.Agents))
		for _, a := range stats.Agents {
			s := Slot{ID: a.Slot, NCtx: nctx}
			switch a.State {
			case "reading":
				s.IsProcessing = true
				s.State = "Reading"
			case "writing":
				s.IsProcessing = true
				s.State = "Generating"
			case "waiting":
				s.IsProcessing = true
				if a.Written != nil && *a.Written > 0 {
					s.State = "Generating"
				} else {
					s.State = "Reading"
				}
			default:
				s.State = "Idle"
			}
			if a.Prompt != nil {
				s.PromptTokens = int(*a.Prompt)
			}
			if a.Read != nil {
				// Agent read counts every prompt token known so far, cached or fresh.
				s.Processed = int(*a.Read)
			}
			if a.Written != nil {
				s.Decoded = int(*a.Written)
			}
			if s.IsProcessing && a.Prompt != nil && a.Written != nil {
				used := *a.Prompt + *a.Written
				if used > 0 {
					s.CtxUsed = fptr(used)
					if nctx > 0 {
						s.CtxPct = fptr(used / float64(nctx) * 100)
					}
				}
			}
			out = append(out, s)
		}
		return out
	}

	// Pyroclast omits the agents array when only one slot is configured.
	// Fill a single slot from /status and the front-lane prompt tuple.
	s := Slot{ID: 0, NCtx: nctx, State: "Idle"}
	busy := false
	phase := ""
	if status != nil {
		if status.Busy != nil {
			busy = *status.Busy
		}
		phase = strings.ToLower(status.Phase)
	}
	if stats != nil && stats.Active != nil && *stats.Active > 0 {
		busy = true
	}
	running := -1
	if status != nil && status.Running != nil {
		running = int(*status.Running)
	}
	if running < 0 && stats != nil && stats.Active != nil {
		active := int(*stats.Active)
		queued := 0
		if stats.Queued != nil {
			queued = int(*stats.Queued)
		}
		running = active - queued
		if running < 0 {
			running = 0
		}
	}
	if busy && running != 0 {
		switch phase {
		case "decode", "generating":
			s.IsProcessing = true
			s.State = "Generating"
		case "prefill", "reading":
			s.IsProcessing = true
			s.State = "Reading"
		default:
			if stats != nil && stats.Decoding != nil && *stats.Decoding > 0 {
				s.IsProcessing = true
				s.State = "Generating"
			} else if stats != nil && len(stats.Prompt) >= 2 {
				s.IsProcessing = true
				s.State = "Reading"
			} else {
				s.IsProcessing = true
				s.State = "Reading"
			}
		}
	}
	if stats != nil && len(stats.Prompt) >= 2 {
		read := int(stats.Prompt[0])
		total := int(stats.Prompt[1])
		had := 0
		if len(stats.Prompt) >= 3 {
			had = int(stats.Prompt[2])
		}
		s.PromptTokens = total
		s.Cache = had
		fresh := read - had
		if fresh < 0 {
			fresh = 0
		}
		s.Processed = fresh
		if total > had {
			totalFresh := total - had
			if fresh > totalFresh {
				fresh = totalFresh
			}
			s.PromptProgress = fptr(float64(fresh) / float64(totalFresh))
		}
	}
	if s.IsProcessing && s.State == "Reading" && s.PromptTokens > 0 {
		used := float64(s.PromptTokens)
		s.CtxUsed = fptr(used)
		if nctx > 0 {
			s.CtxPct = fptr(used / float64(nctx) * 100)
		}
	}
	return []Slot{s}
}

func pyroclastPickAgent(stats *pyroclastStatsRaw, want string) (pyroclastAgentRaw, bool) {
	if stats == nil || len(stats.Agents) == 0 {
		return pyroclastAgentRaw{}, false
	}
	if want == "reading" && len(stats.Prompt) >= 2 {
		for _, a := range stats.Agents {
			if a.State == "reading" && a.Read != nil && a.Prompt != nil &&
				int(*a.Read) == int(stats.Prompt[0]) && int(*a.Prompt) == int(stats.Prompt[1]) {
				return a, true
			}
		}
	}
	for _, a := range stats.Agents {
		if a.State == want {
			return a, true
		}
	}
	for _, a := range stats.Agents {
		if a.State != "waiting" {
			continue
		}
		if want == "writing" && a.Written != nil && *a.Written > 0 {
			return a, true
		}
		if want == "reading" && (a.Written == nil || *a.Written == 0) {
			return a, true
		}
	}
	return pyroclastAgentRaw{}, false
}

func pyroclastStatusState(status *pyroclastStatusRaw, stats *pyroclastStatsRaw) (string, int) {
	queued := 0
	running := 0
	busy := false
	phase := ""
	haveStatus := status != nil
	if status != nil {
		if status.Queued != nil && *status.Queued > 0 {
			queued = int(*status.Queued)
		}
		if status.Running != nil {
			running = int(*status.Running)
		}
		if status.Busy != nil {
			busy = *status.Busy
		}
		phase = strings.ToLower(status.Phase)
	}
	if stats != nil && queued == 0 && stats.Queued != nil && *stats.Queued > 0 {
		queued = int(*stats.Queued)
	}
	if stats != nil && stats.Active != nil {
		active := int(*stats.Active)
		q := 0
		if stats.Queued != nil {
			q = int(*stats.Queued)
		}
		if !haveStatus || status.Running == nil {
			running = active - q
			if running < 0 {
				running = 0
			}
		}
		if active > 0 {
			busy = true
		}
	}
	if haveStatus && status.Busy == nil && stats != nil && stats.Active != nil {
		busy = *stats.Active > 0
	}
	switch {
	case !busy && queued == 0:
		return "Idle", queued
	case running == 0 && queued > 0:
		return "Queued", queued
	case phase == "prefill" || phase == "reading":
		return "Reading", queued
	case phase == "decode" || phase == "generating":
		return "Generating", queued
	case stats != nil && stats.Decoding != nil && *stats.Decoding > 0:
		return "Generating", queued
	case stats != nil && len(stats.Prompt) >= 2:
		return "Reading", queued
	case busy:
		return "Reading", queued
	default:
		return "Idle", queued
	}
}

func derivePyroclastLive(model ModelInfo, stats *pyroclastStatsRaw, status *pyroclastStatusRaw, slots []Slot, recent []RequestRecord, metrics Metrics, intervalDecode, intervalPrompt *float64) LiveState {
	if stats == nil && status == nil {
		return errorLive(LiveState{}, "Model unavailable")
	}
	state, queued := pyroclastStatusState(status, stats)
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
	active := state == "Reading" || state == "Generating"
	var agent pyroclastAgentRaw
	haveAgent := false
	if active && stats != nil && len(stats.Agents) > 0 {
		want := "reading"
		if state == "Generating" {
			want = "writing"
		}
		agent, haveAgent = pyroclastPickAgent(stats, want)
	}
	if active {
		if haveAgent {
			sid := agent.Slot
			live.SlotID = &sid
		} else if len(slots) > 0 {
			sid := slots[0].ID
			live.SlotID = &sid
		} else {
			sid := 0
			live.SlotID = &sid
		}
		if haveAgent && agent.Prompt != nil && agent.Written != nil {
			used := *agent.Prompt + *agent.Written
			if used > 0 {
				live.ContextUsed = fptr(used)
			}
		}
	}

	switch state {
	case "Reading":
		if stats != nil && len(stats.Prompt) >= 4 {
			read, total, had, ms := stats.Prompt[0], stats.Prompt[1], stats.Prompt[2], stats.Prompt[3]
			done := read - had
			if done < 0 {
				done = 0
			}
			freshTotal := total - had
			if freshTotal > 0 {
				if done > freshTotal {
					done = freshTotal
				}
				live.ProgressDone = fptr(done)
				live.ProgressTotal = fptr(freshTotal)
				live.ProgressPct = fptr(done / freshTotal * 100)
			}
			if live.ContextUsed == nil && total > 0 {
				live.ContextUsed = fptr(total)
			}
			if done > 0 && ms > 0 {
				live.Speed = fptr(done / (ms / 1000.0))
				live.SpeedNote = "reading the prompt"
			}
		}
		if live.Speed == nil {
			if speed := positiveF(intervalPrompt); speed != nil {
				live.Speed = speed
				live.SpeedNote = "reading the prompt"
			}
		}
		if live.Speed == nil {
			live.SpeedNote = "unavailable"
		}
	case "Generating":
		if speed := positiveF(intervalDecode); speed != nil {
			live.Speed = speed
			live.SpeedNote = "now"
		} else {
			live.SpeedNote = "unavailable"
		}
	default:
		if len(recent) > 0 && recent[0].CtxAfter != nil {
			live.ContextUsed = copyF(recent[0].CtxAfter)
		}
		note := "average of the run"
		if metrics.Available {
			if v, ok := metrics.Values["llamacpp:tokens_predicted_total"]; ok {
				if sec, ok := metrics.Values["llamacpp:tokens_predicted_seconds_total"]; ok && sec > 0 && v > 0 {
					live.Speed = fptr(v / sec)
				}
			}
		}
		if live.Speed == nil && len(recent) > 0 && recent[0].TPS != nil {
			live.Speed = copyF(recent[0].TPS)
			note = "last request"
		}
		live.SpeedNote = note
		if live.Speed == nil {
			live.SpeedNote = "unavailable"
		}
	}
	return live
}
