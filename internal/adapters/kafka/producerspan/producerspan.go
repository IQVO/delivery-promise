// Package producerspan starts the one producer span of a published Kafka
// message and writes its W3C context into the message headers.
package producerspan

import (
	"context"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "delivery-promise/kafka/producer"

// carrier reads and replaces headers of the message it points at.
type carrier struct{ msg *kafkago.Message }

func (c carrier) Get(key string) string {
	for _, h := range c.msg.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func (c carrier) Set(key, value string) {
	for i := range c.msg.Headers {
		if c.msg.Headers[i].Key == key {
			c.msg.Headers[i].Value = []byte(value)
			return
		}
	}
	c.msg.Headers = append(c.msg.Headers, kafkago.Header{Key: key, Value: []byte(value)})
}

func (c carrier) Keys() []string {
	keys := make([]string, 0, len(c.msg.Headers))
	for _, h := range c.msg.Headers {
		keys = append(keys, h.Key)
	}
	return keys
}

// FromHeaders returns ctx carrying the trace context stored in msg's headers,
// the parent of a message that was enqueued earlier (the outbox).
func FromHeaders(ctx context.Context, msg kafkago.Message) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, carrier{msg: &msg})
}

// Start begins the "<topic> publish" span under the span of ctx and replaces
// msg's traceparent with it, on a copy of the header slice. The returned func
// ends the span, marking it failed when the write failed.
func Start(ctx context.Context, msg *kafkago.Message) (context.Context, func(error)) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, msg.Topic+" publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			semconv.MessagingSystemKafka,
			semconv.MessagingDestinationName(msg.Topic),
			semconv.MessagingOperationName("publish"),
		),
	)
	msg.Headers = append([]kafkago.Header(nil), msg.Headers...)
	otel.GetTextMapPropagator().Inject(ctx, carrier{msg: msg})
	return ctx, func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "publish failed")
		}
		span.End()
	}
}
