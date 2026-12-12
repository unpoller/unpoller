package inputunifi // nolint: testpackage

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/unpoller/unpoller/pkg/poller"
)

// A negative controller number (for example "-j devices:-1") must be reported
// as an unknown controller instead of indexing the slice with it and panicking.
func TestRawMetricsRejectsNegativeControllerNumber(t *testing.T) {
	t.Parallel()

	u := &InputUnifi{Config: &Config{Controllers: []*Controller{{URL: "https://127.0.0.1:8443"}}}}

	require.NotPanics(t, func() {
		_, err := u.RawMetrics(&poller.Filter{Kind: "devices", Unit: -1})
		require.ErrorIs(t, err, ErrControllerNumNotFound)
	})
}
