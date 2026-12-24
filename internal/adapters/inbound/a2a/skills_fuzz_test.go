package a2a

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/views"
)

// fuzzReads is a read side that finds nothing and records what it was asked, so a test can tell "the arguments were
// refused" (no call) from "the arguments reached the use case" (one call, 404).
type fuzzReads struct{ calls []string }

func (r *fuzzReads) GetPromise(_ context.Context, id string) (views.Promise, error) {
	r.calls = append(r.calls, "promise:"+id)
	return views.Promise{}, fmt.Errorf("%w: promise", ports.ErrNotFound)
}

func (r *fuzzReads) ListPromisesByOrder(_ context.Context, orderID string) (views.PromiseList, error) {
	r.calls = append(r.calls, "order:"+orderID)
	return views.PromiseList{}, nil
}

func (r *fuzzReads) ListPromiseBooks(_ context.Context, nodeID, date string) (views.BookList, error) {
	r.calls = append(r.calls, "books:"+nodeID+"|"+date)
	return views.BookList{}, nil
}

// FuzzParseSkillRequestText: a text part holding any string never panics the request parser; an accepted request names
// a skill and came from valid JSON (or blank, which is the empty object and so carries no skill); a rejected one is a
// 400 malformed-request problem and a zero request.
func FuzzParseSkillRequestText(f *testing.F) {
	for _, s := range []string{``, `{}`, `{"skill":"promise_status","arguments":{"orderId":"ord-1"}}`, `{"skill":""}`, `{"skill":"x"} {}`, `{"skill":"x","extra":1}`, `[]`, `null`, "\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		ec := &a2asrv.ExecutorContext{Message: a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(text))}
		req, p := parseSkillRequest(ec)
		if p != nil {
			if p.Status != 400 || req.Skill != "" || req.Arguments != nil {
				t.Fatalf("rejected %q with %+v and a non-zero request %+v", text, p, req)
			}
			return
		}
		if req.Skill == "" {
			t.Fatalf("accepted %q without a skill", text)
		}
		if !json.Valid([]byte(text)) {
			t.Fatalf("accepted invalid JSON %q", text)
		}
	})
}

// FuzzSkillArguments: arbitrary argument bytes to either skill never panic and always come back as a problem or a
// result, never both missing: unusable arguments are 400 and reach no use case; usable ones reach exactly one.
func FuzzSkillArguments(f *testing.F) {
	for _, s := range []string{``, `{}`, `{"orderId":"ord-1"}`, `{"promiseId":"prm-1"}`, `{"orderId":"a","promiseId":"b"}`, `{"nodeId":"N-1","date":"2026-10-22"}`, `{"nodeId":" ","date":"x"}`, `{"orderId":null}`, `{"orderId":1}`, `[]`, `{"x":1}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		for name, call := range map[string]func(Deps) *problem{
			"promise_status": func(d Deps) *problem { _, p := d.promiseStatus(context.Background(), json.RawMessage(raw)); return p },
			"book_capacity":  func(d Deps) *problem { _, p := d.bookCapacity(context.Background(), json.RawMessage(raw)); return p },
		} {
			reads := &fuzzReads{}
			p := call(Deps{Reads: reads})
			switch {
			case p == nil && len(reads.calls) != 1:
				t.Fatalf("%s(%q) succeeded after %d use-case calls", name, raw, len(reads.calls))
			case p != nil && p.Status == 400 && len(reads.calls) != 0:
				t.Fatalf("%s(%q) refused the arguments but still called %v", name, raw, reads.calls)
			case p != nil && p.Status != 400 && p.Status != 404:
				t.Fatalf("%s(%q) = %+v, want success, 400 or 404", name, raw, p)
			}
		}
	})
}

var propBlankOr = rapid.OneOf(rapid.SampledFrom([]string{"", " ", "\t"}), rapid.StringMatching(`[A-Za-z0-9:-]{1,8}`))

// TestPromiseStatusArgumentRulesProp: promise_status needs exactly one of orderId and promiseId that is not blank, and calls
// the matching read with the value untouched; anything else is a 400 that reaches no read.
func TestPromiseStatusArgumentRulesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		order, promise := propBlankOr.Draw(t, "orderId"), propBlankOr.Draw(t, "promiseId")
		raw, err := json.Marshal(map[string]string{"orderId": order, "promiseId": promise})
		if err != nil {
			t.Fatal(err)
		}
		reads := &fuzzReads{}
		_, p := Deps{Reads: reads}.promiseStatus(context.Background(), raw)
		hasOrder, hasPromise := strings.TrimSpace(order) != "", strings.TrimSpace(promise) != ""
		switch {
		case hasOrder == hasPromise:
			if p == nil || p.Status != 400 || len(reads.calls) != 0 {
				t.Fatalf("%s: want a 400 and no read, got %+v after %v", raw, p, reads.calls)
			}
		case hasOrder:
			if p != nil || len(reads.calls) != 1 || reads.calls[0] != "order:"+order {
				t.Fatalf("%s: want ListPromisesByOrder(%q), got %+v after %v", raw, order, p, reads.calls)
			}
		default:
			if p == nil || p.Status != 404 || len(reads.calls) != 1 || reads.calls[0] != "promise:"+promise {
				t.Fatalf("%s: want GetPromise(%q) not found, got %+v after %v", raw, promise, p, reads.calls)
			}
		}
	})
}

// TestBookCapacityArgumentRulesProp: book_capacity needs both nodeId and date not blank and passes both untouched.
func TestBookCapacityArgumentRulesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		node, date := propBlankOr.Draw(t, "nodeId"), propBlankOr.Draw(t, "date")
		raw, err := json.Marshal(map[string]string{"nodeId": node, "date": date})
		if err != nil {
			t.Fatal(err)
		}
		reads := &fuzzReads{}
		_, p := Deps{Reads: reads}.bookCapacity(context.Background(), raw)
		if strings.TrimSpace(node) == "" || strings.TrimSpace(date) == "" {
			if p == nil || p.Status != 400 || len(reads.calls) != 0 {
				t.Fatalf("%s: want a 400 and no read, got %+v after %v", raw, p, reads.calls)
			}
			return
		}
		if p != nil || len(reads.calls) != 1 || reads.calls[0] != "books:"+node+"|"+date {
			t.Fatalf("%s: want ListPromiseBooks(%q, %q), got %+v after %v", raw, node, date, p, reads.calls)
		}
	})
}
