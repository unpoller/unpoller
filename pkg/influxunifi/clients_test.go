//nolint:testpackage // white-box: exercises the unexported batch functions.
package influxunifi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
)

func TestBatchClientKeepsHostnameOfRenamedClient(t *testing.T) {
	t.Parallel()

	r := &captureReport{}
	(&InfluxUnifi{}).batchClient(r, &unifi.Client{Name: "Living room TV", Hostname: "LGwebOSTV"})

	require.Len(t, r.sent, 1)
	assert.Equal(t, "Living room TV", r.sent[0].Tags["name"])
	assert.Equal(t, "LGwebOSTV", r.sent[0].Fields["hostname"])
}
