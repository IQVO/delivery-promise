package usecases

import (
	"context"
	"slices"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/readmodel"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
	"github.com/claudioed/delivery-promise/internal/domain/search"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// misses says the delay of ds makes the promise's path arrive after its window.
// A path whose facts are unknown is not judged.
func (v *pathView) misses(ctx context.Context, p *promise.Promise, ds []search.Disruption) (bool, error) {
	if len(ds) == 0 {
		return false, nil
	}
	a, err := v.arrivalOf(ctx, p)
	if err != nil || !a.known {
		return false, err
	}
	delay := search.DisruptionDelay(ds, a.uses)
	return delay > 0 && a.latestAfter(delay).After(p.Terms().Window.Latest), nil
}

// disruptedPath is a promise's path as a disruption sees it: what it uses, and
// the end of the window it would reach when delayed.
type disruptedPath struct {
	known       bool
	uses        []search.Use
	latestAfter func(delay time.Duration) time.Time
}

func (v *pathView) arrivalOf(ctx context.Context, p *promise.Promise) (disruptedPath, error) {
	w := p.Witness()
	legs, err := v.legs(ctx, w)
	if err != nil {
		return disruptedPath{}, err
	}
	area, err := v.s.Network.GetArea(ctx, p.DestinationPrefix())
	if err != nil && !notFound(err) {
		return disruptedPath{}, err
	}
	region := func(id string) string {
		n, err := v.s.Network.GetNode(ctx, id)
		if err != nil {
			return ""
		}
		return n.RegionID
	}
	out := disruptedPath{uses: search.PathUses(w.NodeID, v.now, p.Terms().ShipBy, legs, region)}
	final := func(nodeID string, from, to time.Time) {
		out.uses = append(out.uses, search.Use{NodeID: nodeID, RegionID: region(nodeID), From: from, To: to},
			search.Use{RegionID: area.RegionID, From: from, To: to})
	}
	if len(legs) == 0 {
		return v.nominalPath(ctx, p, area, out, final)
	}
	arrive, _ := search.ExpectedArrival(legs[len(legs)-1].Departure, v.measured)
	if w.CarrierID != "" {
		i := slices.IndexFunc(area.Carriers, func(c search.CarrierOption) bool { return c.CarrierID == w.CarrierID })
		if i < 0 {
			return out, nil
		}
		transit := time.Duration(area.Carriers[i].TransitMinutes) * time.Minute
		final(w.HandoffNodeID, arrive, arrive.Add(transit))
		width := p.Terms().Window.Latest.Sub(p.Terms().Window.Earliest)
		out.known, out.latestAfter = true, func(d time.Duration) time.Time { return arrive.Add(d + transit + width) }
		return out, nil
	}
	wave, err := v.s.Network.GetWave(ctx, w.DeliveryWaveID)
	if err != nil || !wave.Scheduled || wave.Cancelled {
		return out, ignoreNotFound(err)
	}
	final(wave.Station, wave.InductCutoffAt, wave.WindowEnd)
	lastMile := max(0, wave.WindowEnd.Sub(wave.InductCutoffAt))
	out.known, out.latestAfter = true, func(d time.Duration) time.Time { return arrive.Add(d + lastMile) }
	return out, nil
}

// nominalPath completes a NOMINAL witness, which names no departure: the
// pickup cutoff plus the nominal lane transit to the area's station.
func (v *pathView) nominalPath(ctx context.Context, p *promise.Promise, area readmodel.Area, out disruptedPath, final func(string, time.Time, time.Time)) (disruptedPath, error) {
	if p.Terms().Basis != shared.BasisNominal || area.StationID == "" {
		return out, nil
	}
	in := search.Input{Now: v.now, Nodes: map[string]search.Node{}}
	row, err := v.s.Network.GetNode(ctx, area.StationID)
	if err != nil {
		return out, ignoreNotFound(err)
	}
	station := ToSearchNode(row)
	if station.Loc == nil {
		return out, nil
	}
	in.Station = &station
	net, err := v.s.Network.Load(ctx, readmodel.Query{StationID: area.StationID, From: v.now, Until: v.now.Add(SearchHorizon)})
	if err != nil {
		return out, err
	}
	in.Lanes = net.Lanes
	for _, l := range net.Lanes {
		in.Nodes[l.Dest] = search.Node{ID: l.Dest}
		if n, err := v.s.Network.GetNode(ctx, l.Dest); err == nil {
			in.Nodes[l.Dest] = ToSearchNode(n)
		}
	}
	arrive, ok := search.NominalArrival(in, p.Witness().NodeID, p.Terms().ShipBy)
	if !ok {
		return out, nil
	}
	final(area.StationID, p.Terms().Window.Earliest, p.Terms().Window.Latest)
	out.known, out.latestAfter = true, func(d time.Duration) time.Time { return search.NominalWindowLatest(in, arrive.Add(d)) }
	return out, nil
}
