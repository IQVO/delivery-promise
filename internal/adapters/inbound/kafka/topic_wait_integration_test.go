//go:build integration

package kafka_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	ce "github.com/cloudevents/sdk-go/v2/event"

	"github.com/claudioed/delivery-promise/internal/adapters/inbound/kafka"
	"github.com/claudioed/delivery-promise/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/delivery-promise/internal/analytics/report"
	"github.com/claudioed/delivery-promise/internal/application/usecases"
)

// A consumer group that joins while its topics do not exist yet must pick them
// up once they appear, without a restart (ADR 0035). Both group consumers (the
// domain consumer of cmd/api, reading the eight producers' topics, and the
// analytics projector of cmd/dp-projector, reading this context's own two
// topics) start BEFORE their topics exist; the topics and one valid event per
// topic appear afterwards; every event must be applied. See the helpers file for
// why the broker has auto-creation off and a bootstrapped coordinator.

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// seen counts the event ids a recording handler has been given.
type seen struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (s *seen) add(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids == nil {
		s.ids = map[string]bool{}
	}
	s.ids[id] = true
}

func (s *seen) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ids[id]
}

// Apply records the event id: *seen is also the analytics projection.
func (s *seen) Apply(_ context.Context, e report.Event) (bool, error) {
	s.add(e.EventID)
	return true, nil
}

func envelope(t *testing.T, id, entity, name, subject string, data map[string]any) []byte {
	t.Helper()
	b, err := cloudevents.New(cloudevents.Spec{ID: id, Entity: entity, EventName: name, Subject: subject,
		Time: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC), Stream: cloudevents.StreamEvents, Version: 1, Data: data})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// runUntilCleanup runs c in a goroutine and stops it, then closes it, at cleanup.
func runUntilCleanup(ctx context.Context, t *testing.T, run func(context.Context) error, closeFn func() error) {
	t.Helper()
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = run(runCtx) }()
	t.Cleanup(func() { stop(); <-done; _ = closeFn() })
}

// eventually polls cond until it holds or the shared deadline passes: one 60 s
// budget for all the events, so a defective consumer fails in a minute.
func eventually(t *testing.T, deadline time.Time, what string, cond func() bool) {
	t.Helper()
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !cond() {
		t.Errorf("%s picked its topic up after it appeared: not processed within 60s", what)
	}
}

func TestConsumersPickUpTopicsCreatedAfterStart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	brokers := startBrokerNoAutoCreate(ctx, t)
	bootstrapGroupCoordinator(ctx, t, brokers)

	// The domain consumer: one recording handler on a type the producers emit.
	domain := &seen{}
	kept := cloudevents.Type("promise", "PromiseKept")
	handlers := map[string]kafka.HandlerFunc{kept: func(_ context.Context, _ usecases.Meta, e ce.Event) error {
		domain.add(e.ID())
		return nil
	}}
	dc := kafka.NewConsumer("delivery-promise", brokers, kafka.Topics(), "itest-late-domain", handlers, quiet())
	runUntilCleanup(ctx, t, dc.Run, dc.Close)

	// The analytics projector, reading this context's own two topics.
	proj := &seen{}
	ac := kafka.NewAnalyticsConsumer(brokers, kafka.OwnTopics(), kafka.AnalyticsDLQTopic, "itest-late-analytics", proj, quiet())
	runUntilCleanup(ctx, t, ac.Run, ac.Close)

	// No createTopic here on purpose: none of the topics may exist when its
	// consumer starts. The group joins succeed (the coordinator is up) and
	// assign nothing.
	time.Sleep(3 * time.Second)

	for _, topic := range kafka.Topics() {
		createTopic(t, brokers, topic)
		publishOne(ctx, t, brokers, topic, envelope(t, "ev-late-domain-"+topic, "promise", "PromiseKept", "prm-1", map[string]any{"promiseId": "prm-1"}))
	}
	for _, topic := range kafka.OwnTopics() {
		createTopic(t, brokers, topic)
		publishOne(ctx, t, brokers, topic, envelope(t, "ev-late-analytics-"+topic, "promise", "PromiseBroken", "prm-1", map[string]any{
			"promiseId": "prm-1", "orderId": "ord-1", "nodeId": "N-1", "deliverByLatest": "2026-11-05T02:00:00Z", "lateByMinutes": 0, "cause": "LOST"}))
	}

	deadline := time.Now().Add(60 * time.Second)
	for _, topic := range kafka.Topics() {
		id := "ev-late-domain-" + topic
		eventually(t, deadline, "domain consumer, "+topic+": "+id, func() bool { return domain.has(id) })
	}
	for _, topic := range kafka.OwnTopics() {
		id := "ev-late-analytics-" + topic
		eventually(t, deadline, "analytics consumer, "+topic+": "+id, func() bool { return proj.has(id) })
	}
}
