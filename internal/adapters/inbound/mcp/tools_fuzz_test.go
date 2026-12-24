package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	inboundmcp "github.com/claudioed/delivery-promise/internal/adapters/inbound/mcp"
	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/application/views"
)

// fuzzReads finds nothing and records what each read was asked, so a test can tell what the SDK decoded.
type fuzzReads struct {
	books    []string
	estimate []usecases.EstimateCommand
}

func (r *fuzzReads) notFound(what string) error { return fmt.Errorf("%w: %s", ports.ErrNotFound, what) }

func (r *fuzzReads) EstimateDeliveries(_ context.Context, cmd usecases.EstimateCommand) (views.EstimateResult, error) {
	r.estimate = append(r.estimate, cmd)
	return views.EstimateResult{}, r.notFound("estimate")
}

func (r *fuzzReads) GetOffer(context.Context, string) (views.Offer, error) {
	return views.Offer{}, r.notFound("offer")
}

func (r *fuzzReads) ListPromisesByOrder(context.Context, string) (views.PromiseList, error) {
	return views.PromiseList{}, r.notFound("order")
}

func (r *fuzzReads) GetPromise(context.Context, string) (views.Promise, error) {
	return views.Promise{}, r.notFound("promise")
}

func (r *fuzzReads) ListPromiseBooks(_ context.Context, nodeID, date string) (views.BookList, error) {
	r.books = append(r.books, nodeID+"|"+date)
	return views.BookList{}, r.notFound("books")
}

func (r *fuzzReads) CurrentPolicy(context.Context) (views.Policy, error) {
	return views.Policy{}, r.notFound("policy")
}

var fuzzTools = []string{"get_delivery_offer", "get_promise", "list_promises_by_order", "list_promise_books", "get_current_policy", "estimate_delivery", "no_such_tool"}

// FuzzToolCallRawArguments: any JSON arguments to any tool name never panic the server and never poison the session: a
// well-formed call afterwards still comes back as the tool-level not-found of the read side, never a transport error.
func FuzzToolCallRawArguments(f *testing.F) {
	for i, s := range []string{
		`{}`, `{"promiseId":"prm-1"}`, `{"nodeId":"N-1","date":"2026-10-22"}`, `{"orderId":["x"]}`, `{"promiseId":1e999}`, `[]`, `null`, `"x"`,
		`{"destinationPostalPrefix":"787","items":[{"catalogItemId":"ci-1","quantity":2}],"tiers":["NEXT_DAY"]}`, `{"items":"x"}`,
	} {
		f.Add(uint8(i), []byte(s))
	}
	f.Fuzz(func(t *testing.T, toolIdx uint8, args []byte) {
		if !json.Valid(args) {
			t.Skip()
		}
		reads := &fuzzReads{}
		session := connectSession(t, reads)
		name := fuzzTools[int(toolIdx)%len(fuzzTools)]
		_, _ = session.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
		failWith(t, session, "get_promise", map[string]any{"promiseId": "prm-1"}, "not-found")
	})
}

// FuzzListPromiseBooksArguments: the node id and the date reach the use case exactly as sent (validation is the use
// case's job, not the adapter's), and a refusal from it is a tool error with its slug, never a transport error.
func FuzzListPromiseBooksArguments(f *testing.F) {
	f.Add("N-AUS3", "2026-10-22")
	f.Add("", "")
	f.Add(" N 1 ", "22/10/2026")
	f.Add("\u00e9", "\u0000")
	f.Fuzz(func(t *testing.T, node, date string) {
		if !utf8.ValidString(node) || !utf8.ValidString(date) {
			t.Skip() // JSON text is UTF-8; the client would have replaced the bytes
		}
		reads := &fuzzReads{}
		session := connectSession(t, reads)
		failWith(t, session, "list_promise_books", map[string]any{"nodeId": node, "date": date}, "not-found")
		if len(reads.books) != 1 || reads.books[0] != node+"|"+date {
			t.Fatalf("list_promise_books(%q, %q) reached the use case as %v", node, date, reads.books)
		}
	})
}

// FuzzEstimateDeliveryArguments: the destination prefix, quantity and tier reach the use case exactly as sent; the
// adapter adds, drops and rewrites nothing.
func FuzzEstimateDeliveryArguments(f *testing.F) {
	f.Add("787", "ci-1", 2, "NEXT_DAY")
	f.Add("", "", 0, "")
	f.Add("7 8", "ci-\u00e9", -1, "CONSOLIDATED")
	f.Add("787", "ci-1", 1<<31, "teleport")
	f.Fuzz(func(t *testing.T, prefix, item string, quantity int, tier string) {
		if !utf8.ValidString(prefix) || !utf8.ValidString(item) || !utf8.ValidString(tier) {
			t.Skip()
		}
		reads := &fuzzReads{}
		session := connectSession(t, reads)
		args := map[string]any{
			"destinationPostalPrefix": prefix, "items": []map[string]any{{"catalogItemId": item, "quantity": quantity}}, "tiers": []string{tier},
		}
		res, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: "estimate_delivery", Arguments: args})
		if err != nil {
			t.Fatalf("estimate_delivery: transport error %v", err)
		}
		if !res.IsError {
			t.Fatalf("estimate_delivery found something on a read side that finds nothing")
		}
		if len(reads.estimate) != 1 {
			t.Fatalf("the use case was reached %d times", len(reads.estimate))
		}
		cmd := reads.estimate[0]
		if cmd.DestinationPostalPrefix != prefix || len(cmd.Items) != 1 || cmd.Items[0].CatalogItemID != item || cmd.Items[0].Quantity != quantity ||
			len(cmd.Tiers) != 1 || string(cmd.Tiers[0]) != tier {
			t.Fatalf("estimate_delivery(%q, %q x%d, %q) reached the use case as %+v", prefix, item, quantity, tier, cmd)
		}
		if got := fuzzText(res); !strings.HasPrefix(got, "not-found: ") {
			t.Fatalf("tool error %q does not carry the not-found slug", got)
		}
	})
}

func fuzzText(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

var _ inboundmcp.Reads = (*fuzzReads)(nil)
