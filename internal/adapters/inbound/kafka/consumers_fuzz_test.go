package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/delivery-promise/internal/analytics/report"
)

// fuzzEnvelope wraps data in a valid CloudEvents 1.0 structured-mode envelope. Data that is not JSON travels as a
// JSON string, so the envelope itself is always valid and the bytes under test are the payload.
func fuzzEnvelope(id, typ, subject string, data []byte) []byte {
	env := map[string]any{
		"specversion": "1.0", "id": id, "source": "/fuzz", "type": typ, "subject": subject,
		"time": "2026-10-22T19:05:00Z", "datacontenttype": "application/json",
	}
	if json.Valid(data) {
		env["data"] = json.RawMessage(data)
	} else {
		env["data"] = string(data)
	}
	b, err := json.Marshal(env)
	if err != nil {
		return nil
	}
	return b
}

// fuzzConsumedTypes are the 34 consumed types plus one the consumer must ignore. The fuzzer picks one by index so a
// mutated payload reaches every decode path, not just the "unknown type" early return.
func fuzzConsumedTypes() []string {
	svc, _ := newService(nil)
	types := make([]string, 0, len(Handlers(svc))+1)
	for typ := range Handlers(svc) {
		types = append(types, typ)
	}
	sort.Strings(types)
	return append(types, "com.retailnetwork.somebody.else.Unrelated")
}

func fuzzTypeIndex(t testing.TB, types []string, want string) uint8 {
	for i, typ := range types {
		if typ == want {
			return uint8(i)
		}
	}
	t.Fatalf("type %s is not consumed", want)
	return 0
}

// FuzzConsumerHandleEventData: a well-formed CloudEvents 1.0 envelope around ANY data payload never panics the domain
// consumer, and with a dead-letter sink the outcome is either handled (nil) or classified as poison (errPoison,
// which dead-letters at once). Any other error would make the run loop retry a message that can never succeed.
func FuzzConsumerHandleEventData(f *testing.F) {
	types := fuzzConsumedTypes()
	f.Add(fuzzTypeIndex(f, types, nodeRegistered), "ev-1", "N-1", []byte(`{"nodeId":"N-1","nodeType":"FULFILLMENT_CENTER","operator":"VENDOR","regionId":"R-SC","timezone":"America/Chicago","postalCode":"78701","countryCode":"US"}`))
	f.Add(fuzzTypeIndex(f, types, "com.retailnetwork.logistics.node-topology.lane.LaneOpened"), "ev-2", "L-1", []byte(`{"laneId":7}`))
	f.Add(fuzzTypeIndex(f, types, "com.retailnetwork.commerce.customer-ordering.customerorder.CustomerOrderPlaced"), "ev-3", "ord-1", []byte(`{"orderId":"ord-1","lines":[{"catalogItemId":"ci-1","quantity":-1}]}`))
	f.Add(fuzzTypeIndex(f, types, "com.retailnetwork.logistics.shipping-and-tracking.journey.PackageDelivered"), "ev-4", "T-1", []byte(`{"trackingNumber":"T-1","deliveredAt":"not a time"}`))
	f.Add(fuzzTypeIndex(f, types, "com.retailnetwork.commerce.order-sourcing.assignment.FulfillmentLocked"), "ev-5", "a-1", []byte(`null`))
	f.Add(uint8(255), "", "", []byte(`[]`))
	f.Fuzz(func(t *testing.T, typeIdx uint8, id, subject string, data []byte) {
		typ := types[int(typeIdx)%len(types)]
		raw := fuzzEnvelope(id, typ, subject, data)
		if raw == nil {
			t.Skip()
		}
		svc, _ := newService(nil)
		c := &Consumer{Name: "fuzz", Handlers: Handlers(svc), DLQ: &fakeDLQ{}, Logger: discard()}
		if err := c.HandleMessage(context.Background(), raw); err != nil && !errors.Is(err, errPoison) {
			t.Fatalf("HandleMessage returned the retryable error %v for %s data %q", err, typ, data)
		}
	})
}

