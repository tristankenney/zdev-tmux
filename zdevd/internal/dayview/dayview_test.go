package dayview

import (
	"reflect"
	"testing"

	"github.com/tristankenney/zdev/zdevd/internal/proto"
)

func ptr(s string) *string { return &s }

func fixtureDigest() *Digest {
	return &Digest{Initiatives: []Initiative{
		{Name: "amplitude", Tier: ptr("wind-down")},
		{Name: "desk"},
		{Name: "odynn", Tier: ptr("Drive")},
		{Name: "marketplace", Tier: ptr("drive"), Next: ptr("land filters"),
			Work: &Work{Ready: 4, Today: []TodayBead{{ID: "m-1", Title: "Ship filters", Stream: "search"}}}},
		{Name: "bowens", Tier: ptr("someday")},
	}}
}

func fixtureSnap() *proto.Snapshot {
	return &proto.Snapshot{
		Schema: proto.SchemaVersion,
		Projects: []proto.Project{
			{Name: "marketplace", Status: "alive", Attention: proto.AttWorking},
			{Name: "marketplace/search", Status: "alive", Attention: proto.AttWaiting},
			{Name: "marketplace/old", Status: StatusAbsent},
			{Name: "marketplace-other", Status: "alive", Attention: proto.AttWaiting},
			{Name: "odynn/pay-app", Status: "alive", Attention: proto.AttFinished},
		},
	}
}

func names(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

func TestBuildRows_TierOrderAndSessions(t *testing.T) {
	rows := BuildRows(fixtureDigest(), fixtureSnap())

	if got, want := names(rows), []string{"marketplace", "odynn", "amplitude", "bowens", "desk"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v (tier then name; unknown tier is untiered)", got, want)
	}
	if rows[3].Tier != TierNone {
		t.Errorf("bowens tier = %q, want untiered for an unknown value", rows[3].Tier)
	}

	mkt := rows[0]
	var sessionNames []string
	for _, s := range mkt.Sessions {
		sessionNames = append(sessionNames, s.Name)
	}
	if want := []string{"marketplace", "marketplace/search"}; !reflect.DeepEqual(sessionNames, want) {
		t.Errorf("marketplace sessions = %v, want %v (absent and prefix-only names excluded)", sessionNames, want)
	}
	if !mkt.HasHome || mkt.Worst != proto.AttWaiting || mkt.Next != "land filters" || mkt.Ready != 4 {
		t.Errorf("marketplace row = %+v", mkt)
	}
	if rows[1].HasHome || rows[1].Worst != proto.AttFinished {
		t.Errorf("odynn row = %+v, want no home and finished from its member", rows[1])
	}
}

func TestRemainingDay(t *testing.T) {
	now := int64(10_000)
	got := RemainingDay([]proto.Commitment{
		{ID: "past", At: 5_000, Until: 6_000},
		{ID: "now", At: 9_000, Until: 11_000},
		{ID: "open-ended-past", At: 10_000 - DefaultCommitmentSec - 1},
		{ID: "later", At: 12_000},
	}, now)
	var ids []string
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	if want := []string{"now", "later"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("remaining = %v, want %v", ids, want)
	}
	if !got[0].Current || got[1].Current {
		t.Errorf("current flags = %v, %v", got[0].Current, got[1].Current)
	}
}
