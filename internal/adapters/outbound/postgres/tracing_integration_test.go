//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/claudioed/delivery-promise/internal/adapters/outbound/postgres"
	"github.com/claudioed/delivery-promise/internal/testing/pgtest"
)

// A query is a child span carrying the statement, never its bound values.
func TestPoolTracesStatementsWithoutValues(t *testing.T) {
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	ctx, parent := provider.Tracer("test").Start(context.Background(), "parent")

	pool, err := postgres.NewPool(ctx, pgtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var got string
	if err := pool.QueryRow(ctx, "SELECT $1::text", "jane.doe@example.com").Scan(&got); err != nil {
		t.Fatal(err)
	}
	parent.End()

	found := false
	for _, span := range recorder.Ended() {
		for _, kv := range span.Attributes() {
			found = found || strings.Contains(kv.Value.String(), "SELECT $1::text")
			if strings.Contains(kv.Value.String(), "jane.doe") {
				t.Errorf("attribute %s records a bound value", kv.Key)
			}
		}
	}
	if !found {
		t.Error("no span carries the statement")
	}
}
