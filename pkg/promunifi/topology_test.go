package promunifi_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/poller"
	"github.com/unpoller/unpoller/pkg/promunifi"
)

func unmarshalTopology(t *testing.T, site, source, body string) *unifi.Topology {
	t.Helper()

	var topo unifi.Topology

	require.NoError(t, json.Unmarshal([]byte(body), &topo))

	topo.SiteName = site
	topo.SourceName = source

	return &topo
}

func TestTopologyLinkPortLabels(t *testing.T) {
	t.Parallel()

	topo := unmarshalTopology(t, "Default", "https://udm.example", `{
		"vertices": [
			{"mac": "aa:bb:cc:00:00:01", "type": "DEVICE"},
			{"mac": "aa:bb:cc:00:00:02", "type": "DEVICE"},
			{"mac": "aa:bb:cc:00:00:03", "type": "DEVICE"},
			{"mac": "aa:bb:cc:00:00:10", "type": "CLIENT"},
			{"mac": "aa:bb:cc:00:00:11", "type": "CLIENT"},
			{"mac": "aa:bb:cc:00:00:20", "type": "CLIENT"},
			{"mac": "aa:bb:cc:00:00:21", "type": "CLIENT"}
		],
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
				"duplex": "FULL_DUPLEX",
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
				"essid": "CorpWiFi",
				"protocol": "ax",
				"channel": 36,
				"experienceScore": 98
			},
			{
				"uplinkMac": "aa:bb:cc:00:00:03",
				"downlinkMac": "aa:bb:cc:00:00:21",
				"type": "WIRELESS",
				"radioBand": "6e",
				"essid": "CorpWiFi",
				"protocol": "be",
				"channel": 69,
				"experienceScore": 95
			}
		]
	}`)

	metrics := &poller.Metrics{Topologies: []any{topo}}
	collector := promunifi.NewTopologyCollectorForTest(metrics)
	registry := prometheus.NewPedanticRegistry()

	require.NoError(t, registry.Register(collector))
	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP unpoller_topology_link_experience_score Link experience score (0-100)
# TYPE unpoller_topology_link_experience_score gauge
unpoller_topology_link_experience_score{downlink_mac="aa:bb:cc:00:00:20",downlink_port="",link_type="WIRELESS",site_name="Default",source="https://udm.example",uplink_mac="aa:bb:cc:00:00:03",uplink_port=""} 98
unpoller_topology_link_experience_score{downlink_mac="aa:bb:cc:00:00:21",downlink_port="",link_type="WIRELESS",site_name="Default",source="https://udm.example",uplink_mac="aa:bb:cc:00:00:03",uplink_port=""} 95
# HELP unpoller_topology_link_rate_mbps Link rate in Mbps
# TYPE unpoller_topology_link_rate_mbps gauge
unpoller_topology_link_rate_mbps{downlink_mac="aa:bb:cc:00:00:02",downlink_port="1",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:bb:cc:00:00:01",uplink_port="24"} 10000
unpoller_topology_link_rate_mbps{downlink_mac="aa:bb:cc:00:00:02",downlink_port="2",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:bb:cc:00:00:01",uplink_port="25"} 10000
unpoller_topology_link_rate_mbps{downlink_mac="aa:bb:cc:00:00:10",downlink_port="",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:bb:cc:00:00:02",uplink_port="8"} 1000
unpoller_topology_link_rate_mbps{downlink_mac="aa:bb:cc:00:00:11",downlink_port="",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:bb:cc:00:00:02",uplink_port="9"} 100
`), "unpoller_topology_link_experience_score", "unpoller_topology_link_rate_mbps"))
}

func TestTopologyLinkPortsNullStructAndNilSafe(t *testing.T) {
	t.Parallel()

	nullPorts := unmarshalTopology(t, "Branch", "https://udr.example", `{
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

	metrics := &poller.Metrics{Topologies: []any{(*unifi.Topology)(nil), nullPorts, structPorts}}
	collector := promunifi.NewTopologyCollectorForTest(metrics)
	registry := prometheus.NewPedanticRegistry()

	require.NoError(t, registry.Register(collector))
	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP unpoller_topology_link_experience_score Link experience score (0-100)
# TYPE unpoller_topology_link_experience_score gauge
unpoller_topology_link_experience_score{downlink_mac="11:22:33:00:00:02",downlink_port="",link_type="WIRELESS",site_name="Branch",source="https://udr.example",uplink_mac="11:22:33:00:00:01",uplink_port=""} 90
# HELP unpoller_topology_link_rate_mbps Link rate in Mbps
# TYPE unpoller_topology_link_rate_mbps gauge
unpoller_topology_link_rate_mbps{downlink_mac="11:22:33:00:00:04",downlink_port="",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="11:22:33:00:00:03",uplink_port="12"} 2500
`), "unpoller_topology_link_experience_score", "unpoller_topology_link_rate_mbps"))

	nilOnly := &poller.Metrics{Topologies: []any{(*unifi.Topology)(nil)}}
	assert.Zero(t, testutil.CollectAndCount(promunifi.NewTopologyCollectorForTest(nilOnly)))
}

func TestTopologyPortEdgeCasesAndSkippedEdges(t *testing.T) {
	t.Parallel()

	jsonEdges := unmarshalTopology(t, "Default", "https://udm.example", `{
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
				RateMbps:           unifi.FlexInt{Val: 1000},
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
				UplinkMac:          "aa:00:00:00:00:02",
				UplinkPortNumber:   unifi.FlexInt{Val: 2},
				DownlinkMac:        "aa:00:00:00:00:27",
				DownlinkPortNumber: unifi.FlexInt{Val: 3},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 0},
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

	metrics := &poller.Metrics{Topologies: []any{jsonEdges, structTopo}}
	collector := promunifi.NewTopologyCollectorForTest(metrics)
	registry := prometheus.NewPedanticRegistry()

	require.NoError(t, registry.Register(collector))
	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP unpoller_topology_connections_wired Number of wired connections
# TYPE unpoller_topology_connections_wired gauge
unpoller_topology_connections_wired{site_name="Default",source="https://udm.example"} 3
unpoller_topology_connections_wired{site_name="Lab",source="https://udr.example"} 7
# HELP unpoller_topology_connections_wireless Number of wireless connections
# TYPE unpoller_topology_connections_wireless gauge
unpoller_topology_connections_wireless{site_name="Default",source="https://udm.example"} 0
unpoller_topology_connections_wireless{site_name="Lab",source="https://udr.example"} 1
# HELP unpoller_topology_edges_total Total edges/connections in topology
# TYPE unpoller_topology_edges_total gauge
unpoller_topology_edges_total{site_name="Default",source="https://udm.example"} 3
unpoller_topology_edges_total{site_name="Lab",source="https://udr.example"} 9
# HELP unpoller_topology_link_rate_mbps Link rate in Mbps
# TYPE unpoller_topology_link_rate_mbps gauge
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:11",downlink_port="",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:00:00:00:00:01",uplink_port=""} 100
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:12",downlink_port="",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:00:00:00:00:01",uplink_port=""} 100
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:13",downlink_port="",link_type="WIRED",site_name="Default",source="https://udm.example",uplink_mac="aa:00:00:00:00:01",uplink_port=""} 100
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:21",downlink_port="",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="aa:00:00:00:00:02",uplink_port=""} 1000
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:22",downlink_port="",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="aa:00:00:00:00:02",uplink_port=""} 1000
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:23",downlink_port="",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="aa:00:00:00:00:02",uplink_port=""} 1000
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:24",downlink_port="",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="aa:00:00:00:00:02",uplink_port=""} 1000
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:25",downlink_port="2147483647",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="aa:00:00:00:00:02",uplink_port="1"} 10000
unpoller_topology_link_rate_mbps{downlink_mac="aa:00:00:00:00:26",downlink_port="",link_type="WIRED",site_name="Lab",source="https://udr.example",uplink_mac="aa:00:00:00:00:02",uplink_port="24"} 1000
`),
		"unpoller_topology_connections_wired",
		"unpoller_topology_connections_wireless",
		"unpoller_topology_edges_total",
		"unpoller_topology_link_experience_score",
		"unpoller_topology_link_rate_mbps",
	))
}

func benchmarkPromTopology(edgeCount int) *unifi.Topology {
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
	metrics := &poller.Metrics{Topologies: []any{benchmarkPromTopology(200)}}
	collector := promunifi.NewTopologyCollectorForTest(metrics)
	ch := make(chan prometheus.Metric, 256)

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		collector.Collect(ch)

		for len(ch) > 0 {
			<-ch
		}
	}
}
