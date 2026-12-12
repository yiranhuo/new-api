package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/openai"
)

// Both adaptors must advertise the capability, or the relay will never rewrite
// a body for them and the whole feature silently does nothing.
func TestForceStreamAdaptorsAdvertiseCapability(t *testing.T) {
	adaptors := map[string]channel.Adaptor{
		"claude": &claude.Adaptor{},
		"openai": &openai.Adaptor{},
	}
	for name, adaptor := range adaptors {
		forcer, ok := adaptor.(channel.UpstreamStreamForcer)
		if !ok {
			t.Fatalf("%s adaptor does not implement UpstreamStreamForcer", name)
		}
		if !forcer.SupportsUpstreamStreamAggregation() {
			t.Fatalf("%s adaptor claims it cannot aggregate", name)
		}
	}
}
