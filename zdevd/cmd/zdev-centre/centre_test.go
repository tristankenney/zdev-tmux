package main

import (
	"context"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristankenney/zdev/zdevd/internal/dayview"
	"github.com/tristankenney/zdev/zdevd/internal/proto"
	"github.com/tristankenney/zdev/zdevd/internal/render"
)

func strp(s string) *string { return &s }

func fixtureDigest() *dayview.Digest {
	return &dayview.Digest{Initiatives: []dayview.Initiative{
		{Name: "amplitude", Tier: strp("wind-down")},
		{Name: "desk"},
		{Name: "odynn", Tier: strp("drive")},
		{Name: "marketplace", Tier: strp("drive"), Next: strp("land filters"),
			Work: &dayview.Work{Ready: 4, Today: []dayview.TodayBead{{ID: "m-1", Title: "Ship filters", Stream: "search"}}}},
		{Name: "bowens", Tier: strp("someday")},
	}}
}

func fixtureSnap() *proto.Snapshot {
	return &proto.Snapshot{
		Schema: proto.SchemaVersion,
		Projects: []proto.Project{
			{Name: "marketplace", Status: "alive", Attention: proto.AttWorking},
			{Name: "marketplace/search", Status: "alive", Attention: proto.AttWaiting},
			{Name: "odynn/pay-app", Status: "alive", Attention: proto.AttFinished},
		},
	}
}

func TestInitiativeTarget(t *testing.T) {
	rows := dayview.BuildRows(fixtureDigest(), fixtureSnap())
	cases := map[string]jumpTarget{
		"marketplace": {Session: "marketplace"},
		"odynn":       {Session: "odynn/pay-app"},
		"desk":        {Initiative: "desk"},
	}
	for _, r := range rows {
		want, ok := cases[r.Name]
		if !ok {
			continue
		}
		if got := initiativeTarget(r); got != want {
			t.Errorf("%s target = %+v, want %+v", r.Name, got, want)
		}
	}
}

func testModel(t *testing.T) (*centreModel, *[]jumpTarget) {
	t.Helper()
	m := newCentreModel(context.Background(), "", fixtureSnap())
	m.nowFn = func() int64 { return 10_000 }
	m.tickFn = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	var jumps []jumpTarget
	m.jumpFn = func(j jumpTarget) error { jumps = append(jumps, j); return nil }
	m.Update(digestMsg{d: fixtureDigest()})
	return m, &jumps
}

func press(s string) tea.KeyMsg {
	switch s {
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestKeys_CursorBounds(t *testing.T) {
	m, _ := testModel(t)
	m.Update(press("up"))
	if m.cursor != 0 {
		t.Fatalf("cursor = %d after up at top", m.cursor)
	}
	for i := 0; i < 10; i++ {
		m.Update(press("j"))
	}
	if m.cursor != len(m.rows)-1 {
		t.Fatalf("cursor = %d, want clamped at %d", m.cursor, len(m.rows)-1)
	}
}

func TestKeys_CursorSurvivesRefresh(t *testing.T) {
	m, _ := testModel(t)
	m.Update(press("down"))
	m.Update(snapMsg{snap: fixtureSnap()})
	if m.rows[m.cursor].Name != "odynn" {
		t.Errorf("cursor on %q after refresh, want odynn", m.rows[m.cursor].Name)
	}
}

func TestKeys_Jumps(t *testing.T) {
	m, jumps := testModel(t)

	_, cmd := m.Update(press("2"))
	if cmd == nil {
		t.Fatal("digit 2 on marketplace produced no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("a jump should close the popup")
	}
	if _, cmd := m.Update(press("9")); cmd != nil {
		t.Error("digit past the session count should be a no-op")
	}
	m.Update(press("down"))
	m.Update(press("down"))
	m.Update(press("down"))
	m.Update(press("down"))
	_, cmd = m.Update(press("enter"))
	cmd()

	want := []jumpTarget{{Session: "marketplace/search"}, {Initiative: "desk"}}
	if !reflect.DeepEqual(*jumps, want) {
		t.Errorf("jumps = %+v, want %+v", *jumps, want)
	}
}

func TestView_RendersPanels(t *testing.T) {
	m, _ := testModel(t)
	m.snap.Commitments = []proto.Commitment{{ID: "a", Title: "Standup", At: 9_000, Until: 11_000}}
	out := m.View()
	for _, want := range []string{"TODAY", "Standup", "FOCUS", "DRIVE", "marketplace", "next: land filters",
		"Ship filters", "SESSIONS", "search", "UNTIERED"} {
		if !strings.Contains(out, want) {
			t.Errorf("view missing %q", want)
		}
	}
}

func TestScrollTo_KeepsHeaderAndTarget(t *testing.T) {
	lines := []string{"H"}
	for i := 1; i <= 20; i++ {
		lines = append(lines, string(rune('a'+i-1)))
	}
	got := scrollTo(lines, 18, 6)
	if len(got) != 6 || got[0] != "H" {
		t.Fatalf("window = %v", got)
	}
	found := false
	for _, l := range got {
		if l == lines[18] {
			found = true
		}
	}
	if !found {
		t.Errorf("target line %q not visible in %v", lines[18], got)
	}
}

func TestView_WideScreenCapsAndCentres(t *testing.T) {
	m, _ := testModel(t)
	m.width, m.height = 324, 40
	lines := strings.Split(m.View(), "\n")
	block := dayColWidth + focusMaxWidth + sessionColWidth + 2*len(colGap)
	wantIndent := (324 - block) / 2
	for _, l := range lines {
		plain := stripANSI(l)
		if plain == "" {
			continue
		}
		if got := len(plain) - len(strings.TrimLeft(plain, " ")); got < wantIndent {
			t.Fatalf("line indented %d, want >= %d: %q", got, wantIndent, plain)
		}
		if w := render.CellWidth(l); w > wantIndent+block {
			t.Fatalf("line width %d exceeds centred block end %d: %q", w, wantIndent+block, plain)
		}
	}
}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

func TestDigestCache_OpensWithLastDigest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "centre-digest.json")
	first, _ := testModel(t)
	first.cachePath = path
	first.Update(digestMsg{d: fixtureDigest()})

	second := newCentreModel(context.Background(), "", fixtureSnap())
	second.cachePath = path
	second.restoreDigest()
	if len(second.rows) == 0 {
		t.Fatal("restored model has no rows; the cached digest was not used")
	}
	if !reflect.DeepEqual(first.rows, second.rows) {
		t.Errorf("rows differ after restore:\n got %+v\nwant %+v", second.rows, first.rows)
	}
}
