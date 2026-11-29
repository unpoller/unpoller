//go:build unix

package poller_test

import (
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func createTestFIFO(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, syscall.Mkfifo(path, 0o600))
}
