# Scopivo

A terminal TUI for monitoring local LLM inference backends: supports llama.cpp (muse / minicpm5), BetelgeuseRDNA2 (`bel-server`, e.g. muse-glimmer), Strata (qwen4 / nemochonk), and Pyroclast (muse / qwen4 / gemma / nemochonk). The engine and model are detected automatically per poll, and switching engines or models hot-reloads the view. The title bar shows the detected engine name (`LLAMA.CPP`, `BETELGEUSE`, `STRATA`, or `PYROCLAST`). The layout aligns with the `strata monitor` Overview.

Current scope implements only Overview (view 1); see `SCOPIVO.md` for the design and future plans, and `CHANGELOG.md` for release history.

## Platforms and Releases

| Platform | Status | Notes |
| --- | --- | --- |
| Linux x86-64 (`linux-amd64`) | Supported | Full telemetry, log/process discovery, and hardware sampling. |
| Linux ARM64 (`linux-arm64`) | Supported | Same feature set, built as a static binary. |
| macOS | Not supported | Compiles, but hardware sampling and `/proc`-based process/log discovery are unavailable. |
| Windows | Not supported | Requires Unix-only APIs and Linux `/proc`/`/sys` telemetry. |

GitHub Releases publish static Linux binaries for every `v*` tag:

- `scopivo-linux-amd64`
- `scopivo-linux-arm64`
- `SHA256SUMS`

