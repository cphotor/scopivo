# Scopivo Design (SCOPIVO)

> Project name is **Scopivo** (command `scopivo`); Phase 1 implements the llama.cpp Overview, with Strata and other engines planned next.

Date: 2026-12-27 (design; Phase 1 implemented, `monitor.sh` integration pending)
Goal: provide a complete, terminal TUI for llama.cpp backends (muse / minicpm5, etc.) whose layout and operation match `strata monitor`;
get llama.cpp right first, keep the data layer ready for multi-engine adapters, and later plug Strata and other engines into the same UI.

> **Scope note (confirmed by the user on 2026-12-27)**: Phase 1 **implements only Overview (view 1)**, completing its data collection, layout/colors, keys, and `monitor.sh` integration;
> Serving / Requests / Engine / Hardware / Logs (§4.3–§4.7) and multi-engine integration (§6) remain future design and are not implemented in this phase.
> Data structures and log parsing are prepared for future views, but the UI renders only Overview.

## 1. Background and Problem

- Currently `./monitor.sh` runs `mtop -llamacpp ...` (`~/.local/bin/mtop` v1.9.0) for `muse` / `minicpm5`.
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
  collect.go                # sampler: HTTP + log + sysfs/proc -> Snapshot
  logwatch.go               # incremental llama-server log parsing
  hardware.go               # GPU/CPU/RAM/disk/process
  ui.go                     # Bubble Tea Model / view rendering
  *_test.go                 # unit tests
  scopivo                   # go build output (binary)

/home/simba/sync/projects/qwen4/           # integration only (left untouched until Phase 1 is done)
  monitor.sh                # muse/minicpm5 branches call the scopivo binary
