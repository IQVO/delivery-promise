package kafka

import (
	"context"
	"fmt"
	"time"

	ce "github.com/cloudevents/sdk-go/v2/event"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
)

// deliveryChangeHandlers registers customer-ordering's accepted delivery
// change (ADR 0037). A date or group number that can never be applied is
// poison, not a retry.
func deliveryChangeHandlers(s *usecases.Service, h map[string]HandlerFunc) {
	h[typ("commerce", "customer-ordering", "customerorder", "DeliveryChangeApplied")] = func(ctx context.Context, m usecases.Meta, e ce.Event) error {
		v, err := decodeData(e, func(v usecases.DeliveryChangeApplied) []string {
			return ids(v.OrderID, v.PromiseID, v.NotBeforeDate)
		})
		if err != nil {
			return err
		}
		if _, err := time.Parse(time.DateOnly, v.NotBeforeDate); err != nil || v.GroupNo < 1 {
			return fmt.Errorf("%w: notBeforeDate must be a date and groupNo at least 1", errBadPayload)
		}
		return s.OnDeliveryChangeApplied(ctx, m, v)
	}
}
