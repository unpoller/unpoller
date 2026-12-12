package otelunifi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/otelunifi"
	"github.com/unpoller/unpoller/pkg/poller"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

type otelLinkPoint struct {
	value float64
	attrs map[string]string
}

func unmarshalOtelTopology(t *testing.T, site, source, body string) *unifi.Topology {
	t.Helper()

	var topo unifi.Topology

	require.NoError(t, json.Unmarshal([]byte(body), &topo))

	topo.SiteName = site
	topo.SourceName = source

	return &topo
}

func collectTopologyLinkPoints(t *testing.T, rm metricdata.ResourceMetrics, metricName string) map[string]otelLinkPoint {
	t.Helper()

	keys := []string{"uplink_mac", "uplink_port", "downlink_mac", "downlink_port", "link_type", "site_name", "source"}
	out := make(map[string]otelLinkPoint)

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != metricName {
				continue
			}

			g, ok := m.Data.(metricdata.Gauge[float64])
			require.True(t, ok, "metric %s is not Gauge[float64]", metricName)

			for _, dp := range g.DataPoints {
				attrs := make(map[string]string, len(keys))

				for _, k := range keys {
					val, exists := dp.Attributes.Value(attribute.Key(k))
					require.True(t, exists, "metric %s missing attribute %q", metricName, k)

					attrs[k] = val.AsString()
				}

				key := attrs["uplink_mac"] + "/" + attrs["uplink_port"] + "->" + attrs["downlink_mac"] + "/" + attrs["downlink_port"]
				out[key] = otelLinkPoint{value: dp.Value, attrs: attrs}
			}
		}
	}

	return out
}

func TestExportTopologyLinkPortAttributes(t *testing.T) {
	t.Parallel()

	topo := unmarshalOtelTopology(t, "Default", "https://udm.example", `{
		"edges": [
			{
				"uplinkMac": "aa:bb:cc:00:00:01",
				"uplinkPortNumber": 24,
				"downlinkMac": "aa:bb:cc:00:00:02",
				"downlinkPortNumber": 1,
				"type": "WIRED",
				"duplex": "FULL_DUPLEX",
				"rateMbps": 10000
			},
			{
				"uplinkMac": "aa:bb:cc:00:00:01",
				"uplinkPortNumber": 25,
				"downlinkMac": "aa:bb:cc:00:00:02",
				"downlinkPortNumber": 2,
				"type": "WIRED",
				"duplex": "FULL_DUPLEX",
				"rateMbps": 10000
			},
			{
				"uplinkMac": "aa:bb:cc:00:00:02",
				"uplinkPortNumber": 8,
				"downlinkMac": "aa:bb:cc:00:00:10",
				"downlinkPortNumber": 0,
				"type": "WIRED",
				"rateMbps": 1000
			},
			{
				"uplinkMac": "aa:bb:cc:00:00:02",
				"uplinkPortNumber": 9,
				"downlinkMac": "aa:bb:cc:00:00:11",
				"downlinkPortNumber": -1,
				"type": "WIRED",
				"rateMbps": 100
			},
			{
				"uplinkMac": "aa:bb:cc:00:00:03",
				"uplinkPortNumber": 0,
				"downlinkMac": "aa:bb:cc:00:00:20",
				"downlinkPortNumber": 0,
				"type": "WIRELESS",
				"radioBand": "na",
				"experienceScore": 98
			},
			{
				"uplinkMac": "aa:bb:cc:00:00:03",
				"downlinkMac": "aa:bb:cc:00:00:21",
				"type": "WIRELESS",
				"radioBand": "6e",
				"experienceScore": 95
			}
		]
	}`)

	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	report := otelunifi.ExportTopologyForTest(t.Context(), provider.Meter("test"), &poller.Metrics{Topologies: []any{topo}})
	assert.Zero(t, report.Errors)

	var rm metricdata.ResourceMetrics

	require.NoError(t, reader.Collect(t.Context(), &rm))

	wired := collectTopologyLinkPoints(t, rm, "unifi_topology_link_rate_mbps")
	wireless := collectTopologyLinkPoints(t, rm, "unifi_topology_link_experience_score")

	require.Len(t, wired, 4)
	require.Len(t, wireless, 2)

	a := assert.New(t)

	p1, ok := wired["aa:bb:cc:00:00:01/24->aa:bb:cc:00:00:02/1"]
	require.True(t, ok)
	a.Equal(10000.0, p1.value)
	a.Equal(map[string]string{
		"uplink_mac":    "aa:bb:cc:00:00:01",
		"uplink_port":   "24",
		"downlink_mac":  "aa:bb:cc:00:00:02",
		"downlink_port": "1",
		"link_type":     "WIRED",
		"site_name":     "Default",
		"source":        "https://udm.example",
	}, p1.attrs)

	p2, ok := wired["aa:bb:cc:00:00:01/25->aa:bb:cc:00:00:02/2"]
	require.True(t, ok)
	a.Equal(10000.0, p2.value)
	a.Equal("25", p2.attrs["uplink_port"])
	a.Equal("2", p2.attrs["downlink_port"])

	pZeroDownlink, ok := wired["aa:bb:cc:00:00:02/8->aa:bb:cc:00:00:10/"]
	require.True(t, ok)
	a.Equal(1000.0, pZeroDownlink.value)
	a.Equal("8", pZeroDownlink.attrs["uplink_port"])
	a.Empty(pZeroDownlink.attrs["downlink_port"])

	pNegDownlink, ok := wired["aa:bb:cc:00:00:02/9->aa:bb:cc:00:00:11/"]
	require.True(t, ok)
	a.Equal(100.0, pNegDownlink.value)
	a.Equal("9", pNegDownlink.attrs["uplink_port"])
	a.Empty(pNegDownlink.attrs["downlink_port"])

	wZero, ok := wireless["aa:bb:cc:00:00:03/->aa:bb:cc:00:00:20/"]
	require.True(t, ok)
	a.Equal(98.0, wZero.value)
	a.Empty(wZero.attrs["uplink_port"])
	a.Empty(wZero.attrs["downlink_port"])

	wOmitted, ok := wireless["aa:bb:cc:00:00:03/->aa:bb:cc:00:00:21/"]
	require.True(t, ok)
	a.Equal(95.0, wOmitted.value)
	a.Empty(wOmitted.attrs["uplink_port"])
	a.Empty(wOmitted.attrs["downlink_port"])
}

