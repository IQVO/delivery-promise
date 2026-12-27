package views

import "time"

// LaterDays is the answer of GET /promises/{promiseId}/later-days.
type LaterDays struct {
	Days []LaterDay `json:"days"`
}

// LaterDay is one later local day and the window the delivery would have.
type LaterDay struct {
	DeliveryDay string    `json:"deliveryDay"`
	WindowStart time.Time `json:"windowStart"`
	WindowEnd   time.Time `json:"windowEnd"`
	TimeZone    string    `json:"timeZone"`
}
