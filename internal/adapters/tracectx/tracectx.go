// Package tracectx carries the span context of a failed operation out of the
// span that observed it, so a failure logged (or dead-lettered) by the caller,
// after the span ended, still carries its trace_id and span_id.
package tracectx

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/trace"
)

type spanError struct {
	error
	sc trace.SpanContext
}

func (e spanError) Unwrap() error { return e.error }

// Wrap returns err carrying the span context active on ctx. The message and the
// errors.Is/As chain are unchanged; a nil error or a ctx without a valid span
// returns err as it is.
func Wrap(ctx context.Context, err error) error {
	sc := trace.SpanContextFromContext(ctx)
	if err == nil || !sc.IsValid() {
		return err
	}
	return spanError{error: err, sc: sc}
}

// Context returns ctx carrying the span context Wrap stored in err, or ctx
// itself when there is none. Cancellation and values of ctx are kept.
func Context(ctx context.Context, err error) context.Context {
	var se spanError
	if !errors.As(err, &se) {
		return ctx
	}
	return trace.ContextWithSpanContext(ctx, se.sc)
}