func TestExportTopologyLinkPortsNullStructAndNilSafe(t *testing.T) {
	t.Parallel()

	nullPorts := unmarshalOtelTopology(t, "Branch", "https://udr.example", `{
		"edges": [
			{
				"uplinkMac": "11:22:33:00:00:01",
				"uplinkPortNumber": null,
				"downlinkMac": "11:22:33:00:00:02",
				"downlinkPortNumber": null,
				"type": "WIRELESS",
				"experienceScore": 90
			}
		]
	}`)

	structPorts := &unifi.Topology{
		SiteName:   "Lab",
		SourceName: "https://udr.example",
		Edges: []unifi.TopologyEdge{
			{
				UplinkMac:          "11:22:33:00:00:03",
				UplinkPortNumber:   unifi.FlexInt{Val: 12},
				DownlinkMac:        "11:22:33:00:00:04",
				DownlinkPortNumber: unifi.FlexInt{Val: 0},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 2500},
			},
		},
	}

	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	report := otelunifi.ExportTopologyForTest(t.Context(), provider.Meter("test"), &poller.Metrics{
		Topologies: []any{(*unifi.Topology)(nil), nullPorts, structPorts},
	})
	assert.Zero(t, report.Errors)

	var rm metricdata.ResourceMetrics

	require.NoError(t, reader.Collect(t.Context(), &rm))

	wired := collectTopologyLinkPoints(t, rm, "unifi_topology_link_rate_mbps")
	wireless := collectTopologyLinkPoints(t, rm, "unifi_topology_link_experience_score")

	require.Len(t, wired, 1)
	require.Len(t, wireless, 1)
	assert.Equal(t, "12", wired["11:22:33:00:00:03/12->11:22:33:00:00:04/"].attrs["uplink_port"])
	assert.Empty(t, wired["11:22:33:00:00:03/12->11:22:33:00:04/"].attrs["downlink_port"])
	assert.Empty(t, wireless["11:22:33:00:00:01/->11:22:33:00:00:02/"].attrs["uplink_port"])
	assert.Empty(t, wireless["11:22:33:00:00:01/->11:22:33:00:02/"].attrs["downlink_port"])
}

