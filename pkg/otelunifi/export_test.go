package otelunifi

import (
	"context"

	"go.opentelemetry.io/otel/metric"

	"github.com/unpoller/unpoller/pkg/poller"
)

// ExportTopologyForTest exposes exportTopology to external tests without
// mutating the global OTel MeterProvider.
func ExportTopologyForTest(ctx context.Context, meter metric.Meter, m *poller.Metrics) *Report {
	u := &OtelOutput{OtelUnifi: &OtelUnifi{Config: &Config{}}}
	r := &Report{}

	u.exportTopology(ctx, meter, m, r)

	return r
}
