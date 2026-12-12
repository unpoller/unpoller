//nolint:testpackage // white-box: exercises the unexported exporter builder.
package otelunifi

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestGRPCExporterDialsHostOfURL(t *testing.T) {
	t.Parallel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	accepted := make(chan struct{}, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}

		accepted <- struct{}{}

		_ = conn.Close()
	}()

	// A URL with a scheme, as the HTTP exporter accepts, must reach host:port.
	u := &OtelOutput{OtelUnifi: &OtelUnifi{Config: &Config{URL: "http://" + ln.Addr().String(), Protocol: protoGRPC}}}

	exp, err := u.buildExporter(t.Context())
	require.NoError(t, err)

	t.Cleanup(func() { _ = exp.Shutdown(context.Background()) })

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	// The listener is not a gRPC server, so the export itself fails; only the dial matters.
	_ = exp.Export(ctx, &metricdata.ResourceMetrics{})

	select {
	case <-accepted:
	case <-time.After(time.Second):
		t.Fatal("the gRPC exporter never connected to the host in the URL")
	}
}
