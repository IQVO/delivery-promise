package usecases

import (
	"context"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/readmodel"
	"github.com/claudioed/delivery-promise/internal/application/views"
	"github.com/claudioed/delivery-promise/internal/domain/offer"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
	"github.com/claudioed/delivery-promise/internal/domain/search"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// LaterDays answers the later local days a promise's delivery could be moved
// to (ADR 0037). It is a read: it writes and reserves nothing. A promise that
// cannot be moved answers no days.
func (s *Service) LaterDays(ctx context.Context, id string) (views.LaterDays, error) {
	out := views.LaterDays{Days: []views.LaterDay{}}
	p, err := s.Promises.Get(ctx, promise.ID(id))
	if err != nil {
		return views.LaterDays{}, err
	}
	// No wave on the witness: a carrier hand-off or a NOMINAL path.
	waveID := p.Witness().DeliveryWaveID
	if p.State() != promise.StateConfirmed || p.Terms().Tier == shared.TierConsolidated || waveID == "" {
		return out, nil
	}
	o, err := s.Offers.Get(ctx, offer.ID(p.OfferID()))
	if err != nil && !notFound(err) {
		return views.LaterDays{}, err
	}
	if err == nil && o.PickupPoint() {
		return out, nil
	}
	station, loc, err := s.stationOfWave(ctx, waveID)
	if err != nil {
		return views.LaterDays{}, err
	}
	if loc == nil {
		return out, nil
	}
	now := s.Clock.Now().UTC()
	net, err := s.Network.Load(ctx, readmodel.Query{StationID: station, From: now, Until: now.Add(SearchHorizon)})
	if err != nil {
		return views.LaterDays{}, err
	}
	for _, d := range search.LaterDays(net.Waves, station, loc, p.Terms().Window.Earliest, now) {
		out.Days = append(out.Days, views.LaterDay{DeliveryDay: d.Day, WindowStart: d.WindowStart.UTC(), WindowEnd: d.WindowEnd.UTC(), TimeZone: loc.String()})
	}
	return out, nil
}

// stationOfWave returns the delivery station of a wave and its zone; a nil zone
// when the wave, the station or the zone is not known.
func (s *Service) stationOfWave(ctx context.Context, waveID string) (string, *time.Location, error) {
	wave, err := s.Network.GetWave(ctx, waveID)
	if notFound(err) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	node, err := s.Network.GetNode(ctx, wave.Station)
	if notFound(err) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	return wave.Station, ToSearchNode(node).Loc, nil
}
