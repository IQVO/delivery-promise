package kafka_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	outboundkafka "github.com/claudioed/delivery-promise/internal/adapters/outbound/kafka"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/outbox"
	"github.com/claudioed/delivery-promise/internal/adapters/tracectx"
)

type spanWriter struct {
	msgs []kafkago.Message
	err  error
}

func (w *spanWriter) WriteMessages(_ context.Context, msgs ...kafkago.Message) error {
	w.msgs = append(w.msgs, msgs...)
	return w.err
}

// The relay publishes each row in one producer span, child of the trace stored
// on the row, and the message carries that span.
func TestRelaySinkOpensAProducerSpanUnderTheStoredTrace(t *testing.T) {
	const stored = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	tp, prop := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() { otel.SetTracerProvider(tp); otel.SetTextMapPropagator(prop) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})

	w := &spanWriter{err: errors.New("broker down")}
	row := outbox.Message{Topic: "t", Headers: []outbox.Header{{Key: "traceparent", Value: stored}}}
	err := outboundkafka.NewRelaySink(w).Send(context.Background(), row)

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	span := spans[0]
	if span.Name() != "t publish" || span.SpanKind() != trace.SpanKindProducer || span.Status().Code != codes.Error {
		t.Errorf("span = %q %v %v", span.Name(), span.SpanKind(), span.Status())
	}
	if span.Parent().SpanID().String() != "00f067aa0ba902b7" {
		t.Errorf("parent = %s, want the stored span", span.Parent().SpanID())
	}
	sent := w.msgs[0].Headers
	if len(sent) != 1 || !strings.Contains(string(sent[0].Value), span.SpanContext().SpanID().String()) {
		t.Errorf("headers = %v, want the publish span's traceparent only", sent)
	}
	got := trace.SpanContextFromContext(tracectx.Context(context.Background(), err))
	if got.SpanID() != span.SpanContext().SpanID() {
		t.Errorf("the error does not carry the publish span: %v", got)
	}
	if row.Headers[0].Value != stored {
		t.Error("the outbox row's headers were mutated")
	}
}