func TestExportTopologyPortEdgeCasesAndNilMetrics(t *testing.T) {
	t.Parallel()

	jsonEdges := unmarshalOtelTopology(t, "Default", "https://udm.example", `{
		"edges": [
			{
				"uplinkMac": "aa:00:00:00:00:01",
				"uplinkPortNumber": "24\nevil",
				"downlinkMac": "aa:00:00:00:00:11",
				"downlinkPortNumber": "NaN",
				"type": "WIRED",
				"rateMbps": 100
			},
			{
				"uplinkMac": "aa:00:00:00:00:01",
				"uplinkPortNumber": "Inf",
				"downlinkMac": "aa:00:00:00:00:12",
				"downlinkPortNumber": "-Inf",
				"type": "WIRED",
				"rateMbps": 100
			},
			{
				"uplinkMac": "aa:00:00:00:00:01",
				"uplinkPortNumber": "1e20",
				"downlinkMac": "aa:00:00:00:00:13",
				"downlinkPortNumber": "24.5",
				"type": "WIRED",
				"rateMbps": 100
			}
		]
	}`)

	structTopo := &unifi.Topology{
		SiteName:   "Lab",
		SourceName: "https://udr.example",
		Edges: []unifi.TopologyEdge{
			{
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: math.NaN()},
				DownlinkMac:        "aa:00:00:00:00:21",
				DownlinkPortNumber: unifi.FlexInt{Val: math.Inf(1)},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 0},
			},
			{
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: math.Inf(-1)},
				DownlinkMac:        "aa:00:00:00:00:22",
				DownlinkPortNumber: unifi.FlexInt{Val: float64(math.MaxInt32) + 1},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 1000},
			},
			{
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: 1e20},
				DownlinkMac:        "aa:00:00:00:00:23",
				DownlinkPortNumber: unifi.FlexInt{Val: 24.5},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 1000},
			},
			{
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: 0.5},
				DownlinkMac:        "aa:00:00:00:00:24",
				DownlinkPortNumber: unifi.FlexInt{Val: -1},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 1000},
			},
			{
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: 1},
				DownlinkMac:        "aa:00:00:00:00:25",
				DownlinkPortNumber: unifi.FlexInt{Val: float64(math.MaxInt32)},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 10000},
			},
			{
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: 24, Txt: "24,bad=1"},
				DownlinkMac:        "aa:00:00:00:00:26",
				DownlinkPortNumber: unifi.FlexInt{Val: 0},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 1000},
			},
			{
				UplinkMac:          "aa:00:00:00:00:03",
				UplinkPortNumber:   unifi.FlexInt{Val: 4},
				DownlinkMac:        "aa:00:00:00:00:31",
				DownlinkPortNumber: unifi.FlexInt{Val: 5},
				Type:               "WIRELESS",
				RadioBand:          "na",
				ExperienceScore:    unifi.FlexInt{Val: 0},
			},
			{
				UplinkMac:          "aa:00:00:00:00:04",
				UplinkPortNumber:   unifi.FlexInt{Val: 6},
				DownlinkMac:        "aa:00:00:00:00:41",
				DownlinkPortNumber: unifi.FlexInt{Val: 7},
				Type:               "UNKNOWN",
				RateMbps:           unifi.FlexInt{Val: 500},
				ExperienceScore:    unifi.FlexInt{Val: 80},
			},
		},
	}

	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	meter := provider.Meter("test")

	require.NotPanics(t, func() {
		report := otelunifi.ExportTopologyForTest(t.Context(), meter, nil)
		assert.Zero(t, report.Errors)
	})

	report := otelunifi.ExportTopologyForTest(t.Context(), meter, &poller.Metrics{
		Topologies: []any{jsonEdges, structTopo},
	})
	assert.Zero(t, report.Errors)

	var rm metricdata.ResourceMetrics

	require.NoError(t, reader.Collect(t.Context(), &rm))

	wired := collectTopologyLinkPoints(t, rm, "unifi_topology_link_rate_mbps")
	wireless := collectTopologyLinkPoints(t, rm, "unifi_topology_link_experience_score")

	require.Len(t, wired, 9)
	assert.Empty(t, wireless)

	assert.Equal(t, 0.0, wired["aa:00:00:00:00:02/->aa:00:00:00:00:21/"].value)
	assert.Contains(t, wired, "aa:00:00:00:00:01/->aa:00:00:00:00:11/")
	assert.Contains(t, wired, "aa:00:00:00:00:01/->aa:00:00:00:00:12/")
	assert.Contains(t, wired, "aa:00:00:00:00:01/->aa:00:00:00:00:13/")
	assert.Contains(t, wired, "aa:00:00:00:00:02/->aa:00:00:00:00:22/")
	assert.Contains(t, wired, "aa:00:00:00:00:02/->aa:00:00:00:00:23/")
	assert.Contains(t, wired, "aa:00:00:00:00:02/->aa:00:00:00:00:24/")
	assert.Contains(t, wired, "aa:00:00:00:00:02/1->aa:00:00:00:00:25/2147483647")
	assert.Contains(t, wired, "aa:00:00:00:00:02/24->aa:00:00:00:00:26/")
}

