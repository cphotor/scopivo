# Scopivo Design (SCOPIVO)

> Project name is **Scopivo** (command `scopivo`); it implements the Overview for llama.cpp (muse / minicpm5, etc.), BetelgeuseRDNA2 (`bel-server`), Strata (qwen4 / nemochonk), and Pyroclast (muse / qwen4 / gemma / nemochonk), with other engines/views planned next.

Date: 2026-12-30 (design updated: Overview implemented for llama.cpp, BetelgeuseRDNA2, Strata, and Pyroclast; scopivo is run directly for all backends, `monitor.sh` retired)
Goal: provide a complete, terminal TUI for local inference backends whose layout and operation match `strata monitor`;
keep the Snapshot data layer shared so additional engines plug into the same UI without changing rendering.

> **Scope note (confirmed by the user on 2026-12-27)**: the current scope **implements only Overview (view 1)**, completing its data collection, layout/colors, keys, and direct execution for all backends;
> Serving / Requests / Engine / Hardware / Logs (§4.3–§4.7) remain future design and are not implemented.
> The Strata, BetelgeuseRDNA2, and Pyroclast adapters (§6) follow the same Snapshot contract and are auto-detected per poll; data structures and log parsing are prepared for future views, but the UI renders only Overview. `strata monitor`, `mtop`, and the `qwen4/monitor.sh` wrapper are retired; users run `scopivo` directly.

## 1. Background and Problem

- Previously `./monitor.sh` ran `mtop -llamacpp ...` (`~/.local/bin/mtop` v1.9.0) for `muse` / `minicpm5`; `monitor.sh` has since been retired in favor of running `scopivo` directly.
- `mtop` actually shows only: GPU utilization / VRAM / temperature / power, model list, `TOK/S`, and REQUESTS.
  - OpenCode connects directly to `127.0.0.1:8081` instead of mtop's 4321 proxy, so REQUESTS is always empty.
  - System memory / CPU / disk, llama.cpp slots / context / cache reuse, metric details, per-request log timings, and server process status are not visible.
- Strata's `strata monitor --url` has 6 views (Overview / Serving / Requests / Engine / Hardware / Logs) with a consistent layout, color scheme, and key style.
- User requirements: make llama.cpp monitoring as complete as possible; keep the UI as close to Strata monitor as possible; **do llama.cpp first and write the design down first**; later bring Strata and other engines into the same UI.

## 2. Technology Choices (Confirmed)

- **Go + Bubble Tea + Lip Gloss** (chosen by the user; same stack as mtop).
  - Produces a single static binary with no dependency on Strata's private Python runtime or on `mtop`.
  - Fast startup, no third-party runtime; future engines share the same Go UI.
  - Confirmed that this machine has `go 1.27.5` and access to the Go module proxy; latest `bubbletea` is v1.3.11 and `lipgloss` is v1.1.1.
- Use Lip Gloss to mirror Strata's Textual styling as closely as possible for layout/colors/keys (details in §4), including 24-bit colors:
  - Background `#0e1113`, primary text `#eef1f3`
  - Accent green `#34d399`, blue `#5aa9ff`, amber `#f5c56b`, red `#f28b82`, gray `#59636b`, panel `#161a1d`
  - Note: Bubble Tea/Lip Gloss rendering details will not match Textual pixel for pixel; the goal is consistent **layout, labels, tabs, keys, and colors**.

## 3. Directory and Usage (Planned)

```text
/home/simba/sync/projects/scopivo/   # this project (standalone directory + standalone git repo)
  SCOPIVO.md          # this design
  README.md           # short build/usage guide
  AGENTS.md           # project rules
  go.mod / go.sum
  main.go                   # entry point, flags, --once/--json/TUI startup
  collect.go                # sampler: HTTP + log + sysfs/proc -> Snapshot; engine auto-detection
  strata.go                 # Strata /metrics JSON mapping + live/request derivation
  betel.go                  # BetelgeuseRDNA2 /betelgeuse/telemetry mapping + live/request derivation
  pyroclast.go              # Pyroclast /stats + /status mapping + live/request derivation
  logwatch.go               # incremental llama-server log parsing; llama/bel-server/Strata/Pyroclast process discovery
  hardware.go               # GPU/CPU/RAM/disk/process
  ui.go                     # Bubble Tea Model / view rendering
  *_test.go                 # unit tests
  scopivo                   # go build output (binary)

/home/simba/sync/projects/qwen4/           # backend scripts; monitor directly via scopivo (monitor.sh retired)
```

- Build: run from `/home/simba/sync/projects/scopivo`
  `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o scopivo .`
