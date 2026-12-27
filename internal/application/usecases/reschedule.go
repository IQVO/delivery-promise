package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/readmodel"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
	"github.com/claudioed/delivery-promise/internal/domain/search"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// DeliveryChangeApplied is customer-ordering's acceptance of a later delivery
// (its ADR 0023); only the fields the reschedule reads.
type DeliveryChangeApplied struct {
	ChangeID      string `json:"changeId"`
	OrderID       string `json:"orderId"`
	GroupNo       int    `json:"groupNo"`
	PromiseID     string `json:"promiseId"`
	NotBeforeDate string `json:"notBeforeDate"` // station local date, YYYY-MM-DD
}

// OnDeliveryChangeApplied moves the promised window to the accepted day (ADR
// 0037). A change that cannot move the promise is logged and skipped: the old
// window stands. An event for an unknown promise, or naming another order or
// group, is skipped too.
func (s *Service) OnDeliveryChangeApplied(ctx context.Context, m Meta, e DeliveryChangeApplied) error {
	day, err := time.Parse(time.DateOnly, e.NotBeforeDate)
	if err != nil {
		return shared.Invalid("notBeforeDate is not a date")
	}
	return s.project(ctx, m, func(ctx context.Context) error {
		p, err := s.Promises.Get(ctx, promise.ID(e.PromiseID))
		if notFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if p.OrderID() != e.OrderID || p.GroupNo() != e.GroupNo {
			s.skipReschedule(ctx, p, "the change names another order or group")
			return nil
		}
		return s.reschedule(ctx, p, day)
	})
}

// reschedule moves p to the local day of its delivery station, inside the
// caller's unit of work.
func (s *Service) reschedule(ctx context.Context, p *promise.Promise, day time.Time) error {
	waveID := p.Witness().DeliveryWaveID
	if p.State() != promise.StateConfirmed || p.Terms().Tier == shared.TierConsolidated || waveID == "" {
		s.skipReschedule(ctx, p, "the promise cannot be rescheduled")
		return nil
	}
	station, loc, err := s.stationOfWave(ctx, waveID)
	if err != nil {
		return err
	}
	current := p.Terms().Window
	if zone, zerr := time.LoadLocation(current.TimeZone); current.TimeZone != "" && zerr == nil {
		loc = zone
	}
	if loc == nil {
		s.skipReschedule(ctx, p, "the station's time zone is not known")
		return nil
	}
	promised, err := time.Parse(time.DateOnly, current.Earliest.In(loc).Format(time.DateOnly))
	if err != nil {
		return err
	}
	if !day.After(promised) {
		s.skipReschedule(ctx, p, "the promise is already on or after that day")
		return nil
	}
	window, waveID, err := s.windowOn(ctx, p, station, loc, day, int(day.Sub(promised)/(24*time.Hour)))
	if err != nil {
		return err
	}
	events, err := p.Reschedule(window, waveID, s.Clock.Now())
	if errors.Is(err, promise.ErrRevisionMovesEarlier) {
		s.skipReschedule(ctx, p, "the window would not end later")
		return nil
	}
	if err != nil {
		return err
	}
	return s.saveAll(ctx, p, nil, events)
}

// windowOn is the window and wave of the first wave with room on the day. When
// there is none (the offered wave vanished) it is the current clock window
// shifted by days, on the current wave.
func (s *Service) windowOn(ctx context.Context, p *promise.Promise, station string, loc *time.Location, day time.Time, days int) (shared.Window, string, error) {
	now := s.Clock.Now().UTC()
	net, err := s.Network.Load(ctx, readmodel.Query{StationID: station, From: now, Until: now.Add(SearchHorizon)})
	if err != nil {
		return shared.Window{}, "", err
	}
	window := p.Terms().Window
	if w, ok := search.WaveOn(net.Waves, station, loc, day.Format(time.DateOnly), now); ok {
		window.Earliest, window.Latest = w.WindowStart, w.WindowEnd
		return window, w.ID, nil
	}
	window.Earliest = window.Earliest.In(loc).AddDate(0, 0, days).UTC()
	window.Latest = window.Latest.In(loc).AddDate(0, 0, days).UTC()
	return window, p.Witness().DeliveryWaveID, nil
}

func (s *Service) skipReschedule(ctx context.Context, p *promise.Promise, why string) {
	s.Logger.WarnContext(ctx, "delivery change not applied to the promise", "promiseId", sanitizeLog(string(p.ID())), "state", string(p.State()), "why", why)
}
