// Package dayview derives the command-centre day view from the initiatives
// digest and a snapshot; see docs/design/command-centre.md, "The day view".
package dayview

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/tristankenney/zdev/zdevd/internal/proto"
)

// digest is the subset of the `zdev initiatives --json` contract
// (docs/initiatives-digest.md) the day view reads.
type Digest struct {
	Initiatives []Initiative `json:"initiatives"`
}

type Initiative struct {
	Name string  `json:"name"`
	Tier *string `json:"tier"`
	Next *string `json:"next"`
	Work *Work   `json:"work"`
}

type Work struct {
	Ready int         `json:"ready"`
	Today []TodayBead `json:"today"`
}

type TodayBead struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Stream string `json:"stream"`
}

func ParseDigest(b []byte) (*Digest, error) {
	var d Digest
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

var tierOrder = []string{"drive", "advance", "keep-moving", "wind-down"}

const TierNone = ""

// StatusAbsent is the snapshot's "no tmux session" status.
const StatusAbsent = "absent"

// Row is one navigable line of the focus panel.
type Row struct {
	Name     string
	Tier     string
	Next     string
	Ready    int
	Today    []TodayBead
	Sessions []proto.Project
	Worst    proto.Attention
	HasHome  bool
}

// BuildRows orders initiatives by tier, then by name, and attaches each
// one's live sessions.
func BuildRows(d *Digest, snap *proto.Snapshot) []Row {
	var rows []Row
	if d == nil {
		return rows
	}
	for _, in := range d.Initiatives {
		r := Row{Name: in.Name, Tier: normaliseTier(in.Tier)}
		if in.Next != nil {
			r.Next = *in.Next
		}
		if in.Work != nil {
			r.Ready = in.Work.Ready
			r.Today = in.Work.Today
		}
		if snap != nil {
			for _, p := range snap.Projects {
				if p.Status == StatusAbsent {
					continue
				}
				if p.Name == in.Name {
					r.HasHome = true
					r.Sessions = append(r.Sessions, p)
				} else if strings.HasPrefix(p.Name, in.Name+"/") {
					r.Sessions = append(r.Sessions, p)
				}
			}
		}
		r.Worst = worstAttention(r.Sessions)
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ti, tj := tierRank(rows[i].Tier), tierRank(rows[j].Tier)
		if ti != tj {
			return ti < tj
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

func normaliseTier(t *string) string {
	if t == nil {
		return TierNone
	}
	v := strings.ToLower(strings.TrimSpace(*t))
	for _, known := range tierOrder {
		if v == known {
			return v
		}
	}
	return TierNone
}

func tierRank(t string) int {
	for i, known := range tierOrder {
		if t == known {
			return i
		}
	}
	return len(tierOrder)
}

var attentionRank = map[proto.Attention]int{
	proto.AttWaiting:  0,
	proto.AttDead:     1,
	proto.AttFinished: 2,
	proto.AttWorking:  3,
}

func worstAttention(ps []proto.Project) proto.Attention {
	worst := proto.AttIdle
	best := len(attentionRank)
	for _, p := range ps {
		if r, ok := attentionRank[p.Attention]; ok && r < best {
			best, worst = r, p.Attention
		}
	}
	return worst
}

// DayEntry is one remaining commitment, Current when now falls inside it.
type DayEntry struct {
	proto.Commitment
	Current bool
}

const DefaultCommitmentSec = 30 * 60

// RemainingDay drops commitments that have already ended.
func RemainingDay(cs []proto.Commitment, now int64) []DayEntry {
	var out []DayEntry
	for _, c := range cs {
		until := c.Until
		if until == 0 {
			until = c.At + DefaultCommitmentSec
		}
		if until <= now {
			continue
		}
		out = append(out, DayEntry{Commitment: c, Current: c.At <= now})
	}
	return out
}

// FleetTally counts waiting and working sessions across the fleet — the
// footer tally the day view is meant to replace.
func FleetTally(snap *proto.Snapshot) (waiting, working int) {
	if snap == nil {
		return 0, 0
	}
	for _, p := range snap.Projects {
		switch p.Attention {
		case proto.AttWaiting:
			waiting++
		case proto.AttWorking:
			working++
		}
	}
	return waiting, working
}
