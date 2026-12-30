# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses its initial release tag (`0.1.0`) as the version baseline.

## [0.1.2] - 2026-12-30

### Added

- GitHub Actions release workflow that builds static Linux x86-64 and ARM64 binaries for `v*` tags and publishes them to GitHub Releases with a SHA-256 checksum file; README documents supported platforms and release downloads.

### Changed

- Pyroclast Overview now shows a scrollable history of recent requests with timestamps, status, tokens, speed and duration from the engine completion log, falling back to the latest request from `/stats` when no log is available.
- Pyroclast Overview now shows live context fill and prompt/generation speed while a request is running, including thinking tokens and single-slot servers, instead of waiting for the request to finish; values that are not known yet stay unavailable.

## [0.1.1] - 2026-12-30

### Added

- Pyroclast engine support: `/health` detection (including HTTP 503 loading), `/stats` + `/status` live telemetry mapping, `/metrics` rates and history, single- and multi-slot state, latest completed request from `/stats.last`, MoE expert-cache display, `pyroclast serve` process discovery with comma-separated ports, and the `PYROCLAST` title label.
- GitHub Actions CI workflow running `gofmt`, `go vet`, `go test`, and `go build`.
- Strata engine support: `/metrics` JSON mapping into the shared Snapshot and `llamacpp:*` counter names, expert-cache bar and VRAM subtitle, process discovery, `STRATA` title label, auto-detection, and hot switching.
- BetelgeuseRDNA2 engine support: `/betelgeuse/telemetry` live state/progress/context/speed mapping, recent requests, `bel-server` process discovery, `BETELGEUSE` title label, auto-detection, and hot switching.
- MIT `LICENSE`.
- `CHANGELOG.md`.
- Unit tests for Strata, BetelgeuseRDNA2, and Pyroclast adapters, detection, hot switching, loading states, layout, and process discovery.

### Changed

- Run `scopivo` directly as the long-lived monitor; the `monitor.sh` wrapper is retired.
- `--url` and `--log` help text and documentation now cover all supported engines.
- README HTTP/endpoint documentation reflects each engine's actual telemetry sources and Pyroclast's `/stats.last` recent request.

## [0.1.0] - 2026-12-27

### Added

- Initial release: llama.cpp Overview monitor TUI with automatic engine/model detection, shared `Snapshot` data model, and hot switching.
- HTTP collection (`/health`, `/props`, `/slots`, `/metrics`), llama-server log parsing, and hardware sampling from sysfs/proc for GPU, CPU, RAM, disk, and process metrics.
- Overview layout aligned with `strata monitor`: model state, tiles and sparklines, context/slot/RAM bars, recent requests table, compact/ASCII/theme rendering, and key handling.
- One-shot `--once` plain-text and `--json` snapshot output.
- Unit tests for metrics, log parsing, hardware, state derivation, UI layout, and keys.
- Project documentation, renamed to `scopivo`, with English documentation.
