//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/adapters/outbound/kafka"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/outbox"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/postgres"
	"github.com/claudioed/delivery-promise/internal/testing/kafkatest"
	"github.com/claudioed/delivery-promise/internal/testing/pgtest"
)

// The relay sends one message per WriteMessages call (that is what keeps the
// stop-at-first-failure order), so the production writer must not linger on a
// batch that will never fill: with kafka-go's 1s default BatchTimeout the
// backlog drains at one event per second.
func TestRelayDrainsABacklogThroughTheProductionWriter(t *testing.T) {
	const rows = 50
	pool := pgtest.NewPool(t)
	ob := postgres.NewOutbox(pool, kafka.NewEncoder())
	ctx := context.Background()
	topic := kafkatest.Topic(t, "relay-throughput")
	ids := make([]string, rows)
	for i := range ids {
		ids[i] = fmt.Sprintf("prm-%d", i)
	}
	if err := ob.Append(ctx, releasedEvents(ids...)...); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE outbox_events SET topic = $1`, topic); err != nil {
		t.Fatal(err)
	}
	writer := kafka.NewWriter(kafkatest.BrokerList(t))
	t.Cleanup(func() { _ = writer.Close() })
	relay := outbox.NewOutboxRelay(ob, kafka.NewRelaySink(writer), nil)

	start := time.Now()
	n, err := relay.RelayOnce(ctx)
	took := time.Since(start)

	if err != nil || n != rows {
		t.Fatalf("published %d of %d: %v", n, rows, err)
	}
	t.Logf("published %d rows in %s (%.1f events/s)", n, took, float64(n)/took.Seconds())
	if took > 10*time.Second {
		t.Fatalf("draining %d rows took %s, want under 10s", rows, took)
	}
	kafkatest.ReadN(t, topic, rows, 30*time.Second)
}
