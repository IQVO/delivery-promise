package features_test

import "github.com/claudioed/delivery-promise/internal/application/usecases"

// applyDeliveryChange is customer-ordering's DeliveryChangeApplied for the
// scenario's promise; before a confirmation it names no order.
func (w *world) applyDeliveryChange(day string) error {
	p, err := w.svc.GetPromise(w.ctx(), w.promiseID)
	if err != nil {
		return err
	}
	w.run(func() error {
		return w.svc.OnDeliveryChangeApplied(w.ctx(), w.meta("DeliveryChangeApplied"), usecases.DeliveryChangeApplied{
			ChangeID: "c-1", OrderID: p.OrderID, GroupNo: p.GroupNo, PromiseID: w.promiseID, NotBeforeDate: day,
		})
	})
	return w.lastErr
}

func (w *world) cancelWave(id string) error {
	return w.given("cancel wave "+id, func() error {
		return w.svc.OnWaveCancelled(w.ctx(), w.meta("DeliveryWaveCancelled"), usecases.WaveCancelled{WaveID: id})
	})
}
