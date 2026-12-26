package http

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/claudioed/delivery-promise/internal/application/errdesc"
)

// Recoverer turns a handler panic into the internal-error problem (RFC 9457)
// instead of a dropped connection; the request logger records it as a 500.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler { //nolint:errorlint // sentinel compared by identity on purpose
				panic(rec)
			}
			slog.ErrorContext(r.Context(), "handler panicked", "panic", logReplacer.Replace(panicText(rec)), "method", logReplacer.Replace(r.Method), "route", logRoute(r))
			writeProblem(w, r, internalProblem, "an unexpected error occurred")
		}()
		next.ServeHTTP(w, r)
	})
}

// panicText describes a recovered value without the values an error quotes.
func panicText(rec any) string {
	if err, ok := rec.(error); ok {
		return errdesc.Safe(err)
	}
	return fmt.Sprintf("%T panic", rec)
}
