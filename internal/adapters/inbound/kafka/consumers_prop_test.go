package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"pgregory.net/rapid"
)

const propTopologyPrefix = "com.retailnetwork.logistics.node-topology.node."

var propNodes = []string{"N-1", "N-2", "N-3"}

// propTopologyEvent draws one consumed node-topology message with the CloudEvents id evt-<i>.
func propTopologyEvent(t *rapid.T, i int) []byte {
	node := rapid.SampledFrom(propNodes).Draw(t, fmt.Sprintf("node%d", i))
	typ, data := propTopologyPrefix+"NodeRegistered", any(registered(node))
	if kind := rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("kind%d", i)); kind > 0 {
		typ, data = propTopologyPrefix+[]string{"", "NodeActivated", "NodeSuspended", "NodeRetired"}[kind], map[string]any{"nodeId": node}
	}
	body, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return fuzzEnvelope(fmt.Sprintf("evt-%d", i), typ, "s", body)
}

// propDeliver hands one message to a consumer and fails the test on any error.
func propDeliver(t *rapid.T, c *Consumer, raw []byte) {
	t.Helper()
	if err := c.HandleMessage(context.Background(), raw); err != nil {
		t.Fatalf("delivery of %s: %v", raw, err)
	}
}

// TestRedeliveryChangesNothingProp: the topics are at-least-once. Any sequence of consumed topology events, with messages
// redelivered later in any order and any number of times (a stale NodeActivated after a NodeSuspended, say), leaves the
// read model and the store exactly as delivering each message once does (the inbox keys on the CloudEvents id), and no
// delivery fails.
func TestRedeliveryChangesNothingProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 12).Draw(t, "messages")
		seq := make([][]byte, n)
		for i := range seq {
			seq[i] = propTopologyEvent(t, i)
		}
		once, onceStore := newService(nil)
		many, manyStore := newService(nil)
		cOnce := &Consumer{Name: "once", Handlers: Handlers(once), DLQ: &fakeDLQ{}, Logger: discard()}
		cMany := &Consumer{Name: "many", Handlers: Handlers(many), DLQ: &fakeDLQ{}, Logger: discard()}
		for _, raw := range seq {
			propDeliver(t, cOnce, raw)
			propDeliver(t, cMany, raw)
		}
		for range rapid.IntRange(0, 2*n).Draw(t, "redeliveries") {
			propDeliver(t, cMany, seq[rapid.IntRange(0, n-1).Draw(t, "again")])
		}
		if a, b := onceStore.Counts(), manyStore.Counts(); a != b {
			t.Fatalf("delivering each message once gives %+v, delivering them again gives %+v", a, b)
		}
		for _, id := range propNodes {
			a, errA := onceStore.Network().GetNode(context.Background(), id)
			b, errB := manyStore.Network().GetNode(context.Background(), id)
			if !reflect.DeepEqual(a, b) || (errA == nil) != (errB == nil) {
				t.Fatalf("node %s after redelivery: %+v (%v), once: %+v (%v)", id, b, errB, a, errA)
			}
		}
	})
}
