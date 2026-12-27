package usecases_test

import (
	"testing"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// confirmedQuote promises the NEXT_DAY offer of the quote and confirms it.
func (e *env) confirmedQuote(cmd usecases.QuoteCommand) string {
	e.t.Helper()
	cmd.Lines = []shared.Line{{CatalogItemID: "ci-1001", Quantity: 1}}
	q, err := e.svc.QuoteDeliveryOffers(ctx, cmd)
	must(e.t, err)
	res, err := e.svc.MakePromise(ctx, usecases.MakePromiseCommand{OfferID: q.Offers[0].OfferID, Lines: cmd.Lines})
	must(e.t, err)
	_, err = e.svc.ConfirmPromise(ctx, res.Promise.PromiseID, "ord-1", 1)
	must(e.t, err)
	return res.Promise.PromiseID
}

func TestLaterDaysAreEmptyForAPickupPointPromise(t *testing.T) {
	for name, c := range map[string]struct {
		cmd  usecases.QuoteCommand
		want int
	}{
		"home":   {usecases.QuoteCommand{DestinationPostalPrefix: "787"}, 1},
		"pickup": {usecases.QuoteCommand{PickupPointID: "N-PNT1"}, 0},
	} {
		e := pickupEnv(t)
		e.wave("W-DAU1-1024", at(24, 6, 0), at(24, 9, 0), at(24, 21, 0), 320)
		got, err := e.svc.LaterDays(ctx, e.confirmedQuote(c.cmd))
		must(t, err)
		if len(got.Days) != c.want {
			t.Errorf("%s: days = %+v, want %d", name, got.Days, c.want)
		}
	}
}

func TestLaterDaysWriteNothing(t *testing.T) {
	e := newEnv(t)
	e.wave("W-DAU1-1024", at(24, 6, 0), at(24, 9, 0), at(24, 21, 0), 320)
	id := e.confirmedQuote(usecases.QuoteCommand{DestinationPostalPrefix: "787"})
	before := e.store.Counts()
	got, err := e.svc.LaterDays(ctx, id)
	must(t, err)
	if len(got.Days) != 1 || got.Days[0].DeliveryDay != "2026-10-24" || got.Days[0].TimeZone != "America/Chicago" {
		t.Fatalf("days = %+v", got.Days)
	}
	if after := e.store.Counts(); after != before {
		t.Fatalf("a read wrote: %+v -> %+v", before, after)
	}
}