- Run:
  - `scopivo --url http://127.0.0.1:8081` (TUI; press `q` to quit)
  - `scopivo --url ... --once` (one-shot human-readable snapshot)
  - `scopivo --url ... --json` (one-shot machine-readable snapshot for tests/tools)
  - Optional: `--log PATH` (defaults to auto-detecting from llama-server / bel-server / Pyroclast's `/proc/<pid>/fd/1`; Strata reads HTTP telemetry), `--interval 1s`, `--theme dark|light`, `--glyphs unicode|ascii`, `--no-color`, `--version`
- Run `scopivo --url http://127.0.0.1:8081` directly for every backend (no `--source` flag needed; engine/model auto-detection handles switching). While a backend is stopped or loading, the TUI stays up and shows `[DISCONNECTED]` / `[LOADING]`, then switches automatically when the next backend becomes live. No external watch loop is required.
- `monitor.sh`, `strata monitor`, and `mtop` are no longer required; rollback only requires restoring an older script/binary if desired.

## 4. UI Design (Aligned with Strata monitor)

### 4.1 Shared Frame

- Alternate-screen TUI; `q`/`Ctrl+C` quits; on signal/exit perform the equivalent of `endwin` (Bubble Tea restores the altscreen automatically).
- Top title bar: `LLAMA.CPP  <View>`, `BETELGEUSE  <View>`, `STRATA  <View>`, or `PYROCLAST  <View>` (auto-detected engine) + connection URL (`http://127.0.0.1:8081`) + status marker
  - `[LIVE]` / `[STALE]` / `[DISCONNECTED]` / `[FROZEN]` / `[NO METRICS]` (when `/metrics` is unavailable) / `[LOADING]` (`/health` not ok).
- Tab row:
  - **This phase renders Overview only**: the tab row shows just `[1 Overview]` (keep the tab row's style and position; do not add empty shells for views 2–6).
  - Once future views are added, follow Strata's order: `1 Overview  2 Serving  3 Requests  4 Engine  5 Hardware  6 Logs`; mark the current view as `[number name]` in highlighted green.
- Divider `─` (width <=110 columns, matching Strata).
- Bottom key hints (available in this phase's Overview):
  `Space freeze   r refresh   t theme   ? help   q quit`
  - Narrow screens abbreviate automatically; `1-6 views`, `/ filter`, etc. come with future views.
- Keys (this phase):
  - `Space` freezes/resumes refresh; `r` refreshes immediately; `t` toggles dark/light theme; `?` help; `q`/`Ctrl+C` quit
  - `↑/↓`, `PgUp/PgDn`, `Home/End` scroll the Recent requests table on the right side of Overview when rows overflow; `Enter` details wait for future views
  - Reserved future keys: `1`–`6` / `←`/`→` switch views; `Tab` switches Serving panes; `/` filters Requests/Logs
  - Adapt to terminal resize; degrade gracefully on wide/narrow/short screens (keep key numbers, omit long names).
- On small windows (width <70 or height <20), keep the core rows (Model state / core tiles / Recent requests) using Strata's compact style.
- With no data, show `--` / `unavailable`; **never fabricate 0**; on disconnect retain the last snapshot and mark `[STALE]`/`[DISCONNECTED]`.

### 4.2 View 1: Overview (Strata Overview replica, **the only view implemented in this phase**)

Top to bottom:
1. **Model state** row + state progress bar:
   - States: `Idle` / `Reading` / `Generating` / `Queued` / `Error`
   - Inferred from `/health`, `/slots`, `/metrics`:
     - `Error`: HTTP connection failed or `/health` not ok (use a separate connection marker when disconnected)
     - `Reading`: a slot has `is_processing` and `next_token.n_decoded == 0`
     - `Generating`: a slot has `is_processing` and `n_decoded > 0`
     - `Queued`: `requests_deferred > 0` and nothing is processing
     - Otherwise `Idle`
   - Progress: Reading uses `processed / max(1, prompt - cache)`; Generating uses `n_decoded / max_tokens` (or `n_decoded + n_remain`); Idle has no progress bar.
2. **8 tiles** (2 rows x 4 columns, rounded borders, value, subtitle, 60-point sparkline):
   - Speed (tok/s): while generating, use log `tg_3s` (or `tg`); while reading a prompt, use log prompt speed; when idle, use `/metrics` lifetime average `tokens_predicted_total / tokens_predicted_seconds_total`; subtitle states the basis (`now` / `reading the prompt` / `average of the run`).
   - GPU load: `gpu_busy_percent` (%).
   - VRAM: `mem_info_vram_used / mem_info_vram_total` (GiB).
   - GPU temp: hwmon temperature (`edge`; subtitle may show junction/mem or the hottest).
   - Power: `power1_average` (W); subtitle shows the cap `power1_cap` when available.
   - PCIe: map `current_link_speed` to `Gen4 x16`; subtitle shows max; **show `--` for throughput when no throughput data exists** (never fabricate; do not use fake rx MB/s).
   - CPU: system CPU usage (`/proc/stat` interval delta, %).
   - Disk read: root disk read MB/s, subtitle in MB/s (`/proc/diskstats` delta).
3. **Left-side bars** (3 groups, Strata style):
   - `Context fill`: context usage of the current request or the most recent request / `n_ctx` (show token count and percentage).
   - `Slot busy` for llama.cpp: busy slots / total slots, with the current slot number; **Strata** and MoE **Pyroclast** models instead show `Experts in VRAM` (`expert_slots` cached, fraction of `experts`; Strata also shows GiB), matching `strata monitor` (compact bars use `Experts`).
   - `System RAM`: used / total (GiB).
   - For Strata and MoE Pyroclast models, the VRAM tile subtitle shows cached experts (`N experts cached`) when available.
4. **Recent requests table on the right** (same column names as Strata):
   - Wide columns: `TIME  STATUS  PROMPT  REUSED  OUTPUT  TOK/S  DURATION`
   - Narrow columns: `TIME  STATE  IN  OUT  TOK/S  TOOK` (trimmed using Strata's narrow-screen strategy)
   - Row source: llama.cpp completed records come from `print_timing` log lines (see §5.3), status `Done` / `Stopped`; Strata records come from `/metrics` JSON `requests`, with `Error` rows when the request carries `error`; Pyroclast completed records come from its per-answer summary log lines (time, finish status, prompt/reused/output tokens, speed, duration); when no log is available it falls back to the latest completed request from `/stats.last` (timestamps and status are unavailable and shown as `--`).
5. Bottom key hints.

### 4.3 View 2: Serving (future, not in this phase)

- Summary:
  - `Model <alias>  READY|LOADING`
  - `In flight N   Slots occupied X/Y   Engine waiting Z`
  - `Pane: Slots  Tab switches Slots / Requests`
- **Slots** pane (default): list every slot from `/slots` (scrollable):
  - `slot 0  Generating  req 8434  prompt 119,013  cached 116,487  processed 2,526  out 343  speed 32.1 tok/s  ctx 119,356/262,144`
  - Idle slots show `Idle  n_ctx=262144  ctx used .../...` (using existing `/slots` fields).
  - `Enter` on a selected row expands details: n_ctx, prompt/cache/processed, `n_decoded`/`n_remain`, max_tokens, sampling parameters (temperature/top_p/top_k/min_p, etc.), task id, state, and speed.
- **Requests** pane (switch with Tab): live requests (same source as the live portion of the Requests view), displayed per slot/task details.

### 4.4 View 3: Requests (future, not in this phase)

- Header summary: `Live N / recent M   No prompt bodies` (show `Filter: ...` when filtering).
- List = LIVE (from `/slots`) + DONE/STOPPED (from log history), newest first; `↑/↓` select, `Enter` details:
  - LIVE row: `slot  task  state  in <prompt>  cached <reused>  done <processed>  out <n_decoded>  <tok/s>`
  - DONE row: `task  Done/Stopped  in <prompt_total>  cached <reused>  out <output>  <duration> s`
  - DONE details: prompt eval time/speed, eval time/speed, total time, graphs reused, timestamp, slot, task.
  - Filter `/`: by task id / status / text (simple substring filter, like Strata).
- Keep the last 50–200 history records in memory; do not store prompt/generated bodies (llama-server logs do not contain them either).

### 4.5 View 4: Engine (future, not in this phase)

(Scrollable) shows model and engine facts, all sourced from `/props`, `/metrics`, `/slots`, and process command line:
- **Model / Config**:
  - alias, `model_ftype` (quantization), `build_info`, model path, `n_ctx`, `total_slots`, modalities, chat template capabilities (tools/reasoning effort, etc.)
  - process startup flags (`-ngl 99 -fa on -c 262144 -np 1 -t 6 --metrics`, etc.); read from `/proc/<pid>/cmdline`
  - default sampling params: temperature, top_k, top_p, min_p, repeat_last_n/penalty, max_tokens, etc. from `/props.default_generation_settings.params`
- **Rates**:
  - Answer speed (average decode) = `tokens_predicted_total / tokens_predicted_seconds_total`
  - Prompt speed (average prefill) = `prompt_tokens_total / prompt_seconds_total`
  - Cache reuse = `prompt_tokens_cached_total / (prompt_tokens_cached_total + prompt_tokens_total)`
  - `requests_processing`, `requests_deferred`, `n_busy_slots_per_decode`
  - Optional real-time speed over a recent 1s window (counter delta)
- **Totals (server lifetime)**:
  - prompt tokens, cached prompt tokens, predicted tokens, prompt seconds, predicted seconds, n_decode calls, n_tokens_max, KV preemptions (count + tokens), spec decode (drafts / draft tokens / accepted, including acceptance rate), prompt cache disk (files/bytes/saves/loads/evictions/skips by reason)
- **Raw metrics** (optional collapse/scroll): every `/metrics` `llamacpp:*` metric name, value, and HELP summary for troubleshooting.
- When `/metrics` is missing: explicitly show `Metrics unavailable (start server with --metrics)`; other views still work.

### 4.6 View 5: Hardware (future, not in this phase)

- **GPU** (static device info cached + live sensors):
  - Name (`rocm-smi --showproductname` Card Series preferred; fall back to `lspci` / sysfs PCI ID on failure; read once at startup)
  - PCI address/driver
  - utilization, VRAM used/total (MiB/GiB and %), GTT used/total
  - temperatures: edge / junction / mem (mapped by hwmon label)
  - power current / cap (W); fan RPM / max / PWM%; clocks sclk/mclk/fclk
  - PCIe current link Gen/width and max
- **CPU**: model, cores/threads, total usage, per-core usage (compact bars/percent), load average 1/5/15
- **Memory**: RAM used/total/available (GiB), Swap used/total
- **Disk**: root filesystem used/total/%, read/write MB/s
- **llama-server process**: PID, RSS, PSS, CPU%, threads, uptime, command line, log path
- Keep recent hardware history sparklines (shared with Overview).

### 4.7 View 6: Logs (future, not in this phase)

- Show the tail of the llama-server log (follow newest by default; `↑/↓`/PgUp/PgDn/Home/End scroll; `End` or `f` resumes follow; `/` filters).
- Row content = raw log line truncated to window width (no redaction: local server logs contain no prompt bodies; add filtering later if sensitive content appears).
- Top shows log path and read status; reopen automatically and reset offset to zero when the log is truncated/rotated.
- When no log file exists, show `Log unavailable: <path>`.

## 5. Data Sources and Calculation Semantics (Verified Live on This Machine)

> Phase 1 Overview needs: `/health`, `/props`, `/slots`, `/metrics` from §5.1; state/speed semantics from §5.2; §5.3 only for Recent requests and active prefill/decode speeds (no full history needed for future views); §5.4 only for the hardware values used by Overview tiles/bars (GPU/CPU/RAM/disk; process RSS/PSS, etc. are left to the Hardware view).

### 5.1 HTTP (`--url`, default `http://127.0.0.1:8081`, direct, no proxy)

- `GET /health`: llama.cpp returns `{"status":"ok"}` only; Strata returns `status`, `loaded`, `model`, `service:"strata"`, `family`, `max_context`; Pyroclast returns `status` (`ok`, or HTTP 503 with `loading`), `engine:"pyroclast"`, `version`, `model`, `arch`, `shim`, `tools`, `vision`, `max_ctx`, `vram_experts`, `total_experts`. Presence of `engine:"pyroclast"` detects Pyroclast first (so its `model` field is not misread as Strata); otherwise presence of `service:"strata"` / `loaded` / `model` detects Strata; `loaded:false` or Pyroclast loading maps to connection `loading`. When `/health` is plain `status:"ok"`, a valid `/betelgeuse/telemetry` response detects BetelgeuseRDNA2; otherwise the engine stays llama.cpp. Engine changes reset runtime state (log watcher, watched PID, history, interval rates, last snapshot) automatically, and model alias changes do the same inside one engine.
- `GET /props`: model alias, ftype, path, build_info, total_slots, modalities, `default_generation_settings { n_ctx, params }`, chat_template_caps (Strata adds `models_autoload`, `is_sleeping`; `/props` returns 503 while the engine is not loaded; Pyroclast returns `model_path`, `total_slots`, `default_generation_settings.n_ctx`, `modalities` and its served name comes from `/health`).
- `GET /slots`: llama.cpp array of slots; key fields:
  `id`, `is_processing`, `id_task`, `n_ctx`, `n_prompt_tokens`, `n_prompt_tokens_processed`, `n_prompt_tokens_cache`, `params`, `next_token[{has_next_token,n_remain,n_decoded}]`.
  Strata returns simplified entries (`id`, `n_ctx`, `is_processing`, `n_prompt_tokens`) or `[]` while not loaded. Pyroclast has no GET `/slots` endpoint; its live data comes from `/stats` and `/status`.
- `GET /stats` (Pyroclast): `active`, `decoding`, `slots`, `queued`, `agents[{slot,state,prompt,read,written}]` (states `idle|reading|writing|waiting`; empty for single-slot servers), `prompt` (`null` or `[read,prompt,had,ms]` while a prompt is read), `tokens_total`, `read`, `last` (timings of the most recently completed request: `cache_n`, `prompt_n`, `prompt_ms`, `prompt_per_second`, `predicted_n`, `predicted_ms`, `predicted_per_second`, `draft_n`, `draft_n_accepted`, `expert_n`, `expert_n_vram`), `learnt`, `now`. `GET /status` adds `busy`, `queued`, `running`, `slots`, `phase` (`idle|prefill|decode`), `prompt_tokens`, `generated`, `model`; the status counters describe the most recently completed request, so live context and speed come from `/stats` deltas instead. Pyroclast's `agent read` and prompt tuple `prompt`/`read` include cached prefix tokens; Reading progress counts freshly read tokens (`read - had` over `prompt - had`), and `last.prompt_n` is already freshly read so Recent PROMPT = `cache_n + prompt_n` and REUSED = `cache_n`. During single-slot generation the prompt tuple is gone, so scopivo remembers the last observed prompt total and generation baseline; `tokens_total` deltas give live decoded tokens, context fill (`prompt total + decoded`) and live decode speed (over a short steady window, including thinking tokens). Multi-slot servers instead use each writing agent's `prompt` and `written`. There is no `/slots` list or request-history endpoint; the latest request is still available as a fallback when the engine log is unavailable, with status/time left unavailable. Fields outside the Overview (`read` aggregate counter, `last.draft_n`/`draft_n_accepted`, `last.expert_n`/`expert_n_vram`, `learnt`, `now`) are not mapped into Overview values (decoded only where useful or ignored), not fabricated.
- `GET /metrics`: without `Accept: text/plain`, Strata returns JSON (`engine`, `live`, `requests`, `totals`, `hardware`, `history`, `time`); scopivo maps `totals`/`live` into the same `llamacpp:*` counter names as Strata's `prometheus()` (`prompt_tokens_total = prompt_tokens - reused`, cached = `reused`, etc.) so rate/history code is shared. Its `live` fields drive state (`state` + `queued`), Reading progress (`prompt_read`/`prompt_total`), Generating progress (`generated`/`max_tokens`), context (`prompt_tokens + generated`, else last request), and speed (`tok_s` "now", `prefill_tok_s_mean` "reading the prompt", totals average "average of the run", else last request). `requests` drives Recent requests (`decode_tok_s`, or `output_tokens/(decode_ms/1000)` when output >= 2; status from `finish_reason`/`finish` and `error`). Pyroclast returns Prometheus text using the same `llamacpp:*` names (`prompt_tokens_total` counts freshly read tokens, `prompt_tokens_cached_total` cache reuse) so shared parsing/rates/history work unchanged.
- `GET /metrics` for llama.cpp (serve scripts must pass `--metrics`; current `serve-muse.sh`/`serve-minicpm5.sh` already do):
  `llamacpp:*` counters/gauges; parse HELP/TYPE; do not depend on field order; show `--` for missing fields.
- `GET /betelgeuse/telemetry` (BetelgeuseRDNA2 `bel-server`): when present, scopivo uses it instead of `/slots` and `/metrics`, because those task-queued endpoints block during direct-engine generation while telemetry answers immediately. It maps server phase (`prefill`/`decode`) to Reading/Generating, rolling prompt/decode speeds to the live Speed tile, context/progress from `context` and `glimmer`, and `recent_requests` to Recent requests; counters are mapped to the shared `llamacpp:*` names.
- Request timeout around 1s; failures mark disconnected/stale and never block UI keys (collection runs in a goroutine; the UI only reads snapshots).

### 5.2 Slot/State Semantics

- `Idle`: all slots have `is_processing=false`
- `Reading`: `is_processing=true` and `next_token[0].n_decoded == 0` (or the latest active log task is `prompt processing`)
- `Generating`: `is_processing=true` and `n_decoded > 0` (or the active log task is at `n_gen`)
- Context usage: `ctx_used = slot.n_prompt_tokens` (verified: during generation `n_prompt_tokens = cache + processed + n_decoded`; during Reading it is the total prompt)
  - When idle, use `ctx_after` of the most recently completed request (log `release: n_tokens = ...`); otherwise `--`
- Reading progress: `processed / max(1, n_prompt_tokens - n_prompt_tokens_cache)` (do not use the log `progress` percent that counts cache)
- Generating progress: `n_decoded / (n_decoded + n_remain)`, falling back to `params.max_tokens` when absent
- Speed:
  - Generating: latest log `n_gen = N, tg = X t/s, tg_3s = Y t/s`, using `tg_3s` (fall back to `tg` / counter delta)
  - Reading: latest value from log `prompt processing ... / R tokens per second`
  - Idle: `/metrics` lifetime average decode speed
- Keep raw values as fallback for all derived metrics; never present estimates as measurements; label the basis in the UI.
- BetelgeuseRDNA2 overrides state, progress, context and speed from `/betelgeuse/telemetry`: `prefill` maps to Reading, `decode` to Generating, and idle/queued requests to Idle/Queued; progress comes from `glimmer.last_prefill_done` / `last_prompt_tokens`; context from `context.active_tokens` (or the latest request when idle); speed uses rolling/instant prompt TPS while Reading, rolling/instant generation TPS while Generating, and the run average / last request while Idle. Recent requests come from `recent_requests`.
- Strata overrides these formulas from `/metrics` JSON `live`/`totals` (mirroring `strata monitor`'s `overview.py`): state `Error` on engine error, else `Reading` / `Generating`, else `Queued` when `queued > 0`, else `Idle`; progress from `prompt_read`/`prompt_total` or `generated`/`max_tokens`; context from active `prompt_tokens + generated` or the latest request; speed follows the §5.1 live mapping. Strata slots are not required for live state.
- Pyroclast overrides them from `/stats` + `/status`: `/stats` decoding/prompt activity and `/status` busy/phase map to Reading/Generating/Queued/Idle (queued with nothing running maps to Queued); multi-slot `agents` map per-slot state and context (`prompt + written`), while single-slot servers (empty `agents`) derive state, reading progress and context from `/status` plus the front-lane `prompt` tuple, remembering that prompt into generation. Reading speed is freshly read tokens / tuple time; generating speed is the live token/written delta over a ~1.6 s window (steady after ~0.9 s, "now", unavailable before enough samples exist), and Idle speed is the lifetime `/metrics` average or the last request. A single-slot answer joined after prefill began has unknown context until the next request because the prompt total is not exposed; unknown progress/context/speed stays `--` / `unavailable`.

### 5.3 Log Parsing (Per-Request + Live Speed)

- Log path: from readlink of `/proc/<llama-server pid>/fd/1` (model-switch redirects `> "$log"`); on failure fall back to `/tmp/opencode/muse-model.log` / `/tmp/opencode/minicpm5-model.log` (chosen by `--backend` or existing file mtime); can also be set explicitly with `--log`.
- Process discovery: scan `/proc/*/cmdline` for basename `llama-server` or `bel-server` whose `--port <PORT>` matches; for Strata, scan for `.../serve/server.py` whose `--port` matches (default 8095); for Pyroclast, scan for basename `pyroclast` with subcommand `serve` whose comma-separated `--port` list contains the URL port (default `8083,8082`; `ui` and other subcommands do not match). If not found, show only HTTP/hardware portions. Strata does not use the log watcher; its recent requests and live speeds come from `/metrics` JSON. Pyroclast uses the log watcher only for the recent-request history, parsed from its per-answer summary lines (`HH:MM:SSZ [slot] read ... | wrote ... | finish`); its live data still comes from `/stats`, `/status`, and `/metrics`. BetelgeuseRDNA2 uses `/betelgeuse/telemetry` for live state and recent requests, while its `bel-server` log path/process is still discovered.
- Incremental reads: track offset; on startup backfill at most the last ~512 KiB; reset when the log is truncated/replaced; parse by line (buffer partial lines).
- Line format (observed live): time prefix `minutes.seconds.milliseconds.microseconds` (relative to process start), e.g. `10.15.867.473 I slot print_timing: id 0 | task 5028 | ...`; convert to wall-clock time using process start epoch (`/proc/<pid>/stat` starttime + `/proc/stat` btime).
- Parsing rules:
  - `launch_slot_: id S | task T | processing task` -> create task T (slot S, start time)
  - `prompt processing, n_tokens = N, progress = P, t = T s / R tokens per second` -> active prefill speed/progress
  - `n_gen = N, tg = X t/s, tg_3s = Y t/s` -> active decode speed
  - `prompt eval time = A ms / N tokens ( ... , R tokens per second)` -> prompt eval stats
  - `eval time = A ms / N tokens ( ... , R tokens per second)` -> output tokens=N, decode tps=R
  - `total time = A ms / N tokens` -> duration
  - `graphs reused = N` -> graph reuse
  - `slot release: id S | task T | stop processing: n_tokens = C, truncated = 0` -> completion:
    - `ctx_after = C`
    - `output = eval tokens`
    - `prompt_total = max(output, C - output)` (approximate; verified equal to cache+processed+prompt_eval or within 1 token)
    - `reused = max(0, prompt_total - prompt_eval_tokens)`
    - Tasks without an `eval time` record are marked `Stopped`
  - `srv stop: cancel task, id_task = X` -> record cancellation; mark `Stopped` if it matches a task
- History cap: keep the last 200 completed records; only details are stored (no bodies).

### 5.4 Hardware/System Sampling (No Root; Reads sysfs/proc Directly)

- GPU: `/sys/class/drm/card*/device/` (on this machine `card1`, PCI `0000:03:00.0`, driver `amdgpu`)
  - `gpu_busy_percent`, `mem_busy_percent`
  - `mem_info_vram_total/used`, `mem_info_gtt_total/used`
  - `hwmon/hwmon*/temp{1,2,3}_input` + label (edge/junction/mem), `power1_average`, `power1_cap`, `fan1_input`, `fan1_max`, `freq1_input` (sclk), `freq2_input` (mclk), `pp_dpm_fclk` (optional)
  - `current_link_speed/current_link_width/max_link_speed/max_link_width`
- System: `/proc/stat` (total/per-core CPU delta), `/proc/meminfo`, `/proc/loadavg`, `/proc/cpuinfo` (model/physical cores), `/proc/mounts` + `statvfs` (root filesystem), `/proc/diskstats` (root block device read/write delta)
- Process: `/proc/<pid>/status` (VmRSS, Threads), `/proc/<pid>/smaps_rollup` (Pss), `/proc/<pid>/stat` (utime/stime delta), `/proc/<pid>/cmdline`
- Default sampling period 1s; sparklines keep the last 60 points. The first sample has no delta values and shows `--`; CPU/disk/process rates start on the second tick.

## 6. Multi-Engine Integration (Implemented for llama.cpp, BetelgeuseRDNA2, Strata, and Pyroclast)

- The unified `Snapshot` data structure is consumed by the UI (model/state/slots/requests/rates/metrics/hardware/history/log); UI rendering never accesses HTTP, logs, or sysfs directly.
- Collection-layer interface (simple Go interface):
  ```go
  type Source interface {
      Name() string
      Poll(ctx context.Context) (Snapshot, error)
  }
  ```
- Implemented adapters: llama.cpp (log + `/metrics` text), BetelgeuseRDNA2 (`bel-server`, via `/betelgeuse/telemetry` mapped in `betel.go`), Strata (`strata.go` maps `/metrics` JSON into the same Snapshot and shared `llamacpp:*` counter names), and Pyroclast (`pyroclast.go` maps `/stats` + `/status` + Prometheus `/metrics` into the same Snapshot and supports MoE expert-cache display). `Collector` auto-detects the engine per poll from `/health` plus optional telemetry, hot-switches state on engine/model changes, and never needs `--source` flags or per-backend watch scripts.
- Future engines can add another adapter mapping their telemetry into the same Snapshot; the UI/keys/views are reused. No `source` selector is required while detection can be inferred from `/health`.

## 7. Verification Plan (Executed During Implementation)

1. `cd /home/simba/sync/projects/scopivo && go test ./...`: unit tests cover
   - `/metrics` parsing and missing fields (llama.cpp text and Strata JSON mapping/counters)
   - `/slots` state inference (Idle/Reading/Generating/Queued), context/progress formulas
   - log line parsing, task assembly, completion-detail derivation, truncation/rotation
   - Strata live/request mapping (states, progress, speed notes, recent status/error, expert bar, loading)
   - BetelgeuseRDNA2 telemetry mapping (prefill/decode/idle, speed, context/progress, recent requests) and `bel-server` discovery, plus engine label/switching
   - Pyroclast `/stats` + `/status` mapping (single/multi-slot, reading/generating/queued/idle, progress, live context fill/decode speed for thinking and regular tokens, metrics rates, log recent-request history/fallback, request-boundary resets, loading 503, missing endpoints) and `pyroclast serve` discovery, plus engine label/switching
   - hardware sysfs/proc parsing (fixtures) and Strata process discovery
   - JSON snapshot structure and never-fabricate-0 behavior
   - engine/model auto-detection and hot switching with runtime-state reset
2. Real service (muse / BetelgeuseRDNA2 live on 8081 during initial implementation; Pyroclast live on 8081 on 2026-12-30; no live Strata backend was running):
   - compare `scopivo --url http://127.0.0.1:8081 --once` and `--json` fields against `curl /props /betelgeuse/telemetry` live values (`/slots` and `/metrics` block during generation);
   - llama.cpp behavior verified with fixtures and regression tests (source `llamacpp`, `LLAMA.CPP` title, log-derived requests/speeds);
   - Strata verified with fixtures matching Control 0.1.96 shapes (`/health`, `/props`, `/slots`, `/metrics` JSON) in unit tests; live Strata run was not possible without switching the shared backend;
   - Pyroclast verified with fixtures matching its server schema (`/health` ready/loading, `/props`, `/stats`, `/status`, `/metrics` text) in unit tests, and live on port 8081 against `pyroclast serve` (telemetry, recent-request log history, and fallback).
3. TUI pseudo-terminal capture (pty, 80x24 and 120x36):
   - Overview-only screenshot checks: title/tab row/divider, Model state progress bar, 8 tiles + sparklines, 3 bars, Recent requests table, bottom keys; no garbling/truncation/overflow.
   - Keys: `Space` freeze/resume, `r` refresh, `t` theme, `?` help, `q` quit, `↑/↓` scroll recent table; resize (wide -> narrow, short) does not crash.
   - Direct execution: `scopivo` stays running through loading/disconnected and hot-switches engine/model; `model-switch.sh` changes never require restarting the TUI.
4. Script/config verification: `go test ./...`, `gofmt -l .`, `go vet ./...`, `go build`, `git diff --check`; backup/rollback files present.

## 8. Change List, Backups, and Rollback

- Standalone project `/home/simba/sync/projects/scopivo/`: Go sources (`collect.go`, `strata.go`, `betel.go`, `pyroclast.go`, `logwatch.go`, `types.go`, `overview_*.go`, `main.go`), tests (`strata_test.go`, `betel_test.go`, `pyroclast_test.go`, `collect_test.go`, `ui_test.go`, `hardware_test.go`), `README.md`, `SCOPIVO.md`, `go build` output `scopivo`.
- qwen4 repo: `monitor.sh` deleted (retired in favor of running `scopivo` directly); `README.md` current status and `DEPLOY.md` §4.20 monitor/rollback rows synced; `serve-muse.sh`/`serve-minicpm5.sh` comment mentions `scopivo`; `CHANGELOG.md` records previous/new values, backup, rollback, activation conditions, and verification.
- Backups (2026-12-27, before dropping `monitor.sh`): `/tmp/opencode/before-drop-monitor-sh-20261227/{qwen4/{monitor.sh,CHANGELOG.md,DEPLOY.md,README.md,serve-muse.sh,serve-minicpm5.sh},scopivo/{README.md,SCOPIVO.md}}`. Earlier change backups remain under `/tmp/opencode/before-strata-monitor-20261227/`; Phase 1 backups under `/tmp/opencode/*.bak.before-llama-tui-20261227`.
- Rollback: copy the matching backup back; restoring `monitor.sh` returns to the wrapper script, and the standalone project directory can be kept or removed entirely. Rebuild `scopivo` after reverting Go sources.
- Activation: run `scopivo --url http://127.0.0.1:8081` directly; scopivo auto-detects the running engine/model, so no backend restart is required and current sessions are unaffected.

## 9. Milestones

1. Design document (this file)
2. Go module initialization + data collection (HTTP/log/hardware needed by Overview) + `--once/--json` + unit tests
3. Bubble Tea **Overview single view** + keys/theme/scroll + pty screenshot verification
4. Unify all backends on direct `scopivo` (retire `monitor.sh`), sync docs/CHANGELOG (done 2026-12-27)
5. Strata adapter (HTTP `/metrics` JSON, `/props`, `/slots`, auto-detect/hot switch) into the same Overview (done 2026-12-27; live verification pending because no Strata backend was running)
6. BetelgeuseRDNA2 adapter (HTTP `/betelgeuse/telemetry`, `bel-server` process discovery, `BETELGEUSE` title, auto-detect/hot switch) into the same Overview (done 2026-12-28)
7. Pyroclast adapter (HTTP `/stats` + `/status` + `/metrics`, log recent-request history with `/stats.last` fallback, `pyroclast serve` process discovery, `PYROCLAST` title, expert-cache display, auto-detect/hot switch) into the same Overview (done 2026-12-30; live-verified on 8081)
8. Later: the other five views (Serving / Requests / Engine / Hardware / Logs); additional engines plug into the same Snapshot contract
