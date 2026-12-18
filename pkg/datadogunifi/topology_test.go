package datadogunifi_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/datadogunifi"
	"github.com/unpoller/unpoller/pkg/poller"
)

type topologyGauge struct {
	name  string
	value float64
	tags  []string
}

type topologyStatsd struct {
	*mockStatsd
	recorded []topologyGauge
}

func newTopologyStatsd() *topologyStatsd {
	return &topologyStatsd{
		mockStatsd: &mockStatsd{
			gauges:        make(map[string]mockValue),
			counts:        make(map[string]mockValue),
			histograms:    make(map[string]mockValue),
			distributions: make(map[string]mockValue),
			sets:          make(map[string]mockValue),
			timings:       make(map[string]mockValue),
		},
	}
}

func (m *topologyStatsd) Gauge(name string, value float64, tags []string, _ float64) error {
	m.Lock()
	defer m.Unlock()

	m.recorded = append(m.recorded, topologyGauge{
		name:  name,
		value: value,
		tags:  tags,
	})

	return nil
}

func unmarshalDatadogTopology(t *testing.T, site, source, body string) *unifi.Topology {
	t.Helper()

	var topo unifi.Topology

	require.NoError(t, json.Unmarshal([]byte(body), &topo))

	topo.SiteName = site
	topo.SourceName = source

	return &topo
}

func tagMap(tags []string) map[string]string {
	out := make(map[string]string, len(tags))

	for _, kv := range tags {
		k, v, ok := strings.Cut(kv, ":")
		if ok {
			out[k] = v
		}
	}

	return out
}

