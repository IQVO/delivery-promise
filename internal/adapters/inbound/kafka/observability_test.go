package kafka

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ce "github.com/cloudevents/sdk-go/v2/event"
	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/delivery-promise/internal/adapters/tracectx"
)

type capturingDLQ struct{ msgs []kafkago.Message }

func (c *capturingDLQ) WriteMessages(_ context.Context, msgs ...kafkago.Message) error {
	c.msgs = append(c.msgs, msgs...)
	return nil
}

func (c *capturingDLQ) Close() error { return nil }

// The SDK's DataAs error quotes the whole payload; ours must quote none of it.
func TestDecodeErrorsNeverQuoteThePayload(t *testing.T) {
	const secret = "jane.doe@example.com"
	for name, data := range map[string]string{
		"wrong type": `{"n":"jane.doe@example.com"}`,
		"bad time":   `{"at":"jane.doe@example.com"}`,
		"not json":   secret,
	} {
		t.Run(name, func(t *testing.T) {
			e := ce.New()
			e.DataEncoded = []byte(data)
			e.SetDataContentType("application/json")
			_, err := decodeData[struct {
				N  int       `json:"n"`
				At time.Time `json:"at"`
			}](e, nil)
			if !errors.Is(err, errBadPayload) {
				t.Fatalf("err = %v, want errBadPayload", err)
			}
			if strings.Contains(err.Error(), "jane") {
				t.Fatalf("error quotes the payload: %v", err)
			}
		})
	}
}

// A dead letter is a published message: it has its own producer span under the
// failed consume span, and carries that span as its traceparent.
func TestDeadLetterIsAProducerSpanUnderTheFailedConsumeSpan(t *testing.T) {
	tp, prop := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() { otel.SetTracerProvider(tp); otel.SetTextMapPropagator(prop) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})

	msg := kafkago.Message{Topic: "t", Headers: []kafkago.Header{{Key: "traceparent", Value: []byte(publisherTraceparent)}}}
	cause := processTraced(context.Background(), "t", msg, func(context.Context) error { return errors.New("boom") })

	dlq := &capturingDLQ{}
	if err := publishDeadLetter(tracectx.Context(context.Background(), cause), dlq, "t.dlq", msg, cause); err != nil {
		t.Fatal(err)
	}

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want consume and publish", len(spans))
	}
	consume, publish := spans[0], spans[1]
	if publish.Name() != "t.dlq publish" || publish.SpanKind() != trace.SpanKindProducer {
		t.Fatalf("span = %v %q", publish.SpanKind(), publish.Name())
	}
	if publish.Parent().SpanID() != consume.SpanContext().SpanID() {
		t.Errorf("parent = %s, want the consume span %s", publish.Parent().SpanID(), consume.SpanContext().SpanID())
	}
	var parents []string
	for _, h := range dlq.msgs[0].Headers {
		if h.Key == "traceparent" {
			parents = append(parents, string(h.Value))
		}
	}
	if len(parents) != 1 || !strings.Contains(parents[0], publish.SpanContext().SpanID().String()) {
		t.Errorf("traceparent headers = %v, want only the publish span's", parents)
	}
	if string(msg.Headers[0].Value) != publisherTraceparent {
		t.Error("the source message's headers were mutated")
	}
}
