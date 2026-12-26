# Scopivo

A terminal TUI for monitoring local LLM inference backends: Phase 1 integrates llama.cpp (muse / minicpm5, etc.), with Strata and other engines planned next. The layout aligns with the `strata monitor` Overview.

Phase 1 implements only Overview (view 1); see `SCOPIVO.md` for the design and future plans.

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
| `--url` | `http://127.0.0.1:8081` | llama.cpp server URL |
| `--log` | auto-detected | llama-server log; defaults to `/proc/<pid>/fd/1` or `/tmp/opencode/{muse,minicpm5}-model.log` |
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

- HTTP: `/health`, `/props`, `/slots`, `/metrics` (1.2s timeout, direct connection, no proxy).
- Log: incrementally tail the llama-server log and parse task speeds and release records; `print_timing` prefixes are converted from process start time into `minutes.seconds.milliseconds.microseconds`.
- Hardware: sysfs `/sys/class/drm/card*/device` (GPU, VRAM, temperature, power, PCIe link) + `/proc` (CPU, memory, disk, process). The first hardware sample has no CPU/disk delta and shows `--`; rates appear from the second poll onward (no pre-warm before startup).
- Missing data always shows `--` / `unavailable`; never fabricate 0. PCIe shows only the link (e.g. `Gen4 x16`), with `-- MB/s` when throughput is unavailable.
- Window width `<70` or height `<22` switches to the compact layout (mini tiles + condensed table/footer); when very narrow, Recent requests columns are dropped by priority while the footer keeps the quit hint.

## Tests

```bash
go test ./...
gofmt -l .
go vet ./...
```

Covers metrics parsing/rates, log parsing/truncation/rotation/backfill, hardware sysfs/deltas, state derivation (Reading/Generating/Queued/Idle/Error)/stale and disconnected/loading, layout width/height constraints/compact/ASCII/theme/scroll/keys.