// FuzzConsumerHandleRawMessage: any bytes at all on a topic never panic the domain consumer and are skipped (nil).
func FuzzConsumerHandleRawMessage(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte(`{"specversion":"1.0","id":"1","source":"/s","type":"` + nodeRegistered + `"}`))
	f.Add([]byte(`{"specversion":"0.3","id":"1","source":"/s","type":"x"}`))
	f.Add([]byte{0x00, 0xff, '{'})
	f.Fuzz(func(t *testing.T, raw []byte) {
		svc, _ := newService(nil)
		c := &Consumer{Name: "fuzz", Handlers: Handlers(svc), DLQ: &fakeDLQ{}, Logger: discard()}
		if err := c.HandleMessage(context.Background(), raw); err != nil && !errors.Is(err, errPoison) {
			t.Fatalf("HandleMessage returned %v for raw %q", err, raw)
		}
	})
}

// fuzzProjection is a never-failing Projection that records what it was asked to apply.
type fuzzProjection struct{ applied []report.Event }

func (p *fuzzProjection) Apply(_ context.Context, e report.Event) (bool, error) {
	p.applied = append(p.applied, e)
	return true, nil
}

// fuzzDLQ is a never-failing dead-letter writer.
type fuzzDLQ struct{ written int }

func (d *fuzzDLQ) WriteMessages(_ context.Context, m ...kafkago.Message) error {
	d.written += len(m)
	return nil
}

func (d *fuzzDLQ) Close() error { return nil }

// fuzzAnalyticsTypes are the types the analytics consumer projects, plus one it must skip.
func fuzzAnalyticsTypes() []string {
	types := make([]string, 0, len(projectedKinds())+1)
	for typ := range projectedKinds() {
		types = append(types, typ)
	}
	sort.Strings(types)
	return append(types, "com.retailnetwork.somebody.else.Unrelated")
}

// FuzzAnalyticsConsumerHandleEventData: a well-formed envelope around ANY data payload never panics the analytics
// consumer and never makes it return an error while the projection and the dead-letter topic never fail (a poison
// message is dead-lettered, not retried forever). A message is projected XOR dead-lettered XOR skipped, and a projected
// event always passes its own validation.
func FuzzAnalyticsConsumerHandleEventData(f *testing.F) {
	types := fuzzAnalyticsTypes()
	for i := range types {
		f.Add(uint8(i), "ev-1", "prm-1", []byte(`{"promiseId":"prm-1","orderId":"ord-1","nodeId":"N-1","deliverByLatest":"2026-11-05T02:00:00Z","lateByMinutes":0,"cause":"LOST"}`))
	}
	f.Add(uint8(0), "", "", []byte(`null`))
	f.Add(uint8(1), "ev-2", "x", []byte(`{"promiseId":7}`))
	f.Fuzz(func(t *testing.T, typeIdx uint8, id, subject string, data []byte) {
		typ := types[int(typeIdx)%len(types)]
		raw := fuzzEnvelope(id, typ, subject, data)
		if raw == nil {
			t.Skip()
		}
		proj, dlq := &fuzzProjection{}, &fuzzDLQ{}
		c := analyticsConsumer(proj, dlq, nil)
		if err := c.HandleMessage(context.Background(), kafkago.Message{Value: raw}); err != nil {
			t.Fatalf("HandleMessage returned %v for never-failing fakes (type %s, subject %q, data %q)", err, typ, subject, data)
		}
		if len(proj.applied)+dlq.written > 1 {
			t.Fatalf("message projected %d times and dead-lettered %d times, want at most one outcome", len(proj.applied), dlq.written)
		}
		for _, e := range proj.applied {
			if err := e.Validate(); err != nil {
				t.Fatalf("projected an event that fails its own validation: %v", err)
			}
		}
	})
}

// FuzzAnalyticsConsumerHandleRawMessage: any bytes on the topic never panic the analytics consumer and never make it
// return an error (a non-CloudEvent is logged and skipped); nothing that is not a valid CloudEvent reaches the projection.
func FuzzAnalyticsConsumerHandleRawMessage(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte{0x00, 0xff, '{'})
	f.Add([]byte(`{"id":"1","type":"x"}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		proj, dlq := &fuzzProjection{}, &fuzzDLQ{}
		c := analyticsConsumer(proj, dlq, nil)
		if err := c.HandleMessage(context.Background(), kafkago.Message{Value: raw}); err != nil {
			t.Fatalf("HandleMessage returned %v for raw %q", err, raw)
		}
		if len(proj.applied)+dlq.written > 1 {
			t.Fatalf("raw %q gave %d projections and %d dead letters", raw, len(proj.applied), dlq.written)
		}
	})
}
