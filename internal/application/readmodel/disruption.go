package readmodel

import "time"

// Disruption is the local copy of a node-topology disruption (ADR 0038). A
// non-zero EndedAt is terminal; an ending seen before its declaration has no
// scope, span or delay.
type Disruption struct {
	ID           string
	Revision     int
	NodeIDs      []string
	LaneIDs      []string
	RegionIDs    []string
	StartsAt     time.Time
	EndsAt       time.Time
	DelayMinutes int
	EndedAt      time.Time
}

// EffectiveEnd is when the disruption stops having an effect: the end of its
// span, or its ending when that came first.
func (d Disruption) EffectiveEnd() time.Time {
	if !d.EndedAt.IsZero() && (d.EndsAt.IsZero() || d.EndedAt.Before(d.EndsAt)) {
		return d.EndedAt
	}
	return d.EndsAt
}
