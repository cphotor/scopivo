package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const version = "0.1.1"

func main() {
	fs := flag.NewFlagSet("scopivo", flag.ContinueOnError)
	urlFlag := fs.String("url", "http://127.0.0.1:8081", "engine server base URL (llama.cpp, BetelgeuseRDNA2, Strata, or Pyroclast, auto-detected)")
	logFlag := fs.String("log", "", "llama-server / bel-server log path (default: auto-detect from process; Strata and Pyroclast use HTTP telemetry)")
	interval := fs.Duration("interval", time.Second, "poll interval")
	once := fs.Bool("once", false, "print one plain-text snapshot and exit")
	asJSON := fs.Bool("json", false, "print one JSON snapshot and exit")
	theme := fs.String("theme", "dark", "color theme: dark or light")
	glyphs := fs.String("glyphs", "unicode", "glyph set: unicode or ascii")
	noColor := fs.Bool("no-color", false, "disable ANSI colors")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("scopivo " + version)
		return
	}
	if *theme != "dark" && *theme != "light" {
		fmt.Fprintf(os.Stderr, "scopivo: --theme must be dark or light\n")
		os.Exit(2)
	}
	if *glyphs != "unicode" && *glyphs != "ascii" {
		fmt.Fprintf(os.Stderr, "scopivo: --glyphs must be unicode or ascii\n")
		os.Exit(2)
	}
	if *interval <= 0 {
		*interval = time.Second
	}
	u := strings.TrimSpace(*urlFlag)
	if !strings.Contains(u, "://") {
		u = "http://" + u
	}
	cfg := Config{URL: u, LogPath: *logFlag, Interval: *interval}
	collector := NewCollector(cfg)

	if *asJSON || *once {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		snap, _ := collector.Poll(ctx)
		cancel()
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(snap); err != nil {
				fmt.Fprintf(os.Stderr, "scopivo: %v\n", err)
				os.Exit(1)
			}
			return
		}
		opts := renderOptions{width: 110, height: 36, theme: *theme, glyphs: *glyphs, color: false}
		fmt.Println(renderPlainText(snap, opts))
		return
	}

	initCtx, initCancel := context.WithTimeout(context.Background(), 3*time.Second)
	initial, _ := collector.Poll(initCtx)
	initCancel()
	model := newUIModel(collector, cfg, initial, *theme, *glyphs, !*noColor)
	p := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "scopivo: %v\n", err)
		os.Exit(1)
	}
}
