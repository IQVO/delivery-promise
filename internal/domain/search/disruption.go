package search

import (
	"slices"
	"time"
)

// Disruption is a declared fact that part of the network is expected to run
// late for a span of time (node-topology ADR 0024, this service's ADR 0038).
type Disruption struct {
	NodeIDs   []string
	LaneIDs   []string
	RegionIDs []string
	StartsAt  time.Time
	EndsAt    time.Time
	Delay     time.Duration
}

// Use is one element a path uses and when it uses it: a lane, or a node and
// its region, or a region alone.
type Use struct {
	LaneID   string
	NodeID   string
	RegionID string
	From     time.Time
	To       time.Time
}

// affects reports whether the span [StartsAt, EndsAt) overlaps the use and the
// scope names the element used.
func (d Disruption) affects(u Use) bool {
	if !d.StartsAt.Before(d.EndsAt) || d.StartsAt.After(u.To) || !d.EndsAt.After(u.From) {
		return false
	}
	return u.LaneID != "" && slices.Contains(d.LaneIDs, u.LaneID) ||
		u.NodeID != "" && slices.Contains(d.NodeIDs, u.NodeID) ||
		u.RegionID != "" && slices.Contains(d.RegionIDs, u.RegionID)
}

// DisruptionDelay is the delay of a path: the MAXIMUM delay of the disruptions
// that affect any of its uses, never a sum (ADR 0038).
func DisruptionDelay(ds []Disruption, uses []Use) time.Duration {
	var delay time.Duration
	for _, d := range ds {
		if d.Delay > delay && slices.ContainsFunc(uses, d.affects) {
			delay = d.Delay
		}
	}
	return delay
}

// PathUses lists what a path uses up to the delivery station: the handling at
// the fulfilment node from `from` to the pickup cutoff, then every departure
// that has not arrived (its lane while moving, its origin until it leaves and
// its destination when it arrives). region answers a node's region. An arrived
// departure is over, and so is the handling once the pickup arrived.
func PathUses(nodeID string, from, shipBy time.Time, legs []PathLeg, region func(nodeID string) string) []Use {
	node := func(id string, from, to time.Time) Use {
		return Use{NodeID: id, RegionID: region(id), From: from, To: to}
	}
	var uses []Use
	if len(legs) == 0 || !legs[0].Arrived {
		uses = append(uses, node(nodeID, from, shipBy))
	}
	for _, l := range legs {
		if l.Arrived {
			continue
		}
		d := l.Departure
		uses = append(uses,
			Use{LaneID: d.LaneID, From: d.DepartsAt, To: d.ArrivesAt},
			node(d.Origin, d.CutoffAt, d.DepartsAt),
			node(d.Dest, d.ArrivesAt, d.ArrivesAt))
	}
	return uses
}

// region is the region of a node of the snapshot, empty when unknown.
func (s *searcher) region(nodeID string) string { return s.in.Nodes[nodeID].RegionID }

// finalUses is the last part of a path: a node (the delivery station's wave
// window, or a carrier's handoff node) in its own and the destination region.
func (s *searcher) finalUses(nodeID string, from, to time.Time) []Use {
	return []Use{
		{NodeID: nodeID, RegionID: s.region(nodeID), From: from, To: to},
		{RegionID: s.in.AreaRegionID, From: from, To: to},
	}
}

// pathUses is PathUses of a candidate path: the pickup and the legs found by
// the arrival search.
func (s *searcher) pathUses(n Node, pickup Departure, legIDs []string) []Use {
	legs := []PathLeg{{Departure: pickup}}
	for _, id := range legIDs {
		if i := slices.IndexFunc(s.in.Departures, func(d Departure) bool { return d.ID == id }); i >= 0 {
			legs = append(legs, PathLeg{Departure: s.in.Departures[i]})
		}
	}
	return PathUses(n.ID, s.in.Now, pickup.CutoffAt, legs, s.region)
}

// NominalArrival is when a NOMINAL path from a node reaches the delivery
// station: the pickup cutoff plus the nominal lane transit (ADR 0002, A1).
func NominalArrival(in Input, nodeID string, shipBy time.Time) (time.Time, bool) {
	if in.Station == nil {
		return time.Time{}, false
	}
	tr, ok := newSearcher(in).transit(nodeID)
	return shipBy.Add(tr), ok
}

// NominalWindowLatest is the end of the NOMINAL window of an arrival: the next
// local day of the station at NominalWindowEnd.
func NominalWindowLatest(in Input, arrive time.Time) time.Time {
	return newSearcher(in).nominalWindow(arrive).Latest
}
