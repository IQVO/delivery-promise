package kafka

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	ce "github.com/cloudevents/sdk-go/v2/event"
)

// dataError describes why e's data could not be decoded into a T without
// quoting any of it. The SDK's own DataAs error embeds the WHOLE payload, and
// encoding/json quotes values, so neither text may reach a log line, a span or
// a dead-letter header.
func dataError[T any](e ce.Event) error {
	var v T
	err := json.Unmarshal(e.Data(), &v)

	var syntax *json.SyntaxError
	var mismatch *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		return fmt.Errorf("data is not valid JSON (offset %d)", syntax.Offset)
	case errors.As(err, &mismatch):
		return fmt.Errorf("data field %q does not have type %s", mismatch.Field, kindOf(mismatch.Type))
	default:
		return errors.New("data does not match the expected shape")
	}
}

func kindOf(t reflect.Type) string {
	if t == nil {
		return "unknown"
	}
	return t.Kind().String()
}
