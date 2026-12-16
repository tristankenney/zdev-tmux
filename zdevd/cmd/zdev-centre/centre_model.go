package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristankenney/zdev/zdevd/internal/dayview"
	"github.com/tristankenney/zdev/zdevd/internal/proto"
)

const (
	snapPollInterval   = 3 * time.Second
	digestPollInterval = 60 * time.Second
)

type centreKeys struct {
	Up, Down, Jump, Quit key.Binding
}

func newCentreKeys() centreKeys {
	return centreKeys{
		Up:   key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down: key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Jump: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "go to initiative")),
		Quit: key.NewBinding(key.WithKeys("q", "esc", "ctrl+c"), key.WithHelp("q", "close")),
	}
}

type snapMsg struct {
	snap *proto.Snapshot
	err  error
}

type digestMsg struct {
	d   *dayview.Digest
	err error
}

type snapTickMsg struct{}
type digestTickMsg struct{}

type centreModel struct {
	ctx  context.Context
	keys centreKeys

	snap   *proto.Snapshot
	dig    *dayview.Digest
	digErr error
	// cachePath holds the last digest so the popup opens with it instead
	// of a blank focus panel; the digest takes ~2s to collect. Empty
	// disables the cache.
	cachePath string
	rows      []dayview.Row
	cursor    int

	width, height int

	nowFn    func() int64
	pollFn   func(ctx context.Context) (*proto.Snapshot, error)
	digestFn func(ctx context.Context) (*dayview.Digest, error)
	jumpFn   func(target jumpTarget) error
	tickFn   func(d time.Duration, msg tea.Msg) tea.Cmd
}

// jumpTarget is either a live session to switch to, or an initiative with
// no live home session, which `zdev <name>` creates and switches to.
type jumpTarget struct {
	Session    string
	Initiative string
}

func newCentreModel(ctx context.Context, socketPath string, snap *proto.Snapshot) *centreModel {
	m := &centreModel{
		ctx:    ctx,
		keys:   newCentreKeys(),
		snap:   snap,
		width:  120,
		height: 30,
		nowFn:  func() int64 { return time.Now().Unix() },
		pollFn: func(ctx context.Context) (*proto.Snapshot, error) { return pollSnapshot(ctx, socketPath) },
		digestFn: func(ctx context.Context) (*dayview.Digest, error) {
			dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			out, err := exec.CommandContext(dctx, "zdev-show", "initiatives", "--json", "--no-members").Output()
			if err != nil {
				return nil, err
			}
			return dayview.ParseDigest(out)
		},
		jumpFn: func(t jumpTarget) error {
			if t.Session != "" {
				return exec.Command("tmux", "switch-client", "-t", "="+proto.SessionKey(t.Session)).Run()
			}
			return exec.Command("zdev", t.Initiative).Run()
		},
		tickFn: func(d time.Duration, msg tea.Msg) tea.Cmd {
			return tea.Tick(d, func(time.Time) tea.Msg { return msg })
		},
	}
	return m
}

func (m *centreModel) Init() tea.Cmd {
	return tea.Batch(m.loadDigest(), m.tickFn(snapPollInterval, snapTickMsg{}))
}

func (m *centreModel) loadDigest() tea.Cmd {
	ctx, fn := m.ctx, m.digestFn
	return func() tea.Msg {
		d, err := fn(ctx)
		return digestMsg{d: d, err: err}
	}
}

func (m *centreModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case snapTickMsg:
		ctx, fn := m.ctx, m.pollFn
		return m, tea.Batch(
			func() tea.Msg { s, err := fn(ctx); return snapMsg{snap: s, err: err} },
			m.tickFn(snapPollInterval, snapTickMsg{}),
		)

	case digestTickMsg:
		return m, m.loadDigest()

	case snapMsg:
		if msg.err == nil && msg.snap != nil && msg.snap.Schema == proto.SchemaVersion {
			m.snap = msg.snap
			m.recompute()
		}
		return m, nil

	case digestMsg:
		if msg.err != nil {
			m.digErr = msg.err
		} else {
			m.dig, m.digErr = msg.d, nil
			m.recompute()
			m.saveDigest()
		}
		return m, m.tickFn(digestPollInterval, digestTickMsg{})
	}
	return m, nil
}

func (m *centreModel) recompute() {
	selected := ""
	if m.cursor < len(m.rows) {
		selected = m.rows[m.cursor].Name
	}
	m.rows = dayview.BuildRows(m.dig, m.snap)
	m.cursor = 0
	for i, r := range m.rows {
		if r.Name == selected {
			m.cursor = i
			break
		}
	}
}

func (m *centreModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case key.Matches(msg, m.keys.Down):
		if m.cursor < len(m.rows)-1 {
			m.cursor++
		}
		return m, nil
	case key.Matches(msg, m.keys.Jump):
		if m.cursor >= len(m.rows) {
			return m, nil
		}
		return m, m.jumpCmd(initiativeTarget(m.rows[m.cursor]))
	}
	if n := sessionDigit(msg); n > 0 && m.cursor < len(m.rows) {
		sessions := m.rows[m.cursor].Sessions
		if n <= len(sessions) {
			return m, m.jumpCmd(jumpTarget{Session: sessions[n-1].Name})
		}
	}
	return m, nil
}

// initiativeTarget prefers the live home session; failing that, the
// initiative's most demanding live session; failing that, `zdev <name>`.
func initiativeTarget(r dayview.Row) jumpTarget {
	if r.HasHome {
		return jumpTarget{Session: r.Name}
	}
	for _, s := range r.Sessions {
		if s.Attention == r.Worst {
			return jumpTarget{Session: s.Name}
		}
	}
	return jumpTarget{Initiative: r.Name}
}

func sessionDigit(msg tea.KeyMsg) int {
	s := msg.String()
	if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		return int(s[0] - '0')
	}
	return 0
}

func (m *centreModel) jumpCmd(t jumpTarget) tea.Cmd {
	fn := m.jumpFn
	return func() tea.Msg {
		_ = fn(t)
		return tea.QuitMsg{}
	}
}

func (m *centreModel) restoreDigest() {
	if m.cachePath == "" {
		return
	}
	b, err := os.ReadFile(m.cachePath)
	if err != nil {
		return
	}
	if d, err := dayview.ParseDigest(b); err == nil {
		m.dig = d
		m.recompute()
	}
}

func (m *centreModel) saveDigest() {
	if m.cachePath == "" || m.dig == nil {
		return
	}
	b, err := json.Marshal(m.dig)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(m.cachePath), 0o755); err != nil {
		return
	}
	tmp := m.cachePath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, m.cachePath)
	}
}
