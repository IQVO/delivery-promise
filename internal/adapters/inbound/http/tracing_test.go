package http_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	inboundhttp "github.com/claudioed/delivery-promise/internal/adapters/inbound/http"
)

// Probes open no span, and a server span never records the query string.
func TestServerSpansSkipProbesAndQueryStrings(t *testing.T) {
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	router := inboundhttp.NewRouter(&inboundhttp.Server{}, nil, "")

	for _, target := range []string{"/healthz", "/readyz", "/nothing?email=jane.doe@example.com"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want only the non-probe request", len(spans))
	}
	for _, kv := range spans[0].Attributes() {
		if strings.Contains(kv.Value.String(), "jane.doe") {
			t.Errorf("attribute %s records the query: %s", kv.Key, kv.Value.String())
		}
	}
}
