package features_test

import (
	"fmt"
	"reflect"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/application/views"
	"github.com/claudioed/delivery-promise/internal/domain/policy"
)

func registerDisruptionSteps(sc *godog.ScenarioContext, w *world) {
	var remembered []views.Offer
	sc.Step(`^the delivery wave of the day after is scheduled$`, func() error {
		return w.svc.OnWaveScheduled(w.ctx(), w.meta("DeliveryWaveScheduled"), usecases.WaveScheduled{
			WaveID: "W-DAU1-1024-B", StationNodeID: "N-DAU1", InductCutoffAt: at(24, 6, 0), WindowStart: at(24, 9, 0), WindowEnd: at(24, 21, 0), StopCapacity: 320,
		})
	})
	sc.Step(`^the policy applies disruptions$`, func() error {
		_, err := w.svc.PublishPromisePolicy(w.ctx(), policy.Input{
			OfferTTLMinutes: 10, HoldTTLMinutes: 15, PackagesPerOrder: 1, SharePercent: 100, Disruptions: policy.DisruptionsApply,
		})
		return err
	})
	sc.Step(`^a disruption "([^"]*)" delays the (lane|region) "([^"]*)" by (\d+) minutes$`, func(id, kind, element string, minutes int) error {
		return w.declare(id, 1, kind, element, minutes, 0, 48*time.Hour)
	})
	sc.Step(`^a disruption "([^"]*)" delays the lane "([^"]*)" by (\d+) minutes starting in (\d+) hours$`, func(id, lane string, minutes, hours int) error {
		return w.declare(id, 1, "lane", lane, minutes, time.Duration(hours)*time.Hour, 48*time.Hour)
	})
	sc.Step(`^a disruption "([^"]*)" delays the lane "([^"]*)" by (\d+) minutes for (\d+) hours$`, func(id, lane string, minutes, hours int) error {
		return w.declare(id, 1, "lane", lane, minutes, 0, time.Duration(hours)*time.Hour)
	})
	sc.Step(`^the disruption "([^"]*)" is revised at revision (\d+) to (\d+) minutes$`, func(id string, revision, minutes int) error {
		return w.declare(id, revision, "lane", "lane-2", minutes, 0, 48*time.Hour)
	})
	sc.Step(`^the disruption "([^"]*)" ends$`, func(id string) error {
		return w.svc.OnDisruptionEnded(w.ctx(), w.meta("DisruptionEnded"), usecases.DisruptionEnded{DisruptionID: id, Revision: 9, EndedAt: w.clock.Now()})
	})
	sc.Step(`^a confirmed NEXT_DAY promise$`, func() error {
		w.doQuote("787", "ci-1001", 2)
		if err := w.givenPromise("NEXT_DAY"); err != nil {
			return err
		}
		return w.given("confirm", func() error {
			_, err := w.svc.ConfirmPromise(w.ctx(), w.promiseID, "ord-1", 1)
			return err
		})
	})
	sc.Step(`^the disruptions are swept$`, func() error {
		w.run(func() error {
			_, err := w.svc.SweepDisruptions(w.ctx(), 10)
			return err
		})
		return w.lastErr
	})
	sc.Step(`^the promise is at risk for "([^"]*)"$`, func(reason string) error {
		p, err := w.promise()
		if err == nil && p.AtRiskReason != reason {
			err = fmt.Errorf("at-risk reason %q, want %q", p.AtRiskReason, reason)
		}
		return err
	})
	sc.Step(`^the quote is remembered$`, func() error {
		remembered = withoutIDs(w.lastQuote.Offers)
		return nil
	})
	sc.Step(`^the quote is the remembered one$`, func() error {
		if got := withoutIDs(w.lastQuote.Offers); len(got) == 0 || !reflect.DeepEqual(got, remembered) {
			return fmt.Errorf("offers %+v, want %+v", got, remembered)
		}
		return nil
	})
}

func withoutIDs(offers []views.Offer) []views.Offer {
	out := make([]views.Offer, len(offers))
	for i, o := range offers {
		o.OfferID = ""
		out[i] = o
	}
	return out
}

func (w *world) declare(id string, revision int, kind, element string, minutes int, startsIn, length time.Duration) error {
	e := usecases.DisruptionForecast{
		DisruptionID: id, Revision: revision, StartsAt: w.clock.Now().Add(startsIn),
		EndsAt: w.clock.Now().Add(startsIn + length), ExpectedDelayMinutes: minutes,
	}
	if kind == "region" {
		e.RegionIDs = []string{element}
	} else {
		e.LaneIDs = []string{element}
	}
	return w.svc.OnDisruptionForecast(w.ctx(), w.meta("DisruptionDeclared"), e)
}
