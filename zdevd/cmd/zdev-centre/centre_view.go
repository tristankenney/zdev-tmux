package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"

	"github.com/tristankenney/zdev/zdevd/internal/dayview"
	"github.com/tristankenney/zdev/zdevd/internal/proto"
	"github.com/tristankenney/zdev/zdevd/internal/render"
)

const (
	dayColWidth     = 28
	sessionColWidth = 38
	colGap          = "  "
	focusMaxWidth   = 60
	todayPerRow     = 3
)

func (m *centreModel) View() string {
	now := m.nowFn()
	bodyHeight := m.height - 3
	if bodyHeight < 5 {
		bodyHeight = 5
	}
	focusWidth := m.width - dayColWidth - sessionColWidth - 2*len(colGap)
	if focusWidth < 30 {
		focusWidth = 30
	}
	if focusWidth > focusMaxWidth {
		focusWidth = focusMaxWidth
	}

	day := dayPanel(m.snap, now, dayColWidth)
	focus := m.focusPanel(focusWidth, bodyHeight)
	sessions := m.sessionsPanel(sessionColWidth)

	var b strings.Builder
	b.WriteString(titleLine(m.snap, now))
	b.WriteString("\n\n")
	b.WriteString(joinColumns(bodyHeight,
		column{day, dayColWidth}, column{focus, focusWidth}, column{sessions, sessionColWidth}))
	b.WriteString("\n")
	b.WriteString(render.Dim + footer(m.keys) + render.Reset)
	blockWidth := dayColWidth + focusWidth + sessionColWidth + 2*len(colGap)
	return indentBlock(b.String(), (m.width-blockWidth)/2)
}

