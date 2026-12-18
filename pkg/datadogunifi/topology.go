package datadogunifi

import (
	"math"
	"strconv"

	"github.com/unpoller/unifi/v6"
)

// batchTopology generates topology datapoints for Datadog.
func (u *DatadogUnifi) batchTopology(r report, t *unifi.Topology) {
	if t == nil {
		return
	}

	metricName := metricNamespace("topology")

	siteTag := ""
	if t.SiteName != "" {
		siteTag = "site_name:" + t.SiteName
	}

	sourceTag := ""
	if t.SourceName != "" {
		sourceTag = "source:" + t.SourceName
	}

	siteTags := []string{
		"site_name:" + t.SiteName,
		"source:" + t.SourceName,
	}

	var (
		devices    int
		clients    int
		wired      int
		wireless   int
		fullDuplex int
		bandCounts map[string]int
	)

	unknownSwitch := 0.0
	if t.HasUnknownSwitch {
		unknownSwitch = 1.0
	}

	for i := range t.Vertices {
		switch t.Vertices[i].Type {
		case "DEVICE":
			devices++
		case "CLIENT":
			clients++
		}
	}

	linkRateMetric := metricName("link_rate_mbps")
	linkExpMetric := metricName("link_experience_score")

	for i := range t.Edges {
		e := &t.Edges[i]

		switch e.Type {
		case "WIRED":
			wired++

			if e.Duplex == "FULL_DUPLEX" {
				fullDuplex++
			}

			edgeTags := buildTopologyEdgeTags(e, "link_type:WIRED", siteTag, sourceTag)
			_ = r.reportGauge(linkRateMetric, e.RateMbps.Val, edgeTags)

		case "WIRELESS":
			wireless++

			if e.RadioBand != "" {
				if bandCounts == nil {
					bandCounts = make(map[string]int)
				}

				bandCounts[e.RadioBand]++
			}

			if e.ExperienceScore.Val > 0 {
				edgeTags := buildTopologyEdgeTags(e, "link_type:WIRELESS", siteTag, sourceTag)
				_ = r.reportGauge(linkExpMetric, e.ExperienceScore.Val, edgeTags)
			}
		}
	}

	summary := map[string]float64{
		"vertices_total":       float64(len(t.Vertices)),
		"edges_total":          float64(len(t.Edges)),
		"devices_total":        float64(devices),
		"clients_total":        float64(clients),
		"connections_wired":    float64(wired),
		"connections_wireless": float64(wireless),
		"wired_full_duplex":    float64(fullDuplex),
		"has_unknown_switch":   unknownSwitch,
	}

	for name, value := range summary {
		_ = r.reportGauge(metricName(name), value, siteTags)
	}

	bandMetric := metricName("connections_by_band")

	for band, count := range bandCounts {
		bandTags := []string{
			"band:" + band,
			siteTags[0],
			siteTags[1],
		}
		_ = r.reportGauge(bandMetric, float64(count), bandTags)
	}
}

func buildTopologyEdgeTags(e *unifi.TopologyEdge, linkTypeTag, siteTag, sourceTag string) []string {
	tags := make([]string, 0, 7)

	if e.UplinkMac != "" {
		tags = append(tags, "uplink_mac:"+e.UplinkMac)
	}

	if p := topologyPort(e.UplinkPortNumber); p != "" {
		tags = append(tags, "uplink_port:"+p)
	}

	if e.DownlinkMac != "" {
		tags = append(tags, "downlink_mac:"+e.DownlinkMac)
	}

	if p := topologyPort(e.DownlinkPortNumber); p != "" {
		tags = append(tags, "downlink_port:"+p)
	}

	tags = append(tags, linkTypeTag)

	if siteTag != "" {
		tags = append(tags, siteTag)
	}

	if sourceTag != "" {
		tags = append(tags, sourceTag)
	}

	return tags
}

func topologyPort(p unifi.FlexInt) string {
	if math.IsNaN(p.Val) || math.IsInf(p.Val, 0) || p.Val < 1 || p.Val > math.MaxInt32 || math.Trunc(p.Val) != p.Val {
		return ""
	}

	return strconv.Itoa(int(p.Val))
}