func TestTopologyLinkPortTags(t *testing.T) {
	t.Parallel()

	topo := unmarshalDatadogTopology(t, "Default", "https://udm.example", `{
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

	stats := newTopologyStatsd()
	u := &datadogunifi.DatadogUnifi{Statsd: stats}

	_, err := u.ReportMetrics(&poller.Metrics{Topologies: []any{topo}}, &poller.Events{})
	require.NoError(t, err)

	wired := make(map[string]topologyGauge)
	wireless := make(map[string]topologyGauge)

	for _, g := range stats.recorded {
		if g.name != "unifi.topology.link_rate_mbps" && g.name != "unifi.topology.link_experience_score" {
			continue
		}

		for _, kv := range g.tags {
			assert.False(t, strings.HasSuffix(kv, ":"), "empty tag value must be omitted: %q", kv)
		}

		tm := tagMap(g.tags)
		key := tm["uplink_mac"] + "/" + tm["uplink_port"] + "->" + tm["downlink_mac"] + "/" + tm["downlink_port"]

		if g.name == "unifi.topology.link_rate_mbps" {
			wired[key] = g
		} else {
			wireless[key] = g
		}
	}

	require.Len(t, wired, 4)
	require.Len(t, wireless, 2)

	a := assert.New(t)

	g1, ok := wired["aa:bb:cc:00:00:01/24->aa:bb:cc:00:00:02/1"]
	require.True(t, ok)
	a.Equal(10000.0, g1.value)
	a.Equal([]string{
		"uplink_mac:aa:bb:cc:00:00:01",
		"uplink_port:24",
		"downlink_mac:aa:bb:cc:00:00:02",
		"downlink_port:1",
		"link_type:WIRED",
		"site_name:Default",
		"source:https://udm.example",
	}, g1.tags)

	g2, ok := wired["aa:bb:cc:00:00:01/25->aa:bb:cc:00:00:02/2"]
	require.True(t, ok)
	a.Equal(10000.0, g2.value)
	a.Equal([]string{
		"uplink_mac:aa:bb:cc:00:00:01",
		"uplink_port:25",
		"downlink_mac:aa:bb:cc:00:00:02",
		"downlink_port:2",
		"link_type:WIRED",
		"site_name:Default",
		"source:https://udm.example",
	}, g2.tags)

	gZeroDownlink, ok := wired["aa:bb:cc:00:00:02/8->aa:bb:cc:00:00:10/"]
	require.True(t, ok)
	a.Equal(1000.0, gZeroDownlink.value)
	a.Equal([]string{
		"uplink_mac:aa:bb:cc:00:00:02",
		"uplink_port:8",
		"downlink_mac:aa:bb:cc:00:00:10",
		"link_type:WIRED",
		"site_name:Default",
		"source:https://udm.example",
	}, gZeroDownlink.tags)

	gNegDownlink, ok := wired["aa:bb:cc:00:00:02/9->aa:bb:cc:00:00:11/"]
	require.True(t, ok)
	a.Equal(100.0, gNegDownlink.value)
	a.Equal([]string{
		"uplink_mac:aa:bb:cc:00:00:02",
		"uplink_port:9",
		"downlink_mac:aa:bb:cc:00:00:11",
		"link_type:WIRED",
		"site_name:Default",
		"source:https://udm.example",
	}, gNegDownlink.tags)

	wZero, ok := wireless["aa:bb:cc:00:00:03/->aa:bb:cc:00:00:20/"]
	require.True(t, ok)
	a.Equal(98.0, wZero.value)
	a.Equal([]string{
		"uplink_mac:aa:bb:cc:00:00:03",
		"downlink_mac:aa:bb:cc:00:00:20",
		"link_type:WIRELESS",
		"site_name:Default",
		"source:https://udm.example",
	}, wZero.tags)

	wOmitted, ok := wireless["aa:bb:cc:00:00:03/->aa:bb:cc:00:00:21/"]
	require.True(t, ok)
	a.Equal(95.0, wOmitted.value)
	a.Equal([]string{
		"uplink_mac:aa:bb:cc:00:00:03",
		"downlink_mac:aa:bb:cc:00:00:21",
		"link_type:WIRELESS",
		"site_name:Default",
		"source:https://udm.example",
	}, wOmitted.tags)
}

func TestTopologyLinkPortsNullStructAndNilSafe(t *testing.T) {
	t.Parallel()

	nullPorts := unmarshalDatadogTopology(t, "Branch", "https://udr.example", `{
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

	stats := newTopologyStatsd()
	u := &datadogunifi.DatadogUnifi{Statsd: stats}

	_, err := u.ReportMetrics(&poller.Metrics{
		Topologies: []any{(*unifi.Topology)(nil), nullPorts, structPorts},
	}, &poller.Events{})
	require.NoError(t, err)

	byDownlink := make(map[string]map[string]string)

	for _, g := range stats.recorded {
		if g.name == "unifi.topology.link_rate_mbps" || g.name == "unifi.topology.link_experience_score" {
			tm := tagMap(g.tags)
			byDownlink[tm["downlink_mac"]] = tm
		}
	}

	require.Len(t, byDownlink, 2)
	assert.NotContains(t, byDownlink["11:22:33:00:00:02"], "uplink_port")
	assert.NotContains(t, byDownlink["11:22:33:00:00:02"], "downlink_port")
	assert.Equal(t, "12", byDownlink["11:22:33:00:00:04"]["uplink_port"])
	assert.NotContains(t, byDownlink["11:22:33:00:00:04"], "downlink_port")
}

func TestTopologyPortEdgeCasesAndSkippedEdges(t *testing.T) {
	t.Parallel()

	jsonEdges := unmarshalDatadogTopology(t, "", "", `{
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
				"downlinkPortNumber": "24.5",
				"type": "WIRED",
				"rateMbps": 100
			}
		]
	}`)

	structTopo := &unifi.Topology{
		SiteName:   "",
		SourceName: "",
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
				UplinkPortNumber:   unifi.FlexInt{Val: 5},
				DownlinkMac:        "aa:00:00:00:00:31",
				DownlinkPortNumber: unifi.FlexInt{Val: 6},
				Type:               "WIRELESS",
				RadioBand:          "na",
				ExperienceScore:    unifi.FlexInt{Val: 0},
			},
			{
				UplinkMac:          "aa:00:00:00:00:04",
				UplinkPortNumber:   unifi.FlexInt{Val: 7},
				DownlinkMac:        "aa:00:00:00:00:41",
				DownlinkPortNumber: unifi.FlexInt{Val: 8},
				Type:               "MESH",
				RateMbps:           unifi.FlexInt{Val: 500},
			},
		},
	}

	stats := newTopologyStatsd()
	u := &datadogunifi.DatadogUnifi{Statsd: stats}

	_, err := u.ReportMetrics(&poller.Metrics{
		Topologies: []any{(*unifi.Topology)(nil), jsonEdges, structTopo},
	}, &poller.Events{})
	require.NoError(t, err)

	byDownlink := make(map[string]topologyGauge)
	summary := make(map[string]float64)
	bandCount := 0.0
	expCount := 0

	for _, g := range stats.recorded {
		switch g.name {
		case "unifi.topology.link_rate_mbps":
			tm := tagMap(g.tags)
			byDownlink[tm["downlink_mac"]] = g
		case "unifi.topology.link_experience_score":
			expCount++
		case "unifi.topology.connections_by_band":
			bandCount += g.value
		case "unifi.topology.edges_total", "unifi.topology.connections_wired", "unifi.topology.connections_wireless":
			summary[g.name] += g.value
		}
	}

	require.Len(t, byDownlink, 8)
	assert.Zero(t, expCount)
	assert.Equal(t, 1.0, bandCount)
	assert.Equal(t, 10.0, summary["unifi.topology.edges_total"])
	assert.Equal(t, 8.0, summary["unifi.topology.connections_wired"])
	assert.Equal(t, 1.0, summary["unifi.topology.connections_wireless"])

	for _, mac := range []string{
		"aa:00:00:00:00:11", "aa:00:00:00:00:12",
		"aa:00:00:00:00:21", "aa:00:00:00:00:22", "aa:00:00:00:00:23", "aa:00:00:00:00:24",
	} {
		tm := tagMap(byDownlink[mac].tags)
		assert.NotContains(t, tm, "uplink_port", mac)
		assert.NotContains(t, tm, "downlink_port", mac)
		assert.NotContains(t, tm, "site_name", mac)
		assert.NotContains(t, tm, "source", mac)
	}

	assert.Equal(t, 0.0, byDownlink["aa:00:00:00:00:21"].value)
	assert.Equal(t, []string{
		"uplink_mac:aa:00:00:00:00:02",
		"uplink_port:1",
		"downlink_mac:aa:00:00:00:00:25",
		"downlink_port:2147483647",
		"link_type:WIRED",
	}, byDownlink["aa:00:00:00:00:25"].tags)
	assert.Equal(t, []string{
		"uplink_mac:aa:00:00:00:00:02",
		"uplink_port:24",
		"downlink_mac:aa:00:00:00:00:26",
		"link_type:WIRED",
	}, byDownlink["aa:00:00:00:00:26"].tags)

	nilStats := newTopologyStatsd()
	nilOut := &datadogunifi.DatadogUnifi{Statsd: nilStats}

	_, err = nilOut.ReportMetrics(&poller.Metrics{Topologies: []any{(*unifi.Topology)(nil)}}, &poller.Events{})
	require.NoError(t, err)
	assert.Empty(t, nilStats.recorded)
}

