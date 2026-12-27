package policy

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

func TestTheDisruptionsFieldIsOffUnlessApply(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	in := Input{OfferTTLMinutes: 10, HoldTTLMinutes: 15, PackagesPerOrder: 1, SharePercent: 100}
	for value, applies := range map[string]bool{"": false, DisruptionsOff: false, DisruptionsApply: true} {
		in.Disruptions = value
		p, events, err := Publish(0, in, now)
		if err != nil {
			t.Fatal(err)
		}
		back, err := Restore(p.Snapshot())
		if err != nil {
			t.Fatal(err)
		}
		stored := map[bool]string{true: DisruptionsApply}[applies]
		if p.AppliesDisruptions() != applies || back.AppliesDisruptions() != applies || p.Snapshot().Disruptions != stored ||
			events[0].(PromisePolicyPublished).Disruptions != stored {
			t.Errorf("%q: applies %t/%t, stored %q", value, p.AppliesDisruptions(), back.AppliesDisruptions(), p.Snapshot().Disruptions)
		}
	}
	if Default().AppliesDisruptions() {
		t.Error("the default policy applies disruptions")
	}
	in.Disruptions = "maybe"
	if _, _, err := Publish(0, in, now); !errors.Is(err, shared.ErrValidation) {
		t.Errorf("error %v", err)
	}
}
