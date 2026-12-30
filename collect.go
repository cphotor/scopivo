package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Source is the collector contract; additional engines can map into Snapshot later.
type Source interface {
	Name() string
	Poll(ctx context.Context) (Snapshot, error)
}

const (
	engineLlama      = "llamacpp"
	engineStrata     = "strata"
	engineBetelgeuse = "betelgeuse"
	enginePyroclast  = "pyroclast"
)

type Config struct {
	URL      string
	LogPath  string
	Interval time.Duration
}

type Collector struct {
	cfg         Config
	client      *http.Client
	hw          hardwareSource
	now         func() float64
	metricsInt  MetricsInterval
	history     map[string][]*float64
	logw        *LogWatcher
	pyroLive    pyroclastLiveState
	logPath     string
	seenPid     int
	procPid     int
	lastCmdline []string
	lastSnap    *Snapshot
	lastSuccess float64
	engine      string
	modelKey    string
}

type healthResponse struct {
	Status       string   `json:"status"`
	Loaded       *bool    `json:"loaded"`
	Model        string   `json:"model"`
	Service      string   `json:"service"`
	Family       string   `json:"family"`
	MaxContext   *float64 `json:"max_context"`
	Engine       string   `json:"engine"`
	Version      string   `json:"version"`
	MaxCtx       *float64 `json:"max_ctx"`
	VramExperts  *float64 `json:"vram_experts"`
	TotalExperts *float64 `json:"total_experts"`
}

type propsResponse struct {
	DefaultGenerationSettings struct {
		Params map[string]any `json:"params"`
		NCtx   *float64       `json:"n_ctx"`
	} `json:"default_generation_settings"`
	TotalSlots *float64        `json:"total_slots"`
	ModelAlias string          `json:"model_alias"`
	ModelFtype string          `json:"model_ftype"`
	ModelPath  string          `json:"model_path"`
	BuildInfo  string          `json:"build_info"`
	Modalities map[string]bool `json:"modalities"`
}

type slotRaw struct {
	ID                     int            `json:"id"`
	IsProcessing           bool           `json:"is_processing"`
	IDTask                 *int           `json:"id_task"`
	NCtx                   int            `json:"n_ctx"`
	NPromptTokens          int            `json:"n_prompt_tokens"`
	NPromptTokensProcessed int            `json:"n_prompt_tokens_processed"`
	NPromptTokensCache     int            `json:"n_prompt_tokens_cache"`
	Params                 map[string]any `json:"params"`
	NextToken              []struct {
		HasNextToken bool `json:"has_next_token"`
		NRemain      int  `json:"n_remain"`
		NDecoded     int  `json:"n_decoded"`
	} `json:"next_token"`
}

type fetchResult struct {
	engine         string
	health         healthResponse
	healthReach    bool
	healthOK       bool
	props          *propsResponse
	propsErr       error
	slots          []slotRaw
	slotsOK        bool
	metrics        Metrics
	metricsPresent bool
	strata         *strataMetricsRaw
	betel          *betelTelemetryRaw
	pyroStats      *pyroclastStatsRaw
	pyroStatus     *pyroclastStatusRaw
	err            error
}

func NewCollector(cfg Config) *Collector {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if cfg.Interval <= 0 {
		cfg.Interval = time.Second
	}
	tr := &http.Transport{
		Proxy:               nil, // direct to the local engine, never via env proxies
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	}
	return &Collector{
		cfg: cfg,
		client: &http.Client{
			Timeout:   1200 * time.Millisecond,
			Transport: tr,
		},
		hw:      newHardwareSampler(),
		now:     func() float64 { return float64(time.Now().UnixNano()) / 1e9 },
		history: map[string][]*float64{},
	}
}

func (c *Collector) Name() string {
	if c.engine != "" {
		return c.engine
	}
	return engineLlama
}

func detectEngine(health healthResponse, parsed bool, prev string) string {
	if parsed && health.Engine == "pyroclast" {
		return enginePyroclast
	}
	if parsed && (health.Service == "strata" || health.Loaded != nil || health.Family != "" || health.MaxContext != nil || health.Model != "") {
		return engineStrata
	}
	if parsed && health.Status == "ok" {
		return engineLlama
	}
	if prev != "" {
		return prev
	}
	return engineLlama
}

