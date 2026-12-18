package policy

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

var propNow = time.Date(2026, 10, 22, 19, 5, 0, 0, time.UTC)

func inRange(v, lo, hi int) bool { return v >= lo && v <= hi }

// propPick draws a parameter of its documented range; one in 25 sits just outside it, and an optional one (0 = omitted)
// is omitted one time in four.
func propPick(t *rapid.T, label string, lo, hi int, optional bool) int {
	if rapid.IntRange(0, 24).Draw(t, label+"Off") == 0 {
		return []int{lo - 1, hi + 1}[rapid.IntRange(0, 1).Draw(t, label+"Side")]
	}
	if optional && rapid.IntRange(0, 3).Draw(t, label+"Omitted") == 0 {
		return 0
	}
	return rapid.IntRange(lo, hi).Draw(t, label)
}

// propInput draws an input whose parameters are mostly in range and sometimes just outside it; ok says whether the
// documented bounds hold for every one of them.
func propInput(t *rapid.T) (in Input, ok bool) {
	pick := func(label string, lo, hi int, optional bool) int { return propPick(t, label, lo, hi, optional) }
	in = Input{
		OfferTTLMinutes: pick("offerTTL", 1, MaxTTLMinutes, false), HoldTTLMinutes: pick("holdTTL", 1, MaxTTLMinutes, false),
		PackagesPerOrder: pick("packages", 1, MaxPackagesPerOrder, false), SharePercent: pick("share", 1, MaxSharePercent, false),
		TransitWindowDays:              pick("transitWindow", MinTransitWindowDays, MaxTransitWindowDays, true),
		TransitServiceLevelPercent:     pick("transitLevel", MinTransitServiceLevel, MaxTransitServiceLevel, true),
		MinTransitObservations:         pick("transitObs", MinTransitObservations, MaxTransitObservations, true),
		TargetOnTimeProbabilityPercent: pick("target", MinTargetOnTimePercent, MaxTargetOnTimePercent, true),
		MinCalibrationObservations:     pick("calObs", MinCalibrationObservationsFloor, MaxCalibrationObservationsCeiling, true),
		CalibrationWindowDays:          pick("calWindow", MinCalibrationWindowDays, MaxCalibrationWindowDays, true),
	}
	if rapid.Bool().Draw(t, "hasBuffer") {
		b := pick("buffer", MinCalibrationBufferMinutes, MaxCalibrationBufferMinutesCeil, false)
		in.MaxCalibrationBufferMinutes = &b
	}
	if rapid.Bool().Draw(t, "hasCarrier") {
		c := pick("carrierHours", MinCarrierWindowHours, MaxCarrierWindowHours, false)
		in.CarrierWindowHours = &c
	}
	for range rapid.IntRange(0, 4).Draw(t, "deadlines") {
		in.Deadlines = append(in.Deadlines, Deadline{
			Tier:     shared.KnownTiers()[rapid.IntRange(0, 4).Draw(t, "dlTier")],
			RegionID: rapid.SampledFrom([]string{"", "R1", "R2"}).Draw(t, "dlRegion"),
			Minute:   rapid.IntRange(0, 24*60-1).Draw(t, "dlMinute"),
		})
	}
	return in, propWithinBounds(in)
}

// propWithinBounds is the oracle, written from the documented bounds (an omitted optional parameter takes its default).
func propWithinBounds(in Input) bool {
	opt := func(v, lo, hi int) bool { return v == 0 || inRange(v, lo, hi) }
	ok := inRange(in.OfferTTLMinutes, 1, MaxTTLMinutes) && inRange(in.HoldTTLMinutes, 1, MaxTTLMinutes) &&
		inRange(in.PackagesPerOrder, 1, MaxPackagesPerOrder) && inRange(in.SharePercent, 1, MaxSharePercent) &&
		opt(in.TransitWindowDays, MinTransitWindowDays, MaxTransitWindowDays) &&
		opt(in.TransitServiceLevelPercent, MinTransitServiceLevel, MaxTransitServiceLevel) &&
		opt(in.MinTransitObservations, MinTransitObservations, MaxTransitObservations)
	return ok && propCalibrationWithinBounds(in, opt) && propDeadlinesDistinct(in.Deadlines)
}

func propCalibrationWithinBounds(in Input, opt func(v, lo, hi int) bool) bool {
	return opt(in.TargetOnTimeProbabilityPercent, MinTargetOnTimePercent, MaxTargetOnTimePercent) &&
		opt(in.MinCalibrationObservations, MinCalibrationObservationsFloor, MaxCalibrationObservationsCeiling) &&
		opt(in.CalibrationWindowDays, MinCalibrationWindowDays, MaxCalibrationWindowDays) &&
		(in.MaxCalibrationBufferMinutes == nil || inRange(*in.MaxCalibrationBufferMinutes, MinCalibrationBufferMinutes, MaxCalibrationBufferMinutesCeil)) &&
		(in.CarrierWindowHours == nil || inRange(*in.CarrierWindowHours, MinCarrierWindowHours, MaxCarrierWindowHours))
}

