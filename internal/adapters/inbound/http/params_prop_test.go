package http

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/adapters/inbound/http/page"
)

var (
	// propLocalTime is the pattern the OpenAPI contract gives localTime (apis/openapi.yaml, OrderDeadline).
	propLocalTime = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	// propKeyShape is the stated shape of an Idempotency-Key: 1-128 printable ASCII characters.
	propKeyShape = regexp.MustCompile(`^[ -~]{1,128}$`)
)

// FuzzParseLocalTime: parseLocalTime accepts exactly what the OpenAPI pattern of localTime accepts, and the accepted value is
// the minute of the day it spells; nothing panics.
func FuzzParseLocalTime(f *testing.F) {
	for _, s := range []string{"", "00:00", "23:59", "24:00", "12:60", "1:00", "12:5", "+1:05", "01:+5", "-1:05", " 1:05", "01:05 ", "ab:cd", "٠١:٠٥", "12-30", "0x:00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		minute, err := parseLocalTime(s)
		if want := propLocalTime.MatchString(s); (err == nil) != want {
			t.Fatalf("parseLocalTime(%q) = %d, %v; the contract pattern says valid = %t", s, minute, err, want)
		}
		if err == nil {
			if hh, _ := strconv.Atoi(s[:2]); minute != hh*60+atoiPair(s[3:]) {
				t.Fatalf("parseLocalTime(%q) = %d", s, minute)
			}
		}
	})
}

func atoiPair(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// FuzzValidKey: an Idempotency-Key is valid exactly when it is 1-128 printable ASCII characters.
func FuzzValidKey(f *testing.F) {
	for _, s := range []string{"", "k", " ", "a b", "k\n", "k\x7f", "é", strings.Repeat("a", 129), strings.Repeat("a", 128)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, key string) {
		if got, want := validKey(key), propKeyShape.MatchString(key); got != want {
			t.Fatalf("validKey(%q) = %t, want %t", key, got, want)
		}
	})
}

type propRow struct{ sort, id string }

func (r propRow) pos() page.Position { return page.Position{Sort: r.sort, ID: r.id} }

// propWalk follows the cursors of paginate from the first page and returns every row it saw; it fails the test when a page
// is nil or too long, when a cursor does not decode, or when the walk does not end.
func propWalk(t *rapid.T, rows []propRow, limit int) []propRow {
	t.Helper()
	var got []propRow
	var after *page.Position
	for pages := 0; pages <= len(rows)+1; pages++ {
		pg := paginate(rows, limit, after, propRow.pos)
		if pg.Items == nil || len(pg.Items) > limit {
			t.Fatalf("page %v with limit %d", pg.Items, limit)
		}
		got = append(got, pg.Items...)
		if pg.NextCursor == "" {
			return got
		}
		next, err := page.Decode(pg.NextCursor)
		if err != nil {
			t.Fatalf("own cursor does not decode: %v", err)
		}
		after = next
	}
	t.Fatalf("still paging after %d pages over %d rows", len(rows)+2, len(rows))
	return nil
}

// TestPaginateWalksEveryRowOnceProp: paginate takes rows in ANY order (the books handler hands it the repository's list), orders
// them by (sort, id), and walking its cursors from the first page returns every row exactly once, in that order, at
// most `limit` per page, ending on a page without a cursor.
func TestPaginateWalksEveryRowOnceProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ids := rapid.SliceOfNDistinct(rapid.StringN(1, 6, -1), 0, 40, func(s string) string { return s }).Draw(t, "ids")
		rows := make([]propRow, len(ids))
		for i, id := range ids {
			rows[i] = propRow{sort: strconv.Itoa(rapid.IntRange(0, 3).Draw(t, "sortKey")), id: id}
		}
		want := append([]propRow(nil), rows...)
		sort.Slice(want, func(i, j int) bool { return before(want[i].pos(), want[j].pos()) })
		got := propWalk(t, rows, rapid.IntRange(1, 9).Draw(t, "limit"))
		if !slices.Equal(got, want) {
			t.Fatalf("walked %v, want %v", got, want)
		}
	})
}
