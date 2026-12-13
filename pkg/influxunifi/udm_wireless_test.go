//nolint:testpackage // white-box: exercises the unexported batch functions.
package influxunifi

import (
	"encoding/json"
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

// countingReport also accepts the device counts batchUDM adds.
type countingReport struct {
	captureReport
}

func (c *countingReport) addCount(item, ...int) {}

func TestBatchUDMWirelessWithoutStatAp(t *testing.T) {
	t.Parallel()

	var udm unifi.UDM

	require.NoError(t, json.Unmarshal([]byte(network11UDR7WirelessJSON), &udm))
	require.Nil(t, udm.Stat.Ap, "Network 11 omits stat.ap")

	udm.SiteName = "Default"
	udm.SourceName = "https://udr7.example"

	r := &countingReport{}
	(&InfluxUnifi{}).batchUDM(r, &udm)

	tables := map[string]int{}
	for _, m := range r.sent {
		tables[m.Table]++
	}

	assert.Equal(t, 1, tables["uap"], "the built-in AP point must be written without stat.ap")
	assert.Equal(t, 1, tables["uap_radios"], "radio points must be written without stat.ap")
	assert.Equal(t, 1, tables["uap_vaps"], "VAP points must be written without stat.ap")
}

func TestBatchUDMWithoutWirelessTablesSkipsUAP(t *testing.T) {
	t.Parallel()

	// A UDM Pro has no built-in WiFi: no stat.ap and no radio or VAP tables.
	udm := unifi.UDM{Adopted: unifi.FlexBool{Val: true}, Name: "Gateway", Type: "udm"}

	r := &countingReport{}
	(&InfluxUnifi{}).batchUDM(r, &udm)

	for _, m := range r.sent {
		assert.NotContains(t, []string{"uap", "uap_radios", "uap_vaps"}, m.Table)
	}
}
