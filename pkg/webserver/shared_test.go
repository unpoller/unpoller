package webserver_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unpoller/pkg/webserver"
)

type failingResponseWriter struct {
	header http.Header
	n      int
	err    error
}

func (f *failingResponseWriter) Header() http.Header {
	if f.header == nil {
		f.header = make(http.Header)
	}

	return f.header
}

func (f *failingResponseWriter) Write(_ []byte) (int, error) {
	return f.n, f.err
}

func (f *failingResponseWriter) WriteHeader(_ int) {}

func TestResponseWriterWriteSuccessReturnsNilError(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	rw := &webserver.ResponseWriter{Writer: recorder}

	size, err := rw.Write([]byte("OK"))

	require.NoError(t, err)
	assert.Equal(t, 2, size)
	assert.Equal(t, 2, rw.Size)
	assert.Equal(t, "OK", recorder.Body.String())
}

func TestResponseWriterWriteErrorWrapsUnderlyingError(t *testing.T) {
	t.Parallel()

	writeErr := errors.New("broken pipe")
	rw := &webserver.ResponseWriter{
		Writer: &failingResponseWriter{n: 3, err: writeErr},
	}

	size, err := rw.Write([]byte("hello"))

	require.ErrorIs(t, err, writeErr)
	assert.Equal(t, 3, size)
	assert.Equal(t, 3, rw.Size)
}
