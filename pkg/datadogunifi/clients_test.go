//nolint:testpackage // white-box: exercises the unexported batch functions.
package datadogunifi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
)

func TestBatchClientKeepsHostnameOfRenamedClient(t *testing.T) {
	t.Parallel()

	r := &gaugeReport{gauges: map[string]recordedGauge{}}
	(&DatadogUnifi{}).batchClient(r, &unifi.Client{Name: "Living room TV", Hostname: "LGwebOSTV"})

	require.NotEmpty(t, r.gauges)

	for _, g := range r.gauges {
		assert.Contains(t, g.tags, "name:Living room TV")
		assert.Contains(t, g.tags, "hostname:LGwebOSTV")
	}
}
