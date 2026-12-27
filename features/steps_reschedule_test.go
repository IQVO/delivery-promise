package features_test

import "github.com/claudioed/delivery-promise/internal/application/usecases"

func (w *world) cancelWave(id string) error {
	return w.given("cancel wave "+id, func() error {
		return w.svc.OnWaveCancelled(w.ctx(), w.meta("DeliveryWaveCancelled"), usecases.WaveCancelled{WaveID: id})
	})
}
