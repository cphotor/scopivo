package main

import (
	"strconv"
	"strings"
)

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

type pyroclastMark struct {
	At     float64
	Tokens float64
}

type pyroclastPromptInfo struct {
	Total float64
	Had   float64
	Read  float64
	MS    float64
}

type pyroclastObserved struct {
	State           string
	Queued          int
	Prompts         map[int]pyroclastPromptInfo
	SingleGenerated *float64
	SingleSpeed     *float64
	SlotSpeeds      map[int]*float64
}

func (o pyroclastObserved) promptFor(slot int) (pyroclastPromptInfo, bool) {
	if o.Prompts == nil {
		return pyroclastPromptInfo{}, false
	}
	info, ok := o.Prompts[slot]
	return info, ok
}

const (
	pyroclastPaceWindow = 1.6
	pyroclastPaceSpan   = 0.9
	pyroclastMaxMarks   = 40
)

func pyroclastPace(k []pyroclastMark) *float64 {
	if len(k) < 2 {
		return nil
	}
	end := k[len(k)-1]
	if end.At-k[0].At < pyroclastPaceSpan {
		return nil
	}
	from := k[len(k)-2]
	for _, m := range k[:len(k)-1] {
		if end.At-m.At <= pyroclastPaceWindow {
			from = m
			break
		}
	}
	dt := end.At - from.At
	if dt <= 0 {
		return nil
	}
	delta := end.Tokens - from.Tokens
	if delta <= 0 {
		return nil
	}
	return fptr(delta / dt)
}

func pyroclastAddMark(k []pyroclastMark, at, tokens float64) []pyroclastMark {
	if len(k) > 0 && k[len(k)-1].Tokens > tokens {
		k = nil
	}
	if len(k) >= pyroclastMaxMarks {
		k = append([]pyroclastMark(nil), k[len(k)-pyroclastMaxMarks+1:]...)
	}
	return append(k, pyroclastMark{At: at, Tokens: tokens})
}

func pyroclastFrontSlot(stats *pyroclastStatsRaw) (int, bool) {
	if stats == nil || len(stats.Prompt) < 2 {
		return 0, false
	}
	if len(stats.Agents) == 0 {
		return 0, true
	}
	for _, a := range stats.Agents {
		if a.State == "reading" && a.Read != nil && a.Prompt != nil &&
			int(*a.Read) == int(stats.Prompt[0]) && int(*a.Prompt) == int(stats.Prompt[1]) {
			return a.Slot, true
		}
	}
	for _, a := range stats.Agents {
		if a.State == "reading" {
			return a.Slot, true
		}
	}
	return 0, false
}

func pyroclastTimingsKey(last *pyroclastTimingsRaw) string {
	if last == nil {
		return ""
	}
	vals := []*float64{
		last.CacheN, last.PromptN, last.PromptMS, last.PromptPerSecond,
		last.PredictedN, last.PredictedMS, last.PredictedPerSecond,
		last.DraftN, last.DraftNAccepted, last.ExpertN, last.ExpertNVram,
	}
	var b strings.Builder
	for _, v := range vals {
		if v == nil {
			b.WriteString("-")
		} else {
			b.WriteString(strconv.FormatFloat(*v, 'g', -1, 64))
		}
		b.WriteByte(';')
	}
	return b.String()
}

// pyroclastLiveState remembers /stats facts between polls so single-slot
// generation can report context fill and live decode speed even though
// /stats does not expose an agent lane for it.
type pyroclastLiveState struct {
	lastState    string
	lastTimings  string
	haveTimings  bool
	prompts      map[int]pyroclastPromptInfo
	singleBase   float64
	singleBaseOK bool
	singleMarks  []pyroclastMark
	slotMarks    map[int][]pyroclastMark
}

func (t *pyroclastLiveState) resetActive() {
	t.prompts = nil
	t.singleBase = 0
	t.singleBaseOK = false
	t.singleMarks = nil
	t.slotMarks = nil
}

