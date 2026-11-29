//go:build windows

package poller_test

import "testing"

func createTestFIFO(t *testing.T, _ string) {
	t.Helper()
	t.Skip("POSIX FIFOs are not supported on Windows")
}