func benchmarkOtelTopology(edgeCount int) *unifi.Topology {
	vertices := make([]unifi.TopologyVertex, edgeCount)
	edges := make([]unifi.TopologyEdge, edgeCount)

	for i := range edgeCount {
		mac := fmt.Sprintf("aa:bb:cc:00:%02x:%02x", (i>>8)&0xff, i&0xff)

		vType := "CLIENT"
		if i%5 == 0 {
			vType = "DEVICE"
		}

		vertices[i] = unifi.TopologyVertex{
			Mac:  mac,
			Type: vType,
		}

		switch i % 20 {
		case 0:
			edges[i] = unifi.TopologyEdge{
				UplinkMac:          "aa:bb:cc:00:00:00",
				UplinkPortNumber:   unifi.FlexInt{Val: float64(i%48 + 1)},
				DownlinkMac:        mac,
				DownlinkPortNumber: unifi.FlexInt{Val: 1},
				Type:               "UNKNOWN",
			}
		case 1, 2:
			edges[i] = unifi.TopologyEdge{
				UplinkMac:          "aa:bb:cc:00:00:00",
				UplinkPortNumber:   unifi.FlexInt{Val: float64(i%48 + 1)},
				DownlinkMac:        mac,
				DownlinkPortNumber: unifi.FlexInt{Val: 1},
				Type:               "WIRED",
				Duplex:             "FULL_DUPLEX",
				RateMbps:           unifi.FlexInt{Val: 0},
			}
		case 3, 4:
			edges[i] = unifi.TopologyEdge{
				UplinkMac:       "aa:bb:cc:00:00:00",
				DownlinkMac:     mac,
				Type:            "WIRELESS",
				RadioBand:       "ng",
				ExperienceScore: unifi.FlexInt{Val: 0},
			}
		case 5, 6, 7, 8, 9, 10, 11:
			edges[i] = unifi.TopologyEdge{
				UplinkMac:       "aa:bb:cc:00:00:00",
				DownlinkMac:     mac,
				Type:            "WIRELESS",
				RadioBand:       "na",
				ExperienceScore: unifi.FlexInt{Val: 95},
			}
		default:
			edges[i] = unifi.TopologyEdge{
				UplinkMac:          "aa:bb:cc:00:00:00",
				UplinkPortNumber:   unifi.FlexInt{Val: float64(i%48 + 1)},
				DownlinkMac:        mac,
				DownlinkPortNumber: unifi.FlexInt{Val: 1},
				Type:               "WIRED",
				Duplex:             "FULL_DUPLEX",
				RateMbps:           unifi.FlexInt{Val: 1000},
			}
		}
	}

	return &unifi.Topology{
		SiteName:   "Default",
		SourceName: "https://udm.example",
		Vertices:   vertices,
		Edges:      edges,
	}
}

func BenchmarkExportTopology(b *testing.B) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	b.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	meter := provider.Meter("bench")
	metrics := &poller.Metrics{Topologies: []any{benchmarkOtelTopology(200)}}
	ctx := b.Context()

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		otelunifi.ExportTopologyForTest(ctx, meter, metrics)
	}
}
