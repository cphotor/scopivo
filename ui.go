package main

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type tickMsg time.Time

type pollMsg struct {
	snap Snapshot
}

type uiModel struct {
	collector  *Collector
	cfg        Config
	snap       Snapshot
	width      int
	height     int
	frozen     bool
	showHelp   bool
	theme      string
	glyphs     string
	color      bool
	scroll     int
	polling    bool
	manualPoll bool
}

func newUIModel(collector *Collector, cfg Config, snap Snapshot, theme, glyphs string, color bool) uiModel {
	return uiModel{
		collector: collector,
		cfg:       cfg,
		snap:      snap,
		width:     100,
		height:    30,
		theme:     theme,
		glyphs:    glyphs,
		color:     color,
	}
}

func tickCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func pollCmd(c *Collector) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		snap, _ := c.Poll(ctx)
		return pollMsg{snap: snap}
	}
}

func (m uiModel) Init() tea.Cmd {
	return tickCmd(m.cfg.Interval)
}

func (m *uiModel) maxScroll() int {
	rows := computeRecentRows(m.width, m.height, m.showHelp, m.glyphs)
	total := len(m.snap.Recent)
	if rows < 1 {
		return 0
	}
	maxOff := total - rows
	if maxOff < 0 {
		maxOff = 0
	}
	return maxOff
}

func (m *uiModel) clampScroll() {
	if maxOff := m.maxScroll(); m.scroll > maxOff {
		m.scroll = maxOff
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}

func (m uiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.clampScroll()
		return m, nil
	case tickMsg:
		if !m.frozen && !m.polling {
			m.polling = true
			m.manualPoll = false
			return m, tea.Batch(pollCmd(m.collector), tickCmd(m.cfg.Interval))
		}
		return m, tickCmd(m.cfg.Interval)
	case pollMsg:
		m.polling = false
		if !m.frozen || m.manualPoll {
			m.snap = msg.snap
			m.clampScroll()
		}
		m.manualPoll = false
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case " ":
			m.frozen = !m.frozen
			if !m.frozen && !m.polling {
				m.polling = true
				m.manualPoll = false
				return m, pollCmd(m.collector)
			}
			return m, nil
		case "r":
			if !m.polling {
				m.polling = true
				m.manualPoll = true
				return m, pollCmd(m.collector)
			}
			return m, nil
		case "t":
			if m.theme == "light" {
				m.theme = "dark"
			} else {
				m.theme = "light"
			}
			return m, nil
		case "?":
			m.showHelp = !m.showHelp
			m.clampScroll()
			return m, nil
		case "esc":
			if m.showHelp {
				m.showHelp = false
				m.clampScroll()
			}
			return m, nil
		case "up", "k":
			m.scroll--
			m.clampScroll()
			return m, nil
		case "down", "j":
			m.scroll++
			m.clampScroll()
			return m, nil
		case "pgup":
			rows := computeRecentRows(m.width, m.height, m.showHelp, m.glyphs)
			if rows < 1 {
				rows = 1
			}
			m.scroll -= rows
			m.clampScroll()
			return m, nil
		case "pgdown":
			rows := computeRecentRows(m.width, m.height, m.showHelp, m.glyphs)
			if rows < 1 {
				rows = 1
			}
			m.scroll += rows
			m.clampScroll()
			return m, nil
		case "home":
			m.scroll = 0
			return m, nil
		case "end":
			m.scroll = m.maxScroll()
			return m, nil
		}
	}
	return m, nil
}

func (m uiModel) View() string {
	now := float64(time.Now().UnixNano()) / 1e9
	opts := renderOptions{
		width:    m.width,
		height:   m.height,
		theme:    m.theme,
		glyphs:   m.glyphs,
		color:    m.color,
		frozen:   m.frozen,
		showHelp: m.showHelp,
		scroll:   m.scroll,
		now:      now,
	}
	lines := renderLines(m.snap, opts)
	if m.height > 0 && len(lines) < m.height {
		p := painter{th: themeByName(m.theme), color: m.color}
		blank := p.pad("", m.width)
		for len(lines) < m.height {
			lines = append(lines, blank)
		}
	}
	return strings.Join(lines, "\n")
}
