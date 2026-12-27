package main

// Snapshot is the single data model rendered by the UI (and by --json).
// Future engine adapters (Strata etc.) will fill the same structure.
type Snapshot struct {
	SampledAt       float64               `json:"sampled_at"`
	Source          string                `json:"source"`
	URL             string                `json:"url,omitempty"`
	ConnectionState string                `json:"connection_state"` // live | stale | disconnected | loading
	Error           string                `json:"error,omitempty"`
	Model           ModelInfo             `json:"model"`
	Live            LiveState             `json:"live"`
	Slots           []Slot                `json:"slots"`
	Recent          []RequestRecord       `json:"recent"`
	Rates           Rates                 `json:"rates"`
	Metrics         Metrics               `json:"metrics"`
	Hardware        Hardware              `json:"hardware"`
	History         map[string][]*float64 `json:"history"`
	LogPath         string                `json:"log_path,omitempty"`
}

type ModelInfo struct {
	Alias          string          `json:"alias"`
	Ftype          string          `json:"ftype"`
	Path           string          `json:"path"`
	Build          string          `json:"build"`
	NCtx           *float64        `json:"n_ctx"`
	TotalSlots     *float64        `json:"total_slots"`
	Loaded         bool            `json:"loaded"`
	Modalities     map[string]bool `json:"modalities,omitempty"`
	Params         map[string]any  `json:"params,omitempty"`
	Args           []string        `json:"args,omitempty"`
	Experts        *float64        `json:"experts,omitempty"`
	ExpertSlots    *float64        `json:"expert_slots,omitempty"`
	ExpertCacheMiB *float64        `json:"expert_cache_mib,omitempty"`
}

type LiveState struct {
	State         string   `json:"state"` // Idle Reading Generating Queued Error
	StateRaw      string   `json:"state_raw,omitempty"`
	Queued        int      `json:"queued"`
	PhaseText     string   `json:"phase_text"`
	ProgressDone  *float64 `json:"progress_done,omitempty"`
	ProgressTotal *float64 `json:"progress_total,omitempty"`
	ProgressPct   *float64 `json:"progress_pct,omitempty"`
	ContextUsed   *float64 `json:"context_used,omitempty"`
	ContextMax    *float64 `json:"context_max,omitempty"`
	Speed         *float64 `json:"speed,omitempty"`
	SpeedNote     string   `json:"speed_note,omitempty"`
	SlotID        *int     `json:"slot_id,omitempty"`
	TaskID        *int     `json:"task_id,omitempty"`
}

type Slot struct {
	ID             int      `json:"id"`
	IsProcessing   bool     `json:"is_processing"`
	TaskID         *int     `json:"task_id,omitempty"`
	State          string   `json:"state"`
	NCtx           int      `json:"n_ctx"`
	PromptTokens   int      `json:"prompt_tokens"`
	Processed      int      `json:"processed"`
	Cache          int      `json:"cache"`
	Decoded        int      `json:"decoded"`
	Remain         int      `json:"remain"`
	MaxTokens      *float64 `json:"max_tokens,omitempty"`
	CtxUsed        *float64 `json:"ctx_used,omitempty"`
	CtxPct         *float64 `json:"ctx_pct,omitempty"`
	PromptProgress *float64 `json:"prompt_progress,omitempty"`
	PromptTPS      *float64 `json:"prompt_tps,omitempty"`
	TG             *float64 `json:"tg,omitempty"`
	TG3            *float64 `json:"tg3,omitempty"`
}

type RequestRecord struct {
	TaskID        int      `json:"task_id"`
	Slot          int      `json:"slot"`
	Time          float64  `json:"time"`
	Status        string   `json:"status"` // Done | Stopped | Error
	PromptTokens  *float64 `json:"prompt_tokens,omitempty"`
	ReusedTokens  *float64 `json:"reused_tokens,omitempty"`
	OutputTokens  *float64 `json:"output_tokens,omitempty"`
	TPS           *float64 `json:"tps,omitempty"`
	DurationS     *float64 `json:"duration_s,omitempty"`
	CtxAfter      *float64 `json:"ctx_after,omitempty"`
	PromptEvalMS  *float64 `json:"prompt_eval_ms,omitempty"`
	PromptEvalTPS *float64 `json:"prompt_eval_tps,omitempty"`
	EvalMS        *float64 `json:"eval_ms,omitempty"`
	TotalMS       *float64 `json:"total_ms,omitempty"`
	GraphsReused  *int     `json:"graphs_reused,omitempty"`
	Note          string   `json:"note,omitempty"`
}

type Rates struct {
	AnswerTPS          *float64 `json:"answer_tok_s,omitempty"`
	PromptTPS          *float64 `json:"prompt_tok_s,omitempty"`
	CacheHitPct        *float64 `json:"cache_hit_pct,omitempty"`
	RequestsProcessing *float64 `json:"requests_processing,omitempty"`
	RequestsDeferred   *float64 `json:"requests_deferred,omitempty"`
	IntervalDecodeTPS  *float64 `json:"interval_decode_tok_s,omitempty"`
	IntervalPromptTPS  *float64 `json:"interval_prompt_tok_s,omitempty"`
}

type Metrics struct {
	Available bool               `json:"available"`
	Values    map[string]float64 `json:"values,omitempty"`
	Labeled   []MetricLine       `json:"labeled,omitempty"`
	Help      map[string]string  `json:"help,omitempty"`
}

