//nolint:testpackage // white-box: exercises the unexported exporter builder.
package otelunifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestHTTPExporterSendsToURL(t *testing.T) {
	t.Parallel()

	paths := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
	}))

	t.Cleanup(srv.Close)

	for _, url := range []string{srv.URL, strings.TrimPrefix(srv.URL, "http://")} {
		u := &OtelOutput{OtelUnifi: &OtelUnifi{Config: &Config{URL: url, Protocol: protoHTTP}}}

		exp, err := u.buildExporter(t.Context())
		require.NoError(t, err)

		require.NoError(t, exp.Export(t.Context(), &metricdata.ResourceMetrics{}), url)
		assert.Equal(t, "/v1/metrics", <-paths, url)
		require.NoError(t, exp.Shutdown(context.Background()))
	}
}

func TestHTTPExporterUsesTLSForHTTPS(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)

	u := &OtelOutput{OtelUnifi: &OtelUnifi{Config: &Config{URL: srv.URL, Protocol: protoHTTP}}}

	exp, err := u.buildExporter(t.Context())
	require.NoError(t, err)

	t.Cleanup(func() { _ = exp.Shutdown(context.Background()) })

	// The test server's certificate is self-signed, so a TLS client rejects it.
	// A plain-text client would get an HTTP 400 back instead.
	assert.ErrorContains(t, exp.Export(t.Context(), &metricdata.ResourceMetrics{}), "certificate")
}
