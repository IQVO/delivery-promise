package a2a_test

import (
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// A client-chosen skill id or argument name never reaches a span.
func TestSpansCarryNoClientText(t *testing.T) {
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	const secret = "jane.doe@example.com"

	h := newHarness(t)
	h.wire.skill(t, secret, map[string]any{})
	h.wire.skill(t, "promise_status", map[string]any{secret: 1})

	var names []string
	for _, span := range recorder.Ended() {
		names = append(names, span.Name())
		text := span.Name() + span.Status().Description
		for _, kv := range span.Attributes() {
			text += kv.Value.String()
		}
		if strings.Contains(text, secret) {
			t.Errorf("span %q carries client text: %s", span.Name(), text)
		}
	}
	if got := strings.Join(names, ","); got != "a2a.skill unknown,a2a.skill promise_status" {
		t.Errorf("spans = %s", got)
	}
}