// propDeadlinesDistinct: no two deadlines carry the same tier and region.
func propDeadlinesDistinct(ds []Deadline) bool {
	seen := map[Deadline]bool{}
	for _, d := range ds {
		k := Deadline{Tier: d.Tier, RegionID: d.RegionID}
		if seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

// propCheckPublished checks an accepted policy: the next version, one event, the persisted form restores unchanged, the
// deadlines are sorted by tier then region and the lifetimes are the input's.
func propCheckPublished(t *rapid.T, in Input, current int, pl *Policy, evs []shared.Event) {
	t.Helper()
	if pl.Version() != current+1 || len(evs) != 1 || evs[0].AggregateVersion() != int64(current+1) {
		t.Fatalf("valid input %+v gave version %d and %d events", in, pl.Version(), len(evs))
	}
	back, err := Restore(pl.Snapshot())
	if err != nil || !reflect.DeepEqual(back.Snapshot(), pl.Snapshot()) {
		t.Fatalf("policy does not survive snapshot -> restore: %v\n%+v", err, pl.Snapshot())
	}
	ds := pl.Deadlines()
	for i := 1; i < len(ds); i++ {
		if ds[i-1].Tier.Rank() > ds[i].Tier.Rank() || ds[i-1].Tier == ds[i].Tier && ds[i-1].RegionID >= ds[i].RegionID {
			t.Fatalf("deadlines are not sorted by tier then region: %+v", ds)
		}
	}
	if pl.OfferTTL() != time.Duration(in.OfferTTLMinutes)*time.Minute || pl.HoldTTL() != time.Duration(in.HoldTTLMinutes)*time.Minute {
		t.Fatalf("TTLs of %+v are %s and %s", in, pl.OfferTTL(), pl.HoldTTL())
	}
}

// TestPublishAcceptsExactlyTheBoundedInputsProp: Publish accepts an input exactly when every parameter sits in its documented
// range (an omitted optional one takes its default) and no tier and region carry two deadlines; a refusal is a
// validation error and publishes nothing; an accepted policy passes propCheckPublished.
func TestPublishAcceptsExactlyTheBoundedInputsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, ok := propInput(t)
		current := rapid.IntRange(0, 50).Draw(t, "current")
		pl, evs, err := Publish(current, in, propNow)
		if !ok {
			if !errors.Is(err, shared.ErrValidation) || pl != nil || len(evs) != 0 {
				t.Fatalf("out-of-range input %+v gave %v, %v, %d events", in, pl, err, len(evs))
			}
			return
		}
		if err != nil {
			t.Fatalf("valid input %+v refused: %v", in, err)
		}
		propCheckPublished(t, in, current, pl, evs)
	})
}

// TestPastDeadlineProp: the deadline of a tier in a region is the region's own if it has one, else the all-region one;
// with neither the tier is never past; a minute is past exactly when it is after the deadline.
func TestPastDeadlineProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		tier := shared.KnownTiers()[rapid.IntRange(0, 4).Draw(t, "tier")]
		region := rapid.SampledFrom([]string{"R1", "R2"}).Draw(t, "region")
		var ds []Deadline
		all, hasAll := rapid.IntRange(0, 24*60-1).Draw(t, "all"), rapid.Bool().Draw(t, "hasAll")
		own, hasOwn := rapid.IntRange(0, 24*60-1).Draw(t, "own"), rapid.Bool().Draw(t, "hasOwn")
		other := rapid.IntRange(0, 24*60-1).Draw(t, "other")
		if hasAll {
			ds = append(ds, Deadline{Tier: tier, Minute: all})
		}
		if hasOwn {
			ds = append(ds, Deadline{Tier: tier, RegionID: region, Minute: own})
		}
		ds = append(ds, Deadline{Tier: tier, RegionID: "R3", Minute: other})
		pl, _, err := Publish(0, Input{OfferTTLMinutes: 10, HoldTTLMinutes: 15, PackagesPerOrder: 1, SharePercent: 100, Deadlines: ds}, propNow)
		if err != nil {
			t.Fatalf("publish: %v", err)
		}
		minute := rapid.IntRange(0, 24*60-1).Draw(t, "minute")
		want := false
		switch {
		case hasOwn:
			want = minute > own
		case hasAll:
			want = minute > all
		}
		if got := pl.PastDeadline(tier, region, minute); got != want {
			t.Fatalf("PastDeadline(%s, %s, %d) = %t, want %t (all %d/%t own %d/%t)", tier, region, minute, got, want, all, hasAll, own, hasOwn)
		}
	})
}