type noopStatsd struct {
	*mockStatsd
}

func (n *noopStatsd) Gauge(_ string, _ float64, _ []string, _ float64) error {
	return nil
}

func (n *noopStatsd) Count(_ string, _ int64, _ []string, _ float64) error {
	return nil
}

func (n *noopStatsd) Timing(_ string, _ time.Duration, _ []string, _ float64) error {
	return nil
}

func benchmarkDatadogTopology(edgeCount int) *unifi.Topology {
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
				Essid:           "GuestWiFi",
				Protocol:        "n",
				Channel:         unifi.FlexInt{Val: 6},
				ExperienceScore: unifi.FlexInt{Val: 0},
			}
		case 5, 6, 7, 8, 9, 10, 11:
			edges[i] = unifi.TopologyEdge{
				UplinkMac:       "aa:bb:cc:00:00:00",
				DownlinkMac:     mac,
				Type:            "WIRELESS",
				RadioBand:       "na",
				Essid:           "CorpWiFi",
				Protocol:        "ax",
				Channel:         unifi.FlexInt{Val: 36},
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

func BenchmarkBatchTopology(b *testing.B) {
	u := &datadogunifi.DatadogUnifi{Statsd: &noopStatsd{mockStatsd: &mockStatsd{}}}
	metrics := &poller.Metrics{Topologies: []any{benchmarkDatadogTopology(200)}}
	events := &poller.Events{}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		_, _ = u.ReportMetrics(metrics, events)
	}
}