type MetricLine struct {
	Name   string   `json:"name"`
	Labels string   `json:"labels,omitempty"`
	Value  *float64 `json:"value,omitempty"`
}

type Hardware struct {
	GPU     *GPUInfo     `json:"gpu,omitempty"`
	CPU     CPUInfo      `json:"cpu"`
	Memory  MemoryInfo   `json:"memory"`
	Disk    DiskInfo     `json:"disk"`
	Process *ProcessInfo `json:"process,omitempty"`
}

type GPUInfo struct {
	Name         string   `json:"name,omitempty"`
	PCI          string   `json:"pci,omitempty"`
	Driver       string   `json:"driver,omitempty"`
	UtilPct      *float64 `json:"util_pct,omitempty"`
	MemBusyPct   *float64 `json:"mem_busy_pct,omitempty"`
	MemUsedGB    *float64 `json:"mem_used_gb,omitempty"`
	MemTotalGB   *float64 `json:"mem_total_gb,omitempty"`
	MemUsedPct   *float64 `json:"mem_used_pct,omitempty"`
	GTTUsedGB    *float64 `json:"gtt_used_gb,omitempty"`
	GTTTotalGB   *float64 `json:"gtt_total_gb,omitempty"`
	TempEdge     *float64 `json:"temp_edge_c,omitempty"`
	TempJunction *float64 `json:"temp_junction_c,omitempty"`
	TempMem      *float64 `json:"temp_mem_c,omitempty"`
	PowerW       *float64 `json:"power_w,omitempty"`
	PowerCapW    *float64 `json:"power_cap_w,omitempty"`
	FanRPM       *float64 `json:"fan_rpm,omitempty"`
	FanMaxRPM    *float64 `json:"fan_max_rpm,omitempty"`
	FanPct       *float64 `json:"fan_pct,omitempty"`
	SclkMHz      *float64 `json:"sclk_mhz,omitempty"`
	MclkMHz      *float64 `json:"mclk_mhz,omitempty"`
	PCIeGen      *int     `json:"pcie_gen,omitempty"`
	PCIeWidth    *int     `json:"pcie_width,omitempty"`
	PCIeMaxGen   *int     `json:"pcie_max_gen,omitempty"`
	PCIeMaxWidth *int     `json:"pcie_max_width,omitempty"`
	PCIeSpeed    string   `json:"pcie_speed,omitempty"`
	PCIeMaxSpeed string   `json:"pcie_max_speed,omitempty"`
}

type CPUInfo struct {
	Model   string   `json:"model,omitempty"`
	PCT     *float64 `json:"pct,omitempty"`
	Load1   *float64 `json:"load1,omitempty"`
	Load5   *float64 `json:"load5,omitempty"`
	Load15  *float64 `json:"load15,omitempty"`
	Cores   int      `json:"cores,omitempty"`
	Threads int      `json:"threads,omitempty"`
}

type MemoryInfo struct {
	TotalGB     *float64 `json:"total_gb,omitempty"`
	UsedGB      *float64 `json:"used_gb,omitempty"`
	AvailableGB *float64 `json:"available_gb,omitempty"`
	SwapTotalGB *float64 `json:"swap_total_gb,omitempty"`
	SwapUsedGB  *float64 `json:"swap_used_gb,omitempty"`
}

type DiskInfo struct {
	Device      string   `json:"device,omitempty"`
	ReadMBs     *float64 `json:"read_mb_s,omitempty"`
	WriteMBs    *float64 `json:"write_mb_s,omitempty"`
	RootTotalGB *float64 `json:"root_total_gb,omitempty"`
	RootUsedGB  *float64 `json:"root_used_gb,omitempty"`
	RootPct     *float64 `json:"root_pct,omitempty"`
}

type ProcessInfo struct {
	PID     int      `json:"pid"`
	RSSGB   *float64 `json:"rss_gb,omitempty"`
	PSSGB   *float64 `json:"pss_gb,omitempty"`
	CPUPct  *float64 `json:"cpu_pct,omitempty"`
	Threads *float64 `json:"threads,omitempty"`
	UptimeS *float64 `json:"uptime_s,omitempty"`
	Cmdline string   `json:"cmdline,omitempty"`
	LogPath string   `json:"log_path,omitempty"`
	StartAt float64  `json:"start_at,omitempty"`
}

func fptr(v float64) *float64 { return &v }
func iptr(v int) *int         { return &v }

func copyF(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func copyI(v *int) *int {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func copyRequest(r RequestRecord) RequestRecord {
	out := r
	out.PromptTokens = copyF(r.PromptTokens)
	out.ReusedTokens = copyF(r.ReusedTokens)
	out.OutputTokens = copyF(r.OutputTokens)
	out.TPS = copyF(r.TPS)
	out.DurationS = copyF(r.DurationS)
	out.CtxAfter = copyF(r.CtxAfter)
	out.PromptEvalMS = copyF(r.PromptEvalMS)
	out.PromptEvalTPS = copyF(r.PromptEvalTPS)
	out.EvalMS = copyF(r.EvalMS)
	out.TotalMS = copyF(r.TotalMS)
	out.GraphsReused = copyI(r.GraphsReused)
	return out
}
