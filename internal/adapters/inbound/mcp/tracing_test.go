package mcp_test

import (
	"context"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func recordToolSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	return recorder
}

// Each tool call is one span; a failure marks it without error text and a
// client-chosen name never reaches the span name.
func TestOneSpanPerToolCall(t *testing.T) {
	recorder := recordToolSpans(t)
	h := newHarness(t)

	call := func(name string, args map[string]any) {
		_, _ = h.session.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	}
	call("get_current_policy", nil)
	call("get_promise", map[string]any{"promiseId": "jane.doe@example.com"})
	call("drop jane.doe@example.com", nil)

	spans := recorder.Ended()
	want := []struct {
		name string
		code codes.Code
	}{{"mcp.tool get_current_policy", codes.Unset}, {"mcp.tool get_promise", codes.Error}, {"mcp.tool unknown", codes.Error}}
	if len(spans) != len(want) {
		t.Fatalf("spans = %d, want %d", len(spans), len(want))
	}
	for i, w := range want {
		s := spans[i]
		if s.Name() != w.name || s.Status().Code != w.code || len(s.Events()) != 0 {
			t.Errorf("span %d = %q %v events=%d, want %q %v", i, s.Name(), s.Status(), len(s.Events()), w.name, w.code)
		}
		if d := s.Status().Description; d != "" && d != "tool call failed" {
			t.Errorf("span %d description = %q", i, d)
		}
	}
}

// Every registered tool keeps its own span name.
func TestEveryToolHasItsOwnSpanName(t *testing.T) {
	recorder := recordToolSpans(t)
	h := newHarness(t)

	tools, err := h.session.ListTools(context.Background(), nil)
	must(t, err)
	for i, tool := range tools.Tools {
		_, _ = h.session.CallTool(context.Background(), &sdk.CallToolParams{Name: tool.Name})
		if got := recorder.Ended()[i].Name(); got != "mcp.tool "+tool.Name {
			t.Errorf("span = %q, want mcp.tool %s", got, tool.Name)
		}
	}
}
