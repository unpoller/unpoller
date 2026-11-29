package promunifi

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/unpoller/unpoller/pkg/poller"
)

// NewConsoleCollectorForTest exposes the real collection/export path to external
// tests without starting Run's HTTP server or registering global collectors.
func NewConsoleCollectorForTest(metrics *poller.Metrics) prometheus.Collector {
	return &consoleTestCollector{&promUnifi{
		Config:    &Config{Buffer: 50, ReportErrors: true},
		Collector: &stubCollect{metrics: metrics},
		Console:   descConsole("unpoller_"),
	}}
}

type consoleTestCollector struct {
	*promUnifi
}

func (c *consoleTestCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.Console.Info

	ch <- c.Console.UpdateAvailable

	ch <- c.Console.ApplicationInfo

	ch <- c.Console.ApplicationUpdateAvailable
}

// NewTopologyCollectorForTest exposes the real topology collection/export path
// to external tests without starting Run's HTTP server or registering global collectors.
func NewTopologyCollectorForTest(metrics *poller.Metrics) prometheus.Collector {
	return &topologyTestCollector{&promUnifi{
		Config:    &Config{Buffer: 50, ReportErrors: true},
		Collector: &stubCollect{metrics: metrics},
		Topology:  descTopology("unpoller_"),
	}}
}

type topologyTestCollector struct {
	*promUnifi
}

func (c *topologyTestCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{
		c.Topology.VerticesTotal,
		c.Topology.EdgesTotal,
		c.Topology.DevicesTotal,
		c.Topology.ClientsTotal,
		c.Topology.HasUnknownSwitch,
		c.Topology.ConnectionsWired,
		c.Topology.ConnectionsWireless,
		c.Topology.ConnectionsByBand,
		c.Topology.LinkExperienceScore,
		c.Topology.LinkRateMbps,
		c.Topology.WiredFullDuplex,
	} {
		ch <- d
	}
}
