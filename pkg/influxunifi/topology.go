package influxunifi

import (
	"math"
	"strconv"

	"github.com/unpoller/unifi/v6"
)

// batchTopology generates topology datapoints for InfluxDB.
func (u *InfluxUnifi) batchTopology(r report, t *unifi.Topology) {
	if t == nil {
		return
	}

	var (
		devices    int
		clients    int
		wired      int
		wireless   int
		fullDuplex int
	)

	unknownSwitch := 0
	if t.HasUnknownSwitch {
		unknownSwitch = 1
	}

	for i := range t.Vertices {
		switch t.Vertices[i].Type {
		case "DEVICE":
			devices++
		case "CLIENT":
			clients++
		}
	}

	for i := range t.Edges {
		e := &t.Edges[i]

		switch e.Type {
		case "WIRED":
			wired++

			if e.Duplex == "FULL_DUPLEX" {
				fullDuplex++
			}

			edgeTags := buildTopologyEdgeTags(e, t.SiteName, t.SourceName, "WIRED", 0)
			edgeFields := map[string]any{
				"rate_mbps": e.RateMbps.Val,
			}

			r.send(&metric{Table: "topology_edge", Tags: edgeTags, Fields: edgeFields})

		case "WIRELESS":
			wireless++

			edgeTags := buildTopologyEdgeTags(e, t.SiteName, t.SourceName, "WIRELESS", 3)

			if e.Essid != "" {
				edgeTags["essid"] = e.Essid
			}

			if e.RadioBand != "" {
				edgeTags["radio_band"] = e.RadioBand
			}

			if e.Protocol != "" {
				edgeTags["protocol"] = e.Protocol
			}

			edgeFields := map[string]any{
				"experience_score": e.ExperienceScore.Val,
				"channel":          e.Channel.Val,
			}

			r.send(&metric{Table: "topology_edge", Tags: edgeTags, Fields: edgeFields})
		}
	}

	summaryTags := map[string]string{
		"site_name": t.SiteName,
		"source":    t.SourceName,
	}

	summaryFields := map[string]any{
		"vertices_total":       len(t.Vertices),
		"edges_total":          len(t.Edges),
		"devices_total":        devices,
		"clients_total":        clients,
		"connections_wired":    wired,
		"connections_wireless": wireless,
		"wired_full_duplex":    fullDuplex,
		"has_unknown_switch":   unknownSwitch,
	}

	r.send(&metric{Table: "topology_summary", Tags: summaryTags, Fields: summaryFields})
}

func buildTopologyEdgeTags(e *unifi.TopologyEdge, siteName, sourceName, linkType string, extraCap int) map[string]string {
	tags := make(map[string]string, 7+extraCap)

	if e.UplinkMac != "" {
		tags["uplink_mac"] = e.UplinkMac
	}

	if p := topologyPort(e.UplinkPortNumber); p != "" {
		tags["uplink_port"] = p
	}

	if e.DownlinkMac != "" {
		tags["downlink_mac"] = e.DownlinkMac
	}

	if p := topologyPort(e.DownlinkPortNumber); p != "" {
		tags["downlink_port"] = p
	}

	tags["link_type"] = linkType

	if siteName != "" {
		tags["site_name"] = siteName
	}

	if sourceName != "" {
		tags["source"] = sourceName
	}

	return tags
}

func topologyPort(p unifi.FlexInt) string {
	if math.IsNaN(p.Val) || math.IsInf(p.Val, 0) || p.Val < 1 || p.Val > math.MaxInt32 || math.Trunc(p.Val) != p.Val {
		return ""
	}

	return strconv.Itoa(int(p.Val))
}
