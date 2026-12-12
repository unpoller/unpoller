package influxunifi_test

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	influxV1 "github.com/influxdata/influxdb1-client/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/influxunifi"
	"github.com/unpoller/unpoller/pkg/poller"
)

type topologyPointCapture struct {
	points []*influxV1.Point
}

func (c *topologyPointCapture) Ping(_ time.Duration) (time.Duration, string, error) {
	return time.Millisecond, "", nil
}

func (c *topologyPointCapture) Write(bp influxV1.BatchPoints) error {
	c.points = append(c.points, bp.Points()...)

	return nil
}

func (c *topologyPointCapture) Query(_ influxV1.Query) (*influxV1.Response, error) {
	return nil, errNotImplemented
}

func (c *topologyPointCapture) QueryAsChunk(_ influxV1.Query) (*influxV1.ChunkedResponse, error) {
	return nil, errNotImplemented
}

func (c *topologyPointCapture) Close() error {
	return nil
}

func unmarshalInfluxTopology(t *testing.T, site, source, body string) *unifi.Topology {
	t.Helper()

	var topo unifi.Topology

	require.NoError(t, json.Unmarshal([]byte(body), &topo))

	topo.SiteName = site
	topo.SourceName = source

	return &topo
}

func TestTopologyEdgePortTags(t *testing.T) {
	t.Parallel()

	topo := unmarshalInfluxTopology(t, "Default", "https://udm.example", `{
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

	capture := &topologyPointCapture{}
	u := &influxunifi.InfluxUnifi{
		Version:        influxunifi.InfluxV1,
		InfluxV1Client: capture,
		InfluxDB: &influxunifi.InfluxDB{
			Config: &influxunifi.Config{
				DB: "unpoller",
			},
		},
	}

	_, err := u.ReportMetrics(&poller.Metrics{TS: time.Unix(1700000000, 0), Topologies: []any{topo}}, &poller.Events{})
	require.NoError(t, err)

	edges := make(map[string]*influxV1.Point)

	for _, p := range capture.points {
		if p.Name() != "topology_edge" {
			continue
		}

		tags := p.Tags()
		key := tags["uplink_mac"] + "/" + tags["uplink_port"] + "->" + tags["downlink_mac"] + "/" + tags["downlink_port"]
		edges[key] = p
	}

	require.Len(t, edges, 6)

	a := assert.New(t)

	p1 := edges["aa:bb:cc:00:00:01/24->aa:bb:cc:00:00:02/1"]
	require.NotNil(t, p1)
	a.Equal(map[string]string{
		"uplink_mac":    "aa:bb:cc:00:00:01",
		"uplink_port":   "24",
		"downlink_mac":  "aa:bb:cc:00:00:02",
		"downlink_port": "1",
		"link_type":     "WIRED",
		"site_name":     "Default",
		"source":        "https://udm.example",
	}, p1.Tags())

	f1, err := p1.Fields()
	require.NoError(t, err)
	a.Equal(float64(10000), f1["rate_mbps"])

	p2 := edges["aa:bb:cc:00:00:01/25->aa:bb:cc:00:00:02/2"]
	require.NotNil(t, p2)
	a.Equal("25", p2.Tags()["uplink_port"])
	a.Equal("2", p2.Tags()["downlink_port"])

	pZeroDownlink := edges["aa:bb:cc:00:00:02/8->aa:bb:cc:00:00:10/"]
	require.NotNil(t, pZeroDownlink)
	a.Equal(map[string]string{
		"uplink_mac":   "aa:bb:cc:00:00:02",
		"uplink_port":  "8",
		"downlink_mac": "aa:bb:cc:00:00:10",
		"link_type":    "WIRED",
		"site_name":    "Default",
		"source":       "https://udm.example",
	}, pZeroDownlink.Tags())

	pNegDownlink := edges["aa:bb:cc:00:00:02/9->aa:bb:cc:00:00:11/"]
	require.NotNil(t, pNegDownlink)
	a.Equal("9", pNegDownlink.Tags()["uplink_port"])
	a.NotContains(pNegDownlink.Tags(), "downlink_port")

	pWirelessZero := edges["aa:bb:cc:00:00:03/->aa:bb:cc:00:00:20/"]
	require.NotNil(t, pWirelessZero)
	a.Equal(map[string]string{
		"uplink_mac":   "aa:bb:cc:00:00:03",
		"downlink_mac": "aa:bb:cc:00:00:20",
		"link_type":    "WIRELESS",
		"site_name":    "Default",
		"source":       "https://udm.example",
		"essid":        "CorpWiFi",
		"radio_band":   "na",
		"protocol":     "ax",
	}, pWirelessZero.Tags())

	fWireless, err := pWirelessZero.Fields()
	require.NoError(t, err)
	a.Equal(float64(98), fWireless["experience_score"])
	a.Equal(float64(36), fWireless["channel"])

	pWirelessOmitted := edges["aa:bb:cc:00:00:03/->aa:bb:cc:00:00:21/"]
	require.NotNil(t, pWirelessOmitted)
	a.NotContains(pWirelessOmitted.Tags(), "uplink_port")
	a.NotContains(pWirelessOmitted.Tags(), "downlink_port")
}

func TestTopologyEdgePortsNullStructAndNilSafe(t *testing.T) {
	t.Parallel()

	nullPorts := unmarshalInfluxTopology(t, "Branch", "https://udr.example", `{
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

	capture := &topologyPointCapture{}
	u := &influxunifi.InfluxUnifi{
		Version:        influxunifi.InfluxV1,
		InfluxV1Client: capture,
		InfluxDB: &influxunifi.InfluxDB{
			Config: &influxunifi.Config{
				DB: "unpoller",
			},
		},
	}

	_, err := u.ReportMetrics(&poller.Metrics{
		TS:         time.Unix(1700000000, 0),
		Topologies: []any{(*unifi.Topology)(nil), nullPorts, structPorts},
	}, &poller.Events{})
	require.NoError(t, err)

	edges := make(map[string]map[string]string)

	for _, p := range capture.points {
		if p.Name() == "topology_edge" {
			tags := p.Tags()
			edges[tags["downlink_mac"]] = tags
		}
	}

	require.Len(t, edges, 2)
	assert.NotContains(t, edges["11:22:33:00:00:02"], "uplink_port")
	assert.NotContains(t, edges["11:22:33:00:00:02"], "downlink_port")
	assert.Equal(t, "12", edges["11:22:33:00:00:04"]["uplink_port"])
	assert.NotContains(t, edges["11:22:33:00:00:04"], "downlink_port")
}

func TestTopologyPortEdgeCasesAndEdgeTypes(t *testing.T) {
	t.Parallel()

	jsonEdges := unmarshalInfluxTopology(t, "", "", `{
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
				UplinkPortNumber:   unifi.FlexInt{Val: 24, Txt: "24,evil=1"},
				DownlinkMac:        "aa:00:00:00:00:26",
				DownlinkPortNumber: unifi.FlexInt{Val: 0},
				Type:               "WIRED",
				RateMbps:           unifi.FlexInt{Val: 1000},
			},
			{
				UplinkMac:          "aa:00:00:00:00:03",
				UplinkPortNumber:   unifi.FlexInt{Val: 0},
				DownlinkMac:        "aa:00:00:00:00:31",
				DownlinkPortNumber: unifi.FlexInt{Val: 0},
				Type:               "WIRELESS",
				ExperienceScore:    unifi.FlexInt{Val: 0},
			},
			{
				UplinkMac:          "aa:00:00:00:00:04",
				UplinkPortNumber:   unifi.FlexInt{Val: 7},
				DownlinkMac:        "aa:00:00:00:00:41",
				DownlinkPortNumber: unifi.FlexInt{Val: 8},
				Type:               "UNKNOWN",
				RateMbps:           unifi.FlexInt{Val: 500},
			},
		},
	}

	capture := &topologyPointCapture{}
	u := &influxunifi.InfluxUnifi{
		Version:        influxunifi.InfluxV1,
		InfluxV1Client: capture,
		InfluxDB: &influxunifi.InfluxDB{
			Config: &influxunifi.Config{
				DB: "unpoller",
			},
		},
	}

	_, err := u.ReportMetrics(&poller.Metrics{
		TS:         time.Unix(1700000000, 0),
		Topologies: []any{(*unifi.Topology)(nil), jsonEdges, structTopo},
	}, &poller.Events{})
	require.NoError(t, err)

	edges := make(map[string]*influxV1.Point)
	edgesTotal := int64(0)

	for _, p := range capture.points {
		switch p.Name() {
		case "topology_edge":
			tags := p.Tags()
			edges[tags["downlink_mac"]] = p
		case "topology_summary":
			fields, fErr := p.Fields()
			require.NoError(t, fErr)

			if v, ok := fields["edges_total"].(int64); ok {
				edgesTotal += v
			}
		}
	}

	require.Len(t, edges, 9)
	assert.NotContains(t, edges, "aa:00:00:00:00:41")
	assert.Equal(t, int64(10), edgesTotal)

	for _, mac := range []string{
		"aa:00:00:00:00:11", "aa:00:00:00:00:12",
		"aa:00:00:00:00:21", "aa:00:00:00:00:22", "aa:00:00:00:00:23", "aa:00:00:00:00:24",
	} {
		tags := edges[mac].Tags()
		assert.NotContains(t, tags, "uplink_port", mac)
		assert.NotContains(t, tags, "downlink_port", mac)
		assert.NotContains(t, tags, "site_name", mac)
		assert.NotContains(t, tags, "source", mac)
	}

	fZeroWired, err := edges["aa:00:00:00:00:21"].Fields()
	require.NoError(t, err)
	assert.Equal(t, 0.0, fZeroWired["rate_mbps"])

	assert.Equal(t, map[string]string{
		"uplink_mac":    "aa:00:00:00:00:02",
		"uplink_port":   "1",
		"downlink_mac":  "aa:00:00:00:00:25",
		"downlink_port": "2147483647",
		"link_type":     "WIRED",
	}, edges["aa:00:00:00:00:25"].Tags())

	assert.Equal(t, map[string]string{
		"uplink_mac":   "aa:00:00:00:00:02",
		"uplink_port":  "24",
		"downlink_mac": "aa:00:00:00:00:26",
		"link_type":    "WIRED",
	}, edges["aa:00:00:00:00:26"].Tags())

	pWireless := edges["aa:00:00:00:00:31"]
	assert.Equal(t, map[string]string{
		"uplink_mac":   "aa:00:00:00:00:03",
		"downlink_mac": "aa:00:00:00:00:31",
		"link_type":    "WIRELESS",
	}, pWireless.Tags())

	fWireless, err := pWireless.Fields()
	require.NoError(t, err)
	assert.Equal(t, 0.0, fWireless["experience_score"])
	assert.Equal(t, 0.0, fWireless["channel"])

	nilCapture := &topologyPointCapture{}
	nilOut := &influxunifi.InfluxUnifi{
		Version:        influxunifi.InfluxV1,
		InfluxV1Client: nilCapture,
		InfluxDB:       &influxunifi.InfluxDB{Config: &influxunifi.Config{DB: "unpoller"}},
	}

	_, err = nilOut.ReportMetrics(&poller.Metrics{TS: time.Unix(1700000000, 0), Topologies: []any{(*unifi.Topology)(nil)}}, &poller.Events{})
	require.NoError(t, err)
	assert.Empty(t, nilCapture.points)
}

type noopInfluxV1Client struct{}

func (n *noopInfluxV1Client) Ping(_ time.Duration) (time.Duration, string, error) {
	return time.Millisecond, "", nil
}

func (n *noopInfluxV1Client) Write(_ influxV1.BatchPoints) error {
	return nil
}

func (n *noopInfluxV1Client) Query(_ influxV1.Query) (*influxV1.Response, error) {
	return nil, errNotImplemented
}

func (n *noopInfluxV1Client) QueryAsChunk(_ influxV1.Query) (*influxV1.ChunkedResponse, error) {
	return nil, errNotImplemented
}

func (n *noopInfluxV1Client) Close() error {
	return nil
}

func benchmarkInfluxTopology(edgeCount int) *unifi.Topology {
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
	u := &influxunifi.InfluxUnifi{
		Version:        influxunifi.InfluxV1,
		InfluxV1Client: &noopInfluxV1Client{},
		InfluxDB: &influxunifi.InfluxDB{
			Config: &influxunifi.Config{
				DB: "unpoller",
			},
		},
	}
	metrics := &poller.Metrics{
		TS:         time.Unix(1700000000, 0),
		Topologies: []any{benchmarkInfluxTopology(200)},
	}
	events := &poller.Events{}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		_, _ = u.ReportMetrics(metrics, events)
	}
}