// indentBlock centres the fixed-width layout on wide screens, so the
// selected initiative and its sessions stay within one eye span.
func indentBlock(s string, n int) string {
	if n <= 0 {
		return s
	}
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

func titleLine(snap *proto.Snapshot, now int64) string {
	waiting, working := dayview.FleetTally(snap)
	parts := []string{render.Bold + "zdev · day" + render.Reset}
	if waiting > 0 {
		parts = append(parts, fmt.Sprintf("%s●%s %d waiting", render.RedPulse, render.Reset, waiting))
	}
	if working > 0 {
		parts = append(parts, fmt.Sprintf("%s◐%s %d working", render.Icy, render.Reset, working))
	}
	switch {
	case snap != nil && snap.FreeUntil > now:
		parts = append(parts, render.Dim+"free until "+clock(snap.FreeUntil)+render.Reset)
	case snap != nil && snap.FreeUntil == 0:
		parts = append(parts, render.Dim+"rest of day clear"+render.Reset)
	}
	return strings.Join(parts, "   ")
}

func dayPanel(snap *proto.Snapshot, now int64, width int) []string {
	lines := []string{render.Bold + "TODAY" + render.Reset}
	var entries []dayview.DayEntry
	if snap != nil {
		entries = dayview.RemainingDay(snap.Commitments, now)
	}
	if len(entries) == 0 {
		return append(lines, render.Dim+"nothing left"+render.Reset)
	}
	for _, e := range entries {
		when := clock(e.At)
		if e.Current {
			when = render.Cyan + "now  " + render.Reset
		}
		lines = append(lines, when+" "+render.CellTruncate(e.Title, width-6, "…"))
	}
	return lines
}

func (m *centreModel) focusPanel(width, height int) []string {
	lines := []string{render.Bold + "FOCUS" + render.Reset}
	switch {
	case m.dig == nil && m.digErr != nil:
		return append(lines, render.Dim+"initiatives unavailable: "+m.digErr.Error()+render.Reset)
	case m.dig == nil:
		return append(lines, render.Dim+"loading initiatives…"+render.Reset)
	case len(m.rows) == 0:
		return append(lines, render.Dim+"no initiatives"+render.Reset)
	}

	cursorLine := 0
	lastTier := "-"
	for i, r := range m.rows {
		if r.Tier != lastTier {
			if lastTier != "-" {
				lines = append(lines, "")
			}
			lines = append(lines, render.Dim+tierLabel(r.Tier)+render.Reset)
			lastTier = r.Tier
		}
		marker := "  "
		if i == m.cursor {
			marker = render.Bold + render.Cyan + "▶ " + render.Reset
			cursorLine = len(lines)
		}
		name := r.Name
		if r.Tier == "wind-down" {
			name = render.Dim + name + render.Reset
		}
		ready := ""
		if r.Ready > 0 {
			ready = fmt.Sprintf("  %s%d ready%s", render.Dim, r.Ready, render.Reset)
		}
		lines = append(lines, marker+attentionGlyph(r.Worst)+" "+name+ready)
		if r.Next != "" {
			lines = append(lines, "    "+render.Dim+render.CellTruncate("next: "+r.Next, width-4, "…")+render.Reset)
		}
		for j, t := range r.Today {
			if j == todayPerRow {
				lines = append(lines, fmt.Sprintf("    %s+%d more today%s", render.Dim, len(r.Today)-todayPerRow, render.Reset))
				break
			}
			lines = append(lines, "    "+render.Yellow+"★"+render.Reset+" "+render.CellTruncate(t.Title, width-6, "…"))
		}
	}
	return scrollTo(lines, cursorLine, height)
}

func (m *centreModel) sessionsPanel(width int) []string {
	if m.cursor >= len(m.rows) {
		return []string{render.Bold + "SESSIONS" + render.Reset}
	}
	r := m.rows[m.cursor]
	lines := []string{render.Bold + "SESSIONS" + render.Reset + render.Dim + " · " + r.Name + render.Reset}
	if len(r.Sessions) == 0 {
		return append(lines, render.Dim+"none live — enter starts it"+render.Reset)
	}
	todayStreams := map[string]bool{}
	for _, t := range r.Today {
		if t.Stream != "" {
			todayStreams[r.Name+"/"+t.Stream] = true
		}
	}
	for i, s := range r.Sessions {
		label := strings.TrimPrefix(strings.TrimPrefix(s.Name, r.Name), "/")
		if label == "" {
			label = "(home)"
		}
		star := ""
		if todayStreams[s.Name] {
			star = " " + render.Yellow + "★" + render.Reset
		}
		num := " "
		if i < 9 {
			num = fmt.Sprintf("%d", i+1)
		}
		lines = append(lines, fmt.Sprintf("%s%s%s %s %s%s",
			render.Dim, num, render.Reset, attentionGlyph(s.Attention),
			render.CellTruncate(label, width-8, "…"), star))
	}
	return lines
}

func tierLabel(t string) string {
	if t == dayview.TierNone {
		return "UNTIERED"
	}
	return strings.ToUpper(t)
}

func attentionGlyph(a proto.Attention) string {
	switch a {
	case proto.AttWaiting:
		return render.RedPulse + "●" + render.Reset
	case proto.AttDead:
		return render.RedPulse + "✗" + render.Reset
	case proto.AttWorking:
		return render.Icy + "◐" + render.Reset
	case proto.AttFinished:
		return render.Yellow + "◆" + render.Reset
	default:
		return render.Dim + "·" + render.Reset
	}
}

func clock(ts int64) string {
	return time.Unix(ts, 0).Local().Format("15:04")
}

// scrollTo keeps line index target inside a height-line window, holding the
// panel header in place.
func scrollTo(lines []string, target, height int) []string {
	if len(lines) <= height || height < 2 {
		return lines
	}
	body := lines[1:]
	start := target - 1 - (height-1)/2
	if start < 0 {
		start = 0
	}
	if start > len(body)-(height-1) {
		start = len(body) - (height - 1)
	}
	return append([]string{lines[0]}, body[start:start+height-1]...)
}

type column struct {
	lines []string
	width int
}

func joinColumns(height int, cols ...column) string {
	var b strings.Builder
	for row := 0; row < height; row++ {
		var line strings.Builder
		for i, c := range cols {
			cell := ""
			if row < len(c.lines) {
				cell = render.CellTruncate(c.lines[row], c.width, "…")
			}
			line.WriteString(cell)
			if i < len(cols)-1 {
				line.WriteString(strings.Repeat(" ", c.width-render.CellWidth(cell)))
				line.WriteString(colGap)
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		if row < height-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func footer(k centreKeys) string {
	h := help.New()
	return h.ShortHelpView([]key.Binding{k.Up, k.Down, k.Jump,
		key.NewBinding(key.WithKeys("1"), key.WithHelp("1-9", "go to session")), k.Quit})
}
