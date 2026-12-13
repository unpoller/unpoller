//nolint:testpackage // white-box: exercises the unexported batch functions.
package datadogunifi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
)

// UniFi Network 11 UDR7: stat has only "wireless", not "ap", but the radio and VAP tables are still top-level.
const network11UDR7WirelessJSON = `{
	"adopted": true,
	"type": "udm",
	"model": "UDMA67A",
	"name": "Gateway",
	"mac": "aa:bb:cc:dd:ee:ff",
	"stat": {
		"wireless": {
			"wifi_tx_retry_packets": 26415,
			"wifi_tx_attempt_packets": 245244
		}
	},
	"radio_table": [
		{"name": "wifi0", "radio": "ng", "ht": 20, "max_txpower": 23, "min_txpower": 1, "nss": 2, "radio_caps": 1}
	],
	"radio_table_stats": [
		{"name": "wifi0", "radio": "ng", "channel": 13, "cu_total": 8, "num_sta": 13, "tx_power": 15, "tx_retries": 9}
	],
	"vap_table": [
		{"name": "wifi0", "bssid": "aa:bb:cc:dd:ee:01", "radio": "ng", "radio_name": "wifi0", "essid": "home",
		 "usage": "user", "up": true, "num_satisfaction_sta": 12, "avg_client_signal": -54, "satisfaction": 100}
	]
}`

func countGauges(r *gaugeReport, prefix string) int {
	n := 0

	for key := range r.gauges {
		if strings.HasPrefix(key, prefix) {
			n++
		}
	}

	return n
}

func TestBatchUDMWirelessWithoutStatAp(t *testing.T) {
	t.Parallel()

	var udm unifi.UDM

	require.NoError(t, json.Unmarshal([]byte(network11UDR7WirelessJSON), &udm))
	require.Nil(t, udm.Stat.Ap, "Network 11 omits stat.ap")

	r := &gaugeReport{report: &Report{Counts: &Counts{Val: map[item]int{}}}, gauges: map[string]recordedGauge{}}
	(&DatadogUnifi{}).batchUDM(r, &udm)

	assert.NotZero(t, countGauges(r, "unifi.uap."), "built-in AP gauges must be reported without stat.ap")
	assert.NotZero(t, countGauges(r, "unifi.uap_radios."), "radio gauges must be reported without stat.ap")
	assert.NotZero(t, countGauges(r, "unifi.uap_vaps."), "VAP gauges must be reported without stat.ap")
}

func TestBatchUDMWithoutWirelessTablesSkipsUAP(t *testing.T) {
	t.Parallel()

	// A UDM Pro has no built-in WiFi: no stat.ap and no radio or VAP tables.
	udm := unifi.UDM{Adopted: unifi.FlexBool{Val: true}, Name: "Gateway", Type: "udm"}

	r := &gaugeReport{report: &Report{Counts: &Counts{Val: map[item]int{}}}, gauges: map[string]recordedGauge{}}
	(&DatadogUnifi{}).batchUDM(r, &udm)

	assert.Zero(t, countGauges(r, "unifi.uap."))
	assert.Zero(t, countGauges(r, "unifi.uap_radios."))
	assert.Zero(t, countGauges(r, "unifi.uap_vaps."))
}