```

- Build: run from `/home/simba/sync/projects/scopivo`
  `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o scopivo .`
- Run:
  - `scopivo --url http://127.0.0.1:8081` (TUI; press `q` to quit)
  - `scopivo --url ... --once` (one-shot human-readable snapshot)
  - `scopivo --url ... --json` (one-shot machine-readable snapshot for tests/tools)
  - Optional: `--log PATH` (defaults to auto-detecting from llama-server's `/proc/<pid>/fd/1`), `--interval 1s`, `--theme dark|light`, `--glyphs unicode|ascii`, `--no-color`, `--version`
- `monitor.sh` only changes the `muse|minicpm5` branches (at integration time):
  ```bash
  SCOPIVO_BIN="${SCOPIVO_BIN:-/home/simba/sync/projects/scopivo/scopivo}"
  "$SCOPIVO_BIN" --url "http://127.0.0.1:${PORT}" & pid=$!
  ```
  Keep the existing watch loop, kill-old/start-new on backend changes, and terminal restoration logic; if the binary is missing, print a build hint and fail.
- Keep `mtop` installed as a temporary fallback; rollback only requires restoring `monitor.sh`.

## 4. UI Design (Aligned with Strata monitor)

### 4.1 Shared Frame

- Alternate-screen TUI; `q`/`Ctrl+C` quits; on signal/exit perform the equivalent of `endwin` (Bubble Tea restores the altscreen automatically).
- Top title bar: `LLAMA.CPP  <View>` + connection URL (`http://127.0.0.1:8081`) + status marker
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
   - `Slot busy` (replaces Strata's Experts bar): busy slots / total slots, with the current slot number.
   - `System RAM`: used / total (GiB).
4. **Recent requests table on the right** (same column names as Strata):
   - Wide columns: `TIME  STATUS  PROMPT  REUSED  OUTPUT  TOK/S  DURATION`
   - Narrow columns: `TIME  STATE  IN  OUT  TOK/S  TOOK` (trimmed using Strata's narrow-screen strategy)
   - Row source: completed records from llama-server's `print_timing` log lines (see §5.3); status labels `Done` / `Stopped`.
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

- `GET /health`: `{"status":"ok"}` (llama.cpp `status`, no model fields)
- `GET /props`: model alias, ftype, path, build_info, total_slots, modalities, `default_generation_settings { n_ctx, params }`, chat_template_caps
- `GET /slots`: array of slots; key fields:
  `id`, `is_processing`, `id_task`, `n_ctx`, `n_prompt_tokens`, `n_prompt_tokens_processed`, `n_prompt_tokens_cache`, `params`, `next_token[{has_next_token,n_remain,n_decoded}]`
- `GET /metrics` (serve scripts must pass `--metrics`; current `serve-muse.sh`/`serve-minicpm5.sh` already do):
  `llamacpp:*` counters/gauges; parse HELP/TYPE; do not depend on field order; show `--` for missing fields.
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

### 5.3 Log Parsing (Per-Request + Live Speed)

- Log path: from readlink of `/proc/<llama-server pid>/fd/1` (model-switch redirects `> "$log"`); on failure fall back to `/tmp/opencode/muse-model.log` / `/tmp/opencode/minicpm5-model.log` (chosen by `--backend` or existing file mtime); can also be set explicitly with `--log`.
- Process discovery: scan `/proc/*/cmdline` for basename `llama-server` whose `--port <PORT>` matches; if not found, show only HTTP/hardware portions.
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

## 6. Future Multi-Engine Integration (Reserved; Avoid Premature Abstraction)

- First define the unified `Snapshot` data structure consumed by the UI (model/state/slots/requests/rates/metrics/hardware/history/log); UI rendering never accesses HTTP, logs, or sysfs directly.
- Collection-layer interface (simple Go interface):
  ```go
  type Source interface {
      Name() string
      Poll(ctx context.Context) (Snapshot, error)
  }
  ```
- For now implement only `llamacppSource`; future engines (Strata / others) add a directory/adapter that maps their data (e.g. Strata `monitor --json` telemetry or HTTP `/metrics`) into the same Snapshot; the UI/keys/views are reused.
- Do not build a `source` selector or multi-backend hot switching in this phase; define `--source` or pass args from `monitor.sh` when the second engine is integrated.

## 7. Verification Plan (Executed During Implementation)

1. `cd /home/simba/sync/projects/scopivo && go test ./...`: unit tests cover
   - `/metrics` parsing and missing fields
   - `/slots` state inference (Idle/Reading/Generating/Queued), context/progress formulas
   - log line parsing, task assembly, completion-detail derivation, truncation/rotation
   - hardware sysfs/proc parsing (fixtures)
   - JSON snapshot structure and never-fabricate-0 behavior
2. Real service (muse currently on 8081):
   - compare `scopivo --url http://127.0.0.1:8081 --once` and `--json` fields against `curl /props /slots /metrics` live values;
   - inspect `go build` output (`-trimpath -ldflags="-s -w"`, confirm static/dynamic linking with `file`).
3. TUI pseudo-terminal capture (pty, 80x24 and 120x36):
   - Overview-only screenshot checks: title/tab row/divider, Model state progress bar, 8 tiles + sparklines, 3 bars, Recent requests table, bottom keys; no garbling/truncation/overflow.
   - Keys: `Space` freeze/resume, `r` refresh, `t` theme, `?` help, `q` quit, `↑/↓` scroll recent table; resize (wide -> narrow, short) does not crash.
   - Integration with server `monitor.sh`: `muse` branch dispatches to `scopivo`; old process exits and terminal is restored when the backend switches to loading/stopped; stub tests do not depend on the real backend.
4. Script/config verification: `bash -n monitor.sh`, `git diff --check`; check backup/rollback files.

## 8. Change List, Backups, and Rollback (At Implementation Time)

- Add (standalone project `/home/simba/sync/projects/scopivo/`): Go sources, go.mod/go.sum, tests, short README, `go build` output `scopivo`.
- Modify (qwen4 repo, at integration time): `monitor.sh` (muse/minicpm5 branches call `scopivo/scopivo`; sync header comments/dependency notes); `DEPLOY.md` §4.20 current configuration reference, `README.md` current status; `serve-muse.sh`/`serve-minicpm5.sh` header comments mentioning mtop; add a new entry at the top of `CHANGELOG.md` (record previous/new values, backup, rollback, activation conditions, verification).
- Backup convention (qwen4 side): `/tmp/opencode/<file>.bak.before-llama-tui-20261227` (already backed up `monitor.sh`, `CHANGELOG.md`, `DEPLOY.md`, `README.md`, `serve-muse.sh`, `serve-minicpm5.sh`).
- Rollback: `cp` the matching backup; restoring `monitor.sh` returns to `mtop`; the standalone project directory can be kept or removed entirely.
- Activation: the next `./monitor.sh` launch uses the new script; `--metrics` is already a startup flag, so no backend restart or impact on current sessions. Leave the Strata side of `monitor.sh` untouched.

## 9. Milestones

1. Design document (this file)
2. Go module initialization + data collection (HTTP/log/hardware needed by Overview) + `--once/--json` + unit tests
3. Bubble Tea **Overview single view** + keys/theme/scroll + pty screenshot verification
4. Integrate `monitor.sh`, keep `mtop` fallback branch, sync docs/CHANGELOG
5. Later (not in this phase): the other five views (Serving / Requests / Engine / Hardware / Logs); Strata/other engine adapters into the same UI