Download the binary for your architecture from [Releases](https://github.com/cphotor/scopivo/releases/latest), then verify and run it:

```bash
chmod +x scopivo-linux-amd64
./scopivo-linux-amd64 --version
```

The release tag must match the version in `main.go` (`v0.1.2` for `0.1.2`); the workflow rejects mismatched tags.

## Build

```bash
cd /home/simba/sync/projects/scopivo
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o scopivo .
```

Requires Go 1.27+; dependencies are Bubble Tea v1.3.11 and Lip Gloss v1.1.1.

## Run

```bash
./scopivo --url http://127.0.0.1:8081
./scopivo --url http://127.0.0.1:8081 --once   # one-shot plain-text snapshot
./scopivo --url http://127.0.0.1:8081 --json   # one-shot JSON snapshot
./scopivo --version
```

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--url` | `http://127.0.0.1:8081` | engine server URL (llama.cpp, BetelgeuseRDNA2, Strata, or Pyroclast, auto-detected) |
| `--log` | auto-detected | llama-server / bel-server / Pyroclast log; defaults to `/proc/<pid>/fd/1` (llama.cpp falls back to `/tmp/opencode/{muse,minicpm5}-model.log`; Strata reads HTTP telemetry instead) |
| `--interval` | `1s` | poll interval |
| `--once` | | print one plain-text Overview and exit |
| `--json` | | print one JSON `Snapshot` and exit |
| `--theme` | `dark` | `dark` or `light` |
| `--glyphs` | `unicode` | `unicode` or `ascii` |
| `--no-color` | | disable ANSI colors in the TUI |
| `--version` | | print the version |

### Keys

| Key | Action |
| --- | --- |
| `Space` | freeze / resume automatic refresh (while frozen, `r` still performs one manual fetch and the marker stays `[FROZEN]`) |
| `r` | refresh now |
| `t` | toggle dark / light theme |
| `?` or `Esc` | show / hide key help |
| `↑`/`↓`, `k`/`j`, `PgUp`/`PgDn`, `Home`/`End` | scroll the Recent requests list |
| `q` / `Ctrl+C` | quit |

## Data Sources and Display Principles

- HTTP: `/health`, `/props`, `/metrics`, llama.cpp/Strata `/slots`, optional `/betelgeuse/telemetry`, and Pyroclast `/stats` + `/status` (1.2s timeout, direct connection, no proxy).
  - Engine detection: `/health` having `engine:"pyroclast"` selects Pyroclast first (a 503 `status:"loading"` reply maps to the loading state); otherwise `/health` having `service:"strata"` / `loaded` / `model` selects Strata (a Strata `loaded:false` reply maps to the loading state); a valid `/betelgeuse/telemetry` response selects BetelgeuseRDNA2; otherwise a llama.cpp `/health` reply with `status:"ok"` selects llama.cpp.
  - llama.cpp: `/metrics` Prometheus text plus `/props` and `/slots`; recent requests and active speeds come from the log.
  - BetelgeuseRDNA2 (`bel-server`): `/betelgeuse/telemetry` answers immediately even while generation blocks `/slots` and `/metrics`; live state/phase, prompt/decode speed, context, progress and recent requests come from telemetry (mapped into the same Snapshot and `llamacpp:*` counters).
  - Strata: `/metrics` JSON (`engine`, `live`, `requests`, `totals`) for live state/progress/speed/recent requests and expert-cache facts, mapped into the same Snapshot and shared `llamacpp:*` counter names so rates and history work unchanged; `Experts in VRAM` replaces `Slot busy`, and the VRAM tile shows cached experts.
  - Pyroclast: `/stats` and `/status` drive live state, reading progress, context fill and per-slot state (`/slots` is not required; single-slot servers omit `agents` and fall back to `/status` plus the front-lane `prompt` tuple). Reading speed comes from the prompt tuple; during generation, context fill combines the current prompt with generated tokens and live decode speed comes from token/written deltas over a short window, including thinking tokens. Recent requests come from the engine's completion log lines with timestamps, status, tokens, speed and duration; when no log is available they fall back to the latest completed request from `/stats.last` with unknown time/status shown as `--`. `/health` supplies version, model, max context and expert-cache facts; Prometheus `/metrics` (`llamacpp:*` names) drives shared rates, history and the idle lifetime average. `Experts in VRAM` replaces `Slot busy` for MoE models; unknown values stay `--`.
- Log: incrementally tail the llama-server / `bel-server` log and parse task speeds and release records; `print_timing` prefixes are converted from process start time into `minutes.seconds.milliseconds.microseconds`. Process discovery recognizes both `llama-server` and `bel-server`. Strata does not need a log; its process is discovered via `/proc/*/cmdline` (`serve/server.py`). Pyroclast uses its log (discovered from `pyroclast serve` via `/proc/*/cmdline`, matching comma-separated `--port` values, default `8083,8082`) only for the recent-request history; its live telemetry still comes from `/stats`, `/status`, and `/metrics`.
- Switching: when the engine or model changes, runtime state (log watcher, watched PID, history, interval rates, last snapshot) resets automatically, and the title bar name follows the detected engine (`LLAMA.CPP` / `BETELGEUSE` / `STRATA` / `PYROCLAST`). Run `scopivo` directly as the long-lived monitor: it stays up while the backend is loading or stopped (showing `[LOADING]` / `[DISCONNECTED]`) and switches engines/models on its own, so no external watch loop is needed.
- Hardware: sysfs `/sys/class/drm/card*/device` (GPU, VRAM, temperature, power, PCIe link) + `/proc` (CPU, memory, disk, process). The first hardware sample has no CPU/disk delta and shows `--`; rates appear from the second poll onward (no pre-warm before startup).
- Missing data always shows `--` / `unavailable`; never fabricate 0. PCIe shows only the link (e.g. `Gen4 x16`), with `-- MB/s` when throughput is unavailable.
- Window width `<70` or height `<22` switches to the compact layout (mini tiles + condensed table/footer); when very narrow, Recent requests columns are dropped by priority while the footer keeps the quit hint.

## License

MIT — see [`LICENSE`](LICENSE).

## Tests

```bash
go test ./...
gofmt -l .
go vet ./...
```

Covers metrics parsing/rates, log parsing/truncation/rotation/backfill, hardware sysfs/deltas, state derivation (Reading/Generating/Queued/Idle/Error)/stale and disconnected/loading, Strata `/metrics` JSON mapping and process discovery, Betelgeuse telemetry mapping and `bel-server` discovery, Pyroclast `/stats` + `/status` mapping (including live context/speed and multi-slot deltas), loading, expert bar, log recent-request parsing/fallback and `pyroclast serve` discovery, engine/model auto-detection and hot switching, layout width/height constraints/compact/ASCII/theme/scroll/keys.