func portFromURL(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	p := u.Port()
	if p == "" {
		if u.Scheme == "https" {
			return 443
		}
		return 80
	}
	var n int
	for _, r := range p {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func (c *Collector) resetRuntime() {
	c.metricsInt = MetricsInterval{}
	c.history = map[string][]*float64{}
	c.logw = nil
	c.pyroLive = pyroclastLiveState{}
	c.logPath = ""
	c.seenPid = 0
	c.procPid = 0
	c.lastCmdline = nil
	c.lastSnap = nil
	c.lastSuccess = 0
	c.modelKey = ""
}

func engineUsesSourceRecent(engine string) bool {
	return engine == engineStrata
}

func (c *Collector) prepareLog(now float64, engine string) {
	port := portFromURL(c.cfg.URL)
	if engine == enginePyroclast {
		info, ok := findPyroclastProcess(port, "/proc")
		desired := ""
		if c.cfg.LogPath != "" {
			desired = c.cfg.LogPath
		} else if ok && info.LogPath != "" {
			desired = info.LogPath
		}
		if desired != "" {
			newProc := ok && c.seenPid != 0 && info.PID != c.seenPid
			if newProc {
				c.pyroLive = pyroclastLiveState{}
			}
			if c.logw == nil || c.logw.path != desired || newProc {
				start := 0.0
				if ok {
					start = info.StartEpoch
				}
				c.logw = newLogWatcher(desired, start, c.now)
			} else if ok && info.StartEpoch > 0 && c.logw.procStart == 0 {
				c.logw.procStart = info.StartEpoch
			}
			_ = c.logw.Poll()
			c.logPath = desired
		} else {
			c.logw = nil
			c.logPath = ""
		}
		if ok {
			c.seenPid = info.PID
			c.procPid = info.PID
			c.lastCmdline = append([]string(nil), info.Cmdline...)
		} else {
			c.procPid = 0
			c.lastCmdline = nil
		}
		_ = now
		return
	}
	if engine == engineStrata {
		c.logw = nil
		info, ok := findStrataProcess(port, "/proc")
		desired := ""
		if c.cfg.LogPath != "" {
			desired = c.cfg.LogPath
		} else if ok && info.LogPath != "" {
			desired = info.LogPath
		} else {
			desired = fallbackLogPath("/tmp/opencode/strata-model.log", "/tmp/opencode/nemochonk-model.log")
		}
		c.logPath = desired
		if ok {
			c.seenPid = info.PID
			c.procPid = info.PID
			c.lastCmdline = append([]string(nil), info.Cmdline...)
		} else {
			c.procPid = 0
			c.lastCmdline = nil
		}
		_ = now
		return
	}
	info, ok := findLlamaProcess(port, "/proc")
	desired := ""
	if c.cfg.LogPath != "" {
		desired = c.cfg.LogPath
	} else if ok && info.LogPath != "" {
		desired = info.LogPath
	} else if c.logw != nil {
		desired = c.logw.path
	} else {
		desired = fallbackLogPath()
	}
	if desired != "" {
		newProc := ok && c.seenPid != 0 && info.PID != c.seenPid
		if c.logw == nil || c.logw.path != desired || newProc {
			start := 0.0
			if ok {
				start = info.StartEpoch
			}
			c.logw = newLogWatcher(desired, start, c.now)
		} else if ok && info.StartEpoch > 0 && c.logw.procStart == 0 {
			c.logw.procStart = info.StartEpoch
		}
		_ = c.logw.Poll()
		c.logPath = desired
	} else {
		c.logPath = ""
	}
	if ok {
		c.seenPid = info.PID
		c.procPid = info.PID
		c.lastCmdline = append([]string(nil), info.Cmdline...)
	} else {
		c.procPid = 0
		c.lastCmdline = nil
	}
	_ = now
}

func (c *Collector) getBytes(ctx context.Context, path string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func (c *Collector) fetch(ctx context.Context) fetchResult {
	var res fetchResult
	var wg sync.WaitGroup

	var healthBody []byte
	var healthStatus int
	var healthErr error
	var telemetryBody []byte
	var telemetryStatus int
	var telemetryErr error
	wg.Add(3)
	go func() {
		defer wg.Done()
		healthBody, healthStatus, healthErr = c.getBytes(ctx, "/health")
	}()
	go func() {
		defer wg.Done()
		body, status, err := c.getBytes(ctx, "/props")
		if err != nil {
			res.propsErr = err
			return
		}
		if status != http.StatusOK {
			res.propsErr = fmt.Errorf("/props HTTP %d", status)
			return
		}
		var p propsResponse
		if err := json.Unmarshal(body, &p); err != nil {
			res.propsErr = fmt.Errorf("/props: %w", err)
			return
		}
		res.props = &p
	}()
	go func() {
		defer wg.Done()
		telemetryBody, telemetryStatus, telemetryErr = c.getBytes(ctx, "/betelgeuse/telemetry")
	}()
	wg.Wait()

	res.engine = c.engine
	if res.engine == "" {
		res.engine = engineLlama
	}
	if healthErr != nil {
		res.healthReach = false
		res.err = healthErr
	} else {
		res.healthReach = true
		parsed := len(healthBody) > 0 && json.Unmarshal(healthBody, &res.health) == nil
		res.engine = detectEngine(res.health, parsed, c.engine)
		if healthStatus != http.StatusOK {
			res.healthOK = false
			if res.err == nil {
				res.err = fmt.Errorf("/health HTTP %d", healthStatus)
			}
		} else if res.health.Status == "ok" &&
			(res.engine != engineStrata || res.health.Loaded == nil || *res.health.Loaded) {
			res.healthOK = true
		} else {
			res.healthOK = false
			if res.err == nil {
				res.err = fmt.Errorf("/health not ok")
			}
		}
	}
	if res.engine != engineStrata && telemetryErr == nil && telemetryStatus == http.StatusOK {
		if raw, ok := parseBetelTelemetry(telemetryBody); ok {
			res.betel = raw
			res.engine = engineBetelgeuse
		}
	}
	if res.betel != nil {
		// /slots and /metrics block on the direct engine task queue while it
		// is generating; telemetry carries the same live state instead.
		res.slotsOK = true
		res.metrics = betelMetrics(res.betel)
		res.metricsPresent = res.metrics.Available
	} else if res.engine == enginePyroclast {
		var statsBody, statusBody, metricsBody []byte
		var statsStatus, statusStatus, metricsStatus int
		var statsErr, statusErr, metricsErr error
		wg.Add(3)
		go func() {
			defer wg.Done()
			statsBody, statsStatus, statsErr = c.getBytes(ctx, "/stats")
		}()
		go func() {
			defer wg.Done()
			statusBody, statusStatus, statusErr = c.getBytes(ctx, "/status")
		}()
		go func() {
			defer wg.Done()
			metricsBody, metricsStatus, metricsErr = c.getBytes(ctx, "/metrics")
		}()
		wg.Wait()
		if statsErr != nil {
			if res.err == nil {
				res.err = statsErr
			}
		} else if statsStatus != http.StatusOK {
			if res.err == nil {
				res.err = fmt.Errorf("/stats HTTP %d", statsStatus)
			}
		} else {
			var raw pyroclastStatsRaw
			if err := json.Unmarshal(statsBody, &raw); err != nil {
				if res.err == nil {
					res.err = fmt.Errorf("/stats: %w", err)
				}
			} else {
				res.pyroStats = &raw
			}
		}
		if statusErr != nil {
			if res.err == nil {
				res.err = statusErr
			}
		} else if statusStatus != http.StatusOK {
			if res.err == nil {
				res.err = fmt.Errorf("/status HTTP %d", statusStatus)
			}
		} else {
			var raw pyroclastStatusRaw
			if err := json.Unmarshal(statusBody, &raw); err != nil {
				if res.err == nil {
					res.err = fmt.Errorf("/status: %w", err)
				}
			} else {
				res.pyroStatus = &raw
			}
		}
		// Pyroclast has no GET /slots; /stats and /status are its live telemetry.
		res.slotsOK = res.pyroStats != nil && res.pyroStatus != nil
		if metricsErr == nil && metricsStatus == http.StatusOK {
			res.metrics = parseMetricsText(string(metricsBody))
			res.metricsPresent = res.metrics.Available
		} else {
			res.metrics = Metrics{Available: false}
		}
	} else {
		var metricsBody []byte
		var metricsStatus int
		var metricsErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			body, status, err := c.getBytes(ctx, "/slots")
			if err != nil {
				res.slotsOK = false
				res.err = err
				return
			}
			if status != http.StatusOK {
				res.slotsOK = false
				res.err = fmt.Errorf("/slots HTTP %d", status)
				return
			}
			var slots []slotRaw
			if err := json.Unmarshal(body, &slots); err != nil {
				res.slotsOK = false
				res.err = fmt.Errorf("/slots: %w", err)
				return
			}
			res.slots = slots
			res.slotsOK = true
		}()
		go func() {
			defer wg.Done()
			metricsBody, metricsStatus, metricsErr = c.getBytes(ctx, "/metrics")
		}()
		wg.Wait()
		if metricsErr == nil && metricsStatus == http.StatusOK {
			if res.engine == engineStrata {
				raw, m, err := parseStrataMetrics(metricsBody)
				if err == nil {
					res.strata = raw
					res.metrics = m
					res.metricsPresent = m.Available
				} else {
					res.metrics = Metrics{Available: false}
				}
			} else {
				res.metrics = parseMetricsText(string(metricsBody))
				res.metricsPresent = res.metrics.Available
			}
		} else {
			res.metrics = Metrics{Available: false}
		}
	}
	if res.healthOK && res.betel == nil {
		if res.propsErr != nil && res.err == nil {
			res.err = res.propsErr
		}
	}
	return res
}

var historyKeys = []string{"speed", "gpu_util", "vram_used", "gpu_temp", "gpu_power", "pcie_rx", "cpu", "disk_read"}

func gpuTempValue(g *GPUInfo) *float64 {
	if g == nil {
		return nil
	}
	if g.TempEdge != nil {
		return fptr(*g.TempEdge)
	}
	if g.TempJunction != nil {
		return fptr(*g.TempJunction)
	}
	if g.TempMem != nil {
		return fptr(*g.TempMem)
	}
	return nil
}

func historyValues(speed *float64, hw Hardware) map[string]*float64 {
	vals := map[string]*float64{
		"speed":     copyF(speed),
		"pcie_rx":   nil,
		"cpu":       copyF(hw.CPU.PCT),
		"disk_read": copyF(hw.Disk.ReadMBs),
	}
	if hw.GPU != nil {
		vals["gpu_util"] = copyF(hw.GPU.UtilPct)
		vals["vram_used"] = copyF(hw.GPU.MemUsedGB)
		vals["gpu_temp"] = gpuTempValue(hw.GPU)
		vals["gpu_power"] = copyF(hw.GPU.PowerW)
	}
	return vals
}

func (c *Collector) pushHistory(vals map[string]*float64, now float64) {
	_ = now
	for _, key := range historyKeys {
		arr := append(c.history[key], copyF(vals[key]))
		if len(arr) > 60 {
			arr = arr[len(arr)-60:]
		}
		c.history[key] = arr
	}
}

func (c *Collector) historyCopy() map[string][]*float64 {
	out := make(map[string][]*float64, len(c.history))
	for k, arr := range c.history {
		cp := make([]*float64, len(arr))
		for i, v := range arr {
			cp[i] = copyF(v)
		}
		out[k] = cp
	}
	return out
}

func numFromAny(m map[string]any, key string) *float64 {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok {
		return nil
	}
	f, ok := v.(float64)
	if !ok {
		return nil
	}
	return fptr(f)
}

func buildSlots(raw []slotRaw) []Slot {
	out := make([]Slot, 0, len(raw))
	for _, r := range raw {
		s := Slot{
			ID:           r.ID,
			IsProcessing: r.IsProcessing,
			TaskID:       copyI(r.IDTask),
			NCtx:         r.NCtx,
			PromptTokens: r.NPromptTokens,
			Processed:    r.NPromptTokensProcessed,
			Cache:        r.NPromptTokensCache,
			MaxTokens:    numFromAny(r.Params, "max_tokens"),
		}
		if s.MaxTokens != nil && *s.MaxTokens <= 0 {
			s.MaxTokens = nil
		}
		if len(r.NextToken) > 0 {
			s.Decoded = r.NextToken[0].NDecoded
			s.Remain = r.NextToken[0].NRemain
		}
		if s.IsProcessing {
			if s.Decoded > 0 {
				s.State = "Generating"
			} else {
				s.State = "Reading"
			}
			if r.NPromptTokens > 0 {
				s.CtxUsed = fptr(float64(r.NPromptTokens))
				if r.NCtx > 0 {
					s.CtxPct = fptr(float64(r.NPromptTokens) / float64(r.NCtx) * 100)
				}
			}
			if s.State == "Reading" {
				total := r.NPromptTokens - r.NPromptTokensCache
				if total < 1 {
					total = 1
				}
				p := float64(r.NPromptTokensProcessed) / float64(total)
				s.PromptProgress = fptr(p)
			}
		} else {
			s.State = "Idle"
		}
		out = append(out, s)
	}
	return out
}

func deriveLive(model ModelInfo, slots []Slot, metrics Metrics, logw *LogWatcher, intervalDecode, intervalPrompt *float64, recent []RequestRecord) LiveState {
	activeIdx := -1
	for i := range slots {
		if slots[i].IsProcessing {
			activeIdx = i
			break
		}
	}
	deferred := 0
	if v, ok := metrics.Values["llamacpp:requests_deferred"]; ok && v > 0 {
		deferred = int(v)
	}
	state := "Idle"
	if activeIdx >= 0 {
		taskID := 0
		if slots[activeIdx].TaskID != nil {
			taskID = *slots[activeIdx].TaskID
		}
		if slots[activeIdx].Decoded > 0 || logw.taskKnownGen(taskID) {
			state = "Generating"
		} else {
			state = "Reading"
		}
	} else if deferred > 0 {
		state = "Queued"
	}
	phase := map[string]string{
		"Idle":       "Waiting for a request",
		"Reading":    "Reading prompt",
		"Generating": "Generating a reply",
		"Queued":     "Requests are queued",
		"Error":      "Model unavailable",
	}[state]
	live := LiveState{State: state, StateRaw: strings.ToLower(state), Queued: deferred, PhaseText: phase}
	ctxMax := model.NCtx
	if activeIdx >= 0 {
		s := slots[activeIdx]
		sid := s.ID
		live.SlotID = &sid
		if s.TaskID != nil {
			tid := *s.TaskID
			live.TaskID = &tid
		}
		if ctxMax == nil && s.NCtx > 0 {
			ctxMax = fptr(float64(s.NCtx))
		}
		if s.PromptTokens > 0 {
			live.ContextUsed = fptr(float64(s.PromptTokens))
		}
		live.ContextMax = copyF(ctxMax)
		if state == "Reading" {
			totalNew := s.PromptTokens - s.Cache
			if totalNew < 1 {
				totalNew = 1
			}
			done := float64(s.Processed)
			total := float64(totalNew)
			live.ProgressDone = fptr(done)
			live.ProgressTotal = fptr(total)
			pct := done / total * 100
			live.ProgressPct = fptr(pct)
			var speed *float64
			if live.TaskID != nil {
				p, _, _ := logw.TaskSpeeds(*live.TaskID)
				speed = p
				slots[activeIdx].PromptTPS = copyF(p)
			}
			if speed == nil {
				if logw != nil {
					p, _, _ := logw.LatestSpeeds()
					speed = p
				}
			}
			if speed == nil {
				speed = copyF(intervalPrompt)
			}
			live.Speed = speed
			live.SpeedNote = "reading the prompt"
			if speed == nil {
				live.SpeedNote = "unavailable"
			}
		} else {
			done := float64(s.Decoded)
			var total *float64
			if s.Remain > 0 {
				total = fptr(float64(s.Decoded + s.Remain))
			} else if s.MaxTokens != nil && *s.MaxTokens > 0 {
				total = fptr(*s.MaxTokens)
			}
			if total != nil {
				live.ProgressDone = fptr(done)
				live.ProgressTotal = copyF(total)
				live.ProgressPct = fptr(done / *total * 100)
			}
			var speed *float64
			if live.TaskID != nil {
				_, g, g3 := logw.TaskSpeeds(*live.TaskID)
				if g3 != nil {
					speed = g3
				} else {
					speed = g
				}
				slots[activeIdx].TG = copyF(g)
				slots[activeIdx].TG3 = copyF(g3)
			}
			if speed == nil {
				if logw != nil {
					_, g, g3 := logw.LatestSpeeds()
					if g3 != nil {
						speed = g3
					} else {
						speed = g
					}
				}
			}
			if speed == nil {
				speed = copyF(intervalDecode)
			}
			live.Speed = speed
			live.SpeedNote = "now"
			if speed == nil {
				live.SpeedNote = "unavailable"
			}
		}
	} else {
		if len(recent) > 0 && recent[0].CtxAfter != nil {
			live.ContextUsed = fptr(*recent[0].CtxAfter)
		}
		live.ContextMax = copyF(ctxMax)
		var speed *float64
		note := "average of the run"
		if v, ok := metrics.Values["llamacpp:tokens_predicted_total"]; ok {
			if sec, ok2 := metrics.Values["llamacpp:tokens_predicted_seconds_total"]; ok2 && sec > 0 && v > 0 {
				speed = fptr(v / sec)
			}
		}
		if speed == nil && len(recent) > 0 && recent[0].TPS != nil {
			speed = fptr(*recent[0].TPS)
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

func errorLive(live LiveState, phase string) LiveState {
	live.State = "Error"
	live.StateRaw = "error"
	live.PhaseText = phase
	live.ProgressDone = nil
	live.ProgressTotal = nil
	live.ProgressPct = nil
	live.ContextUsed = nil
	live.ContextMax = nil
	live.Speed = nil
	live.SpeedNote = ""
	live.SlotID = nil
	live.TaskID = nil
	live.Queued = 0
	return live
}

func (c *Collector) Poll(ctx context.Context) (Snapshot, error) {
	now := c.now()
	res := c.fetch(ctx)
	engine := res.engine
	if engine == "" {
		engine = engineLlama
	}
	if c.engine != engine {
		c.resetRuntime()
		c.engine = engine
	}
	probeModel := ""
	switch {
	case engine == engineStrata:
		probeModel = res.health.Model
		if probeModel == "" && res.props != nil {
			probeModel = res.props.ModelAlias
		}
	case engine == enginePyroclast:
		probeModel = res.health.Model
		if probeModel == "" && res.props != nil {
			probeModel = res.props.ModelAlias
			if probeModel == "" {
				probeModel = res.props.ModelPath
			}
		}
		if probeModel == "" && res.pyroStatus != nil {
			probeModel = res.pyroStatus.Model
		}
	case res.props != nil:
		probeModel = res.props.ModelAlias
		if probeModel == "" && res.betel != nil {
			probeModel = res.betel.Model.Name
		}
	case res.betel != nil:
		probeModel = res.betel.Model.Name
	}
	if probeModel != "" {
		key := engine + "|" + probeModel
		if c.modelKey != "" && c.modelKey != key {
			c.resetRuntime()
		}
		c.modelKey = key
	}
	c.prepareLog(now, engine)
	hw := c.hw.Sample(now, c.procPid)

	var intervalDecode, intervalPrompt *float64
	if res.metrics.Available {
		intervalDecode, intervalPrompt = c.metricsInt.Observe(res.metrics, now)
	}
	var logRecent []RequestRecord
	if !engineUsesSourceRecent(engine) && c.logw != nil {
		logRecent = c.logw.Recent()
	}
	var sourceRecent []RequestRecord
	if engine == engineStrata && res.strata != nil {
		sourceRecent = strataRecent(res.strata)
	}
	recentFor := func() []RequestRecord {
		if engineUsesSourceRecent(engine) {
			return sourceRecent
		}
		if engine == enginePyroclast {
			if len(logRecent) > 0 {
				return logRecent
			}
			if res.pyroStats != nil {
				return pyroclastRecent(res.pyroStats)
			}
			return nil
		}
		return logRecent
	}
	if hw.Process != nil {
		hw.Process.LogPath = c.logPath
	}

	failSnapshot := func(phase string, conn string) Snapshot {
		var snap Snapshot
		if c.lastSnap != nil {
			snap = *c.lastSnap
			snap.Hardware = hw
			if !engineUsesSourceRecent(engine) {
				snap.Recent = logRecent
			}
			snap.LogPath = c.logPath
			snap.ConnectionState = conn
			if phase != "" {
				snap.Live = errorLive(snap.Live, phase)
			}
			if res.err != nil {
				snap.Error = res.err.Error()
			} else if res.propsErr != nil {
				snap.Error = res.propsErr.Error()
			} else if !res.healthOK && res.healthReach {
				snap.Error = "health: not ok"
			}
			snap.Rates.IntervalDecodeTPS = copyF(intervalDecode)
			snap.Rates.IntervalPromptTPS = copyF(intervalPrompt)
		} else {
			snap = Snapshot{
				SampledAt:       now,
				Source:          engine,
				URL:             c.cfg.URL,
				ConnectionState: conn,
				Recent:          recentFor(),
				LogPath:         c.logPath,
				Hardware:        hw,
				Live:            errorLive(LiveState{}, phase),
				Metrics:         Metrics{Available: false},
			}
			snap.Model.Args = append([]string(nil), c.lastCmdline...)
			if res.err != nil {
				snap.Error = res.err.Error()
			} else if res.propsErr != nil {
				snap.Error = res.propsErr.Error()
			} else if !res.healthOK && res.healthReach {
				snap.Error = "health: not ok"
			}
		}
		c.pushHistory(historyValues(nil, hw), now)
		snap.History = c.historyCopy()
		if snap.Hardware.Process != nil {
			snap.Hardware.Process.LogPath = snap.LogPath
		}
		last := snap
		c.lastSnap = &last
		return snap
	}

	if !res.healthReach {
		if c.lastSnap != nil && c.lastSuccess > 0 && now-c.lastSuccess < 5 {
			return failSnapshot("", "stale"), nil
		}
		return failSnapshot("Model unavailable", "disconnected"), nil
	}
	if !res.healthOK {
		return failSnapshot("Loading model", "loading"), nil
	}
	if res.betel == nil && (res.props == nil || !res.slotsOK) {
		if c.lastSnap != nil && c.lastSuccess > 0 && now-c.lastSuccess < 5 {
			return failSnapshot("", "stale"), nil
		}
		return failSnapshot("Model unavailable", "disconnected"), nil
	}

	props := res.props
	var model ModelInfo
	if engine == engineStrata {
		model = strataModelInfo(props, res.health, res.strata, res.slots, c.lastCmdline)
	} else if engine == enginePyroclast {
		model = pyroclastModelInfo(props, res.health, res.pyroStats, res.pyroStatus, c.lastCmdline)
	} else if res.betel != nil {
		model = betelModelInfo(props, res.betel, c.lastCmdline)
	} else {
		model = ModelInfo{
			Alias:      props.ModelAlias,
			Ftype:      props.ModelFtype,
			Path:       props.ModelPath,
			Build:      props.BuildInfo,
			Loaded:     true,
			Modalities: props.Modalities,
			Params:     props.DefaultGenerationSettings.Params,
			Args:       append([]string(nil), c.lastCmdline...),
		}
		if props.DefaultGenerationSettings.NCtx != nil {
			model.NCtx = copyF(props.DefaultGenerationSettings.NCtx)
		}
		if model.NCtx == nil && len(res.slots) > 0 && res.slots[0].NCtx > 0 {
			model.NCtx = fptr(float64(res.slots[0].NCtx))
		}
		if props.TotalSlots != nil {
			model.TotalSlots = copyF(props.TotalSlots)
		} else if len(res.slots) > 0 {
			model.TotalSlots = fptr(float64(len(res.slots)))
		}
	}
	var slots []Slot
	var pyroObs pyroclastObserved
	if engine == enginePyroclast {
		pyroObs = c.pyroLive.observe(now, res.pyroStats, res.pyroStatus)
		slots = pyroclastSlots(model, res.pyroStats, res.pyroStatus, pyroObs)
	} else {
		slots = buildSlots(res.slots)
	}
	recent := recentFor()
	var live LiveState
	switch {
	case engine == engineStrata:
		live = deriveStrataLive(model, res.strata, slots, recent)
	case engine == enginePyroclast:
		live = derivePyroclastLive(model, res.pyroStats, res.pyroStatus, slots, recent, res.metrics, pyroObs)
	case res.betel != nil:
		slots = res.betel.buildSlots()
		recent = res.betel.recentRequests()
		live = deriveBetelLive(model, res.betel, slots, recent)
	default:
		live = deriveLive(model, slots, res.metrics, c.logw, intervalDecode, intervalPrompt, recent)
	}

	snap := Snapshot{
		SampledAt:       now,
		Source:          engine,
		URL:             c.cfg.URL,
		ConnectionState: "live",
		Model:           model,
		Live:            live,
		Slots:           slots,
		Recent:          recent,
		Metrics:         res.metrics,
		Hardware:        hw,
		LogPath:         c.logPath,
	}
	snap.Rates = computeRates(res.metrics)
	snap.Rates.IntervalDecodeTPS = copyF(intervalDecode)
	snap.Rates.IntervalPromptTPS = copyF(intervalPrompt)
	c.pushHistory(historyValues(live.Speed, hw), now)
	snap.History = c.historyCopy()
	if snap.Hardware.Process != nil {
		snap.Hardware.Process.LogPath = snap.LogPath
	}
	c.lastSuccess = now
	last := snap
	c.lastSnap = &last
	return snap, nil
}
