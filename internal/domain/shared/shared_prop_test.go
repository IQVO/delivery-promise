package shared

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var propIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

// TestValidIDMatchesItsGrammarProp: an id is 1..64 characters of A-Z a-z 0-9 . _ : -, starting with a letter or a digit;
// the oracle is the regular expression of that sentence.
func TestValidIDMatchesItsGrammarProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(
			rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._:-]{0,70}`),
			rapid.StringMatching(`[ -~]{0,12}`),
			rapid.String(),
		).Draw(t, "s")
		if got, want := ValidID(s), propIDPattern.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %t, want %t", s, got, want)
		}
	})
}

// FuzzValidID: any string either is a valid id by the grammar or is refused, and it never panics.
func FuzzValidID(f *testing.F) {
	for _, s := range []string{"", "a", "-a", "a-", "A.b_c:d-e", strings.Repeat("x", 64), strings.Repeat("x", 65), "a b", "é", "a\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := ValidID(s), propIDPattern.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %t, want %t", s, got, want)
		}
	})
}

// FuzzValidPostalPrefixAndTimeZone: the shape checks never panic and agree with their stated alphabets.
func FuzzValidPostalPrefixAndTimeZone(f *testing.F) {
	for _, s := range []string{"", "787", "78 7", "12345678901", "America/Chicago", "/UTC", "UTC/", "Etc/GMT+5", "a\x00b"} {
		f.Add(s)
	}
	postal := regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)
	zone := regexp.MustCompile(`^[A-Za-z0-9_+-][A-Za-z0-9/_+-]{0,62}[A-Za-z0-9_+-]$|^[A-Za-z0-9_+-]$`)
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := ValidPostalPrefix(s), postal.MatchString(s); got != want {
			t.Fatalf("ValidPostalPrefix(%q) = %t, want %t", s, got, want)
		}
		if got, want := ValidTimeZone(s), zone.MatchString(s); got != want {
			t.Fatalf("ValidTimeZone(%q) = %t, want %t", s, got, want)
		}
	})
}

// TestValidTextNProp: text is valid exactly when it is non-empty, trimmed, within the rune limit and free of control characters.
func TestValidTextNProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		limit := rapid.IntRange(1, 30).Draw(t, "limit")
		want := s != "" && s == strings.TrimSpace(s) && len([]rune(s)) <= limit
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				want = false
			}
		}
		if got := ValidTextN(s, limit); got != want {
			t.Fatalf("ValidTextN(%q, %d) = %t, want %t", s, limit, got, want)
		}
	})
}

// TestCapacityBandForProp: the band is decided by the exact rational used/share against 60% and 85% (big-integer
// oracle, so no rounding creeps in), is monotone in the use, and is refused when the book has no finite capacity.
func TestCapacityBandForProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		used := rapid.IntRange(-3, 1<<31).Draw(t, "used")
		share := rapid.IntRange(-3, 1<<31).Draw(t, "share")
		if rapid.Bool().Draw(t, "atAThreshold") {
			// 60% and 85% are exact at share = 20k (12k and 17k holds): probe both sides of each
			k := rapid.IntRange(1, 1<<20).Draw(t, "k")
			share = 20 * k
			used = []int{12*k - 1, 12 * k, 17*k - 1, 17 * k}[rapid.IntRange(0, 3).Draw(t, "edge")]
		}
		band, ok := CapacityBandFor(used, share)
		if share <= 0 || used < 0 {
			if ok || band != "" {
				t.Fatalf("CapacityBandFor(%d, %d) = %q, %t, want none", used, share, band, ok)
			}
			return
		}
		pct := new(big.Int).Mul(big.NewInt(int64(used)), big.NewInt(100))
		scarce := new(big.Int).Mul(big.NewInt(int64(share)), big.NewInt(85))
		tight := new(big.Int).Mul(big.NewInt(int64(share)), big.NewInt(60))
		want := BandAmple
		switch {
		case pct.Cmp(scarce) >= 0:
			want = BandScarce
		case pct.Cmp(tight) >= 0:
			want = BandTight
		}
		if !ok || band != want || !band.Valid() {
			t.Fatalf("CapacityBandFor(%d, %d) = %q, %t, want %q", used, share, band, ok, want)
		}
		more, _ := CapacityBandFor(used+rapid.IntRange(0, 1000).Draw(t, "more"), share)
		rank := map[CapacityBand]int{BandAmple: 0, BandTight: 1, BandScarce: 2}
		if rank[more] < rank[band] {
			t.Fatalf("more use (%s) is less pressure than %s at share %d", more, band, share)
		}
	})
}

// TestConfidenceProp: a known confidence is the clamped share rounded to three decimals, always in [0,1]; it
// survives a JSON round trip; the zero value and null are unknown, not zero.
func TestConfidenceProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		share := rapid.Float64Range(-2, 3).Draw(t, "share")
		c := NewConfidence(share)
		clamped := min(max(share, 0), 1)
		if !c.Known() || c.Value() < 0 || c.Value() > 1 || c.Value()-clamped > 0.0005+1e-9 || clamped-c.Value() > 0.0005+1e-9 {
			t.Fatalf("NewConfidence(%v) = %v known %t", share, c.Value(), c.Known())
		}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var back Confidence
		if err := json.Unmarshal(raw, &back); err != nil || back != c {
			t.Fatalf("confidence %v -> %s -> %v, %v", c, raw, back, err)
		}
		if ConfidenceOf(c.Ptr()) != c {
			t.Fatalf("Ptr/ConfidenceOf round trip changed %v", c)
		}
	})
	var unknown Confidence
	raw, _ := json.Marshal(unknown)
	var back Confidence
	if string(raw) != "null" || json.Unmarshal(raw, &back) != nil || back.Known() || unknown.Ptr() != nil {
		t.Fatalf("unknown confidence marshals %s, back %+v", raw, back)
	}
}

// FuzzConfidenceUnmarshalJSON: any bytes either fail or give a confidence in [0,1] (or unknown for null), never a panic.
func FuzzConfidenceUnmarshalJSON(f *testing.F) {
	for _, s := range []string{"null", "0", "1", "0.5", "-3", "1e400", `"x"`, "[]", "NaN", " null "} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		var c Confidence
		if err := json.Unmarshal(b, &c); err != nil {
			return
		}
		if c.Known() && (c.Value() < 0 || c.Value() > 1) {
			t.Fatalf("%q decoded to a confidence of %v", b, c.Value())
		}
	})
}

// propCheckFallbacks: SlowerOrEqual starts at the tier itself, never goes faster and keeps CONSOLIDATED apart from the
// classic ladder, in both directions.
func propCheckFallbacks(t *testing.T, tier Tier) {
	t.Helper()
	slower := tier.SlowerOrEqual()
	if len(slower) == 0 || slower[0] != tier {
		t.Fatalf("%s.SlowerOrEqual() = %v, want it to start at the tier", tier, slower)
	}
	for _, s := range slower {
		if (s == TierConsolidated) != (tier == TierConsolidated) {
			t.Fatalf("%s falls back to %s: CONSOLIDATED is not on the classic ladder", tier, s)
		}
		if tier != TierConsolidated && s.Rank() < tier.Rank() {
			t.Fatalf("%s falls back to the faster %s", tier, s)
		}
	}
}

// TestTierOrderProp: the ranks of the known tiers are 0..4 in order, the fallbacks obey propCheckFallbacks, and an unknown
// tier has rank -1 and no fallbacks.
func TestTierOrderProp(t *testing.T) {
	for i, tier := range KnownTiers() {
		if tier.Rank() != i || !tier.Valid() {
			t.Fatalf("tier %s rank %d valid %t, want rank %d", tier, tier.Rank(), tier.Valid(), i)
		}
		propCheckFallbacks(t, tier)
	}
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`[A-Z_]{0,12}`).Draw(t, "tier")
		tier := Tier(s)
		if !tier.Valid() && (tier.Rank() != -1 || tier.SlowerOrEqual() != nil) {
			t.Fatalf("invalid tier %q has rank %d and fallbacks %v", s, tier.Rank(), tier.SlowerOrEqual())
		}
	})
}
