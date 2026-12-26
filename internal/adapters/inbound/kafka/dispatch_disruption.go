package kafka

import "github.com/claudioed/delivery-promise/internal/application/usecases"

// disruptionHandlers registers node-topology's disruption events (ADR 0038).
func disruptionHandlers(s *usecases.Service, h map[string]HandlerFunc) {
	forecast := handle(func(v usecases.DisruptionForecast) []string { return ids(v.DisruptionID) }, s.OnDisruptionForecast)
	h[typ("logistics", "node-topology", "disruption", "DisruptionDeclared")] = forecast
	h[typ("logistics", "node-topology", "disruption", "DisruptionRevised")] = forecast
	h[typ("logistics", "node-topology", "disruption", "DisruptionEnded")] = handle(func(v usecases.DisruptionEnded) []string { return ids(v.DisruptionID) }, s.OnDisruptionEnded)
}