func (t *pyroclastLiveState) observe(now float64, stats *pyroclastStatsRaw, status *pyroclastStatusRaw) pyroclastObserved {
	state, queued := pyroclastStatusState(status, stats)
	obs := pyroclastObserved{State: state, Queued: queued, SlotSpeeds: map[int]*float64{}}
	if stats == nil {
		t.resetActive()
		t.lastState = state
		return obs
	}
	single := len(stats.Agents) == 0
	key := pyroclastTimingsKey(stats.Last)
	if !t.haveTimings {
		t.haveTimings = true
		t.lastTimings = key
	} else if key != t.lastTimings {
		if single {
			// A request completed between polls: do not carry its prompt or
			// token baseline into the next answer.
			t.resetActive()
		} else {
			// With several slots another slot may still be writing when one
			// finishes: keep only prompt facts that still match an active slot.
			for slot, info := range t.prompts {
				keep := false
				for _, a := range stats.Agents {
					if a.Slot == slot && a.State != "idle" && a.Prompt != nil && int(*a.Prompt) == int(info.Total) {
						keep = true
						break
					}
				}
				if !keep {
					delete(t.prompts, slot)
				}
			}
		}
		t.lastTimings = key
	}
	if single && state == "Reading" && t.lastState != "Reading" {
		// A new single-slot prompt starts: drop any previous prompt/answer.
		t.resetActive()
	}
	if !single {
		// A multi-slot agent keeps prompt facts only while that same prompt
		// is active; idle slots and new prompts must not reuse old cache stats.
		for slot, info := range t.prompts {
			keep := false
			for _, a := range stats.Agents {
				if a.Slot == slot && a.State != "idle" && a.Prompt != nil && int(*a.Prompt) == int(info.Total) {
					keep = true
					break
				}
			}
			if !keep {
				delete(t.prompts, slot)
			}
		}
	}
	if len(stats.Prompt) >= 4 {
		if slot, ok := pyroclastFrontSlot(stats); ok {
			if t.prompts == nil {
				t.prompts = map[int]pyroclastPromptInfo{}
			}
			t.prompts[slot] = pyroclastPromptInfo{
				Total: stats.Prompt[1],
				Had:   stats.Prompt[2],
				Read:  stats.Prompt[0],
				MS:    stats.Prompt[3],
			}
		}
	}
	switch state {
	case "Reading":
		if single {
			t.singleMarks = nil
			if t.lastState != "Reading" {
				t.singleBaseOK = false
			}
			if stats.TokensTotal != nil {
				t.singleBase = *stats.TokensTotal
				t.singleBaseOK = true
			}
		} else {
			t.slotMarks = nil
		}
	case "Generating":
		if single {
			if t.lastState != "Generating" {
				t.singleMarks = nil
			}
			if stats.TokensTotal != nil {
				total := *stats.TokensTotal
				if t.singleBaseOK && total >= t.singleBase {
					obs.SingleGenerated = fptr(total - t.singleBase)
				}
				t.singleMarks = pyroclastAddMark(t.singleMarks, now, total)
				obs.SingleSpeed = pyroclastPace(t.singleMarks)
			}
		} else {
			if t.slotMarks == nil {
				t.slotMarks = map[int][]pyroclastMark{}
			}
			for _, a := range stats.Agents {
				if a.State == "writing" && a.Written != nil {
					k := pyroclastAddMark(t.slotMarks[a.Slot], now, *a.Written)
					t.slotMarks[a.Slot] = k
					if speed := pyroclastPace(k); speed != nil {
						obs.SlotSpeeds[a.Slot] = speed
					}
				} else {
					delete(t.slotMarks, a.Slot)
				}
			}
		}
	default:
		t.resetActive()
	}
	obs.Prompts = t.prompts
	t.lastState = state
	return obs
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

func pyroclastSlots(model ModelInfo, stats *pyroclastStatsRaw, status *pyroclastStatusRaw, obs pyroclastObserved) []Slot {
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
			if info, ok := obs.promptFor(a.Slot); ok && a.Prompt != nil && int(*a.Prompt) == int(info.Total) {
				s.Cache = int(info.Had)
				freshTotal := int(info.Total - info.Had)
				if freshTotal < 0 {
					freshTotal = 0
				}
				if a.Read != nil {
					readNow := int(*a.Read) - int(info.Had)
					if readNow < 0 {
						readNow = 0
					}
					if readNow > freshTotal {
						readNow = freshTotal
					}
					s.Processed = readNow
					if s.State == "Reading" && freshTotal > 0 {
						s.PromptProgress = fptr(float64(readNow) / float64(freshTotal))
					}
					if s.State == "Reading" && info.MS > 0 && readNow > 0 {
						s.PromptTPS = fptr(float64(readNow) / (info.MS / 1000.0))
					}
				}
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
			if speed := obs.SlotSpeeds[a.Slot]; speed != nil {
				s.TG = copyF(speed)
			}
			out = append(out, s)
		}
		return out
	}

	// Pyroclast omits the agents array when only one slot is configured.
	// Fill a single slot from /status and the front-lane prompt tuple, keeping
	// the last prompt and token baseline across the reading-to-writing switch.
	s := Slot{ID: 0, NCtx: nctx, State: "Idle"}
	if obs.State == "Reading" || obs.State == "Generating" {
		s.IsProcessing = true
		s.State = obs.State
	}
	generating := s.IsProcessing && s.State == "Generating"
	if info, ok := obs.promptFor(0); ok && (s.IsProcessing || generating) {
		s.PromptTokens = int(info.Total)
		s.Cache = int(info.Had)
		fresh := int(info.Total - info.Had)
		if fresh < 0 {
			fresh = 0
		}
		if generating {
			s.Processed = fresh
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
			if s.State == "Reading" && len(stats.Prompt) >= 4 && stats.Prompt[3] > 0 && fresh > 0 {
				s.PromptTPS = fptr(float64(fresh) / (stats.Prompt[3] / 1000.0))
			}
		}
	}
	if generating {
		if gen := obs.SingleGenerated; gen != nil {
			s.Decoded = int(*gen)
			if info, ok := obs.promptFor(0); ok && info.Total > 0 {
				used := info.Total + *gen
				s.CtxUsed = fptr(used)
				if nctx > 0 {
					s.CtxPct = fptr(used / float64(nctx) * 100)
				}
			}
		}
		if speed := obs.SingleSpeed; speed != nil {
			s.TG = copyF(speed)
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
	case stats != nil && stats.Decoding != nil && *stats.Decoding > 0:
		return "Generating", queued
	case stats != nil && len(stats.Prompt) >= 2:
		return "Reading", queued
	case phase == "decode" || phase == "generating":
		return "Generating", queued
	case phase == "prefill" || phase == "reading":
		return "Reading", queued
	case busy:
		return "Reading", queued
	default:
		return "Idle", queued
	}
}

func derivePyroclastLive(model ModelInfo, stats *pyroclastStatsRaw, status *pyroclastStatusRaw, slots []Slot, recent []RequestRecord, metrics Metrics, obs pyroclastObserved) LiveState {
	if stats == nil && status == nil {
		return errorLive(LiveState{}, "Model unavailable")
	}
	state, queued := obs.State, obs.Queued
	if state == "" {
		state, queued = pyroclastStatusState(status, stats)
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
		if state == "Generating" && stats != nil && len(stats.Agents) == 0 && live.ContextUsed == nil {
			if gen := obs.SingleGenerated; gen != nil {
				if info, ok := obs.promptFor(0); ok && info.Total > 0 {
					live.ContextUsed = fptr(info.Total + *gen)
				}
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
			live.SpeedNote = "unavailable"
		}
	case "Generating":
		var speed *float64
		if stats != nil && len(stats.Agents) > 0 {
			if haveAgent {
				speed = copyF(obs.SlotSpeeds[agent.Slot])
			}
		} else {
			speed = copyF(obs.SingleSpeed)
		}
		if speed != nil {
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
