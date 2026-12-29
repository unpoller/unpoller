// Package influxunifi provides the methods to turn UniFi measurements into influx
// data-points with appropriate tags and fields.
package influxunifi

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	influxdb3 "github.com/InfluxCommunity/influxdb3-go/v2/influxdb3"
	influx "github.com/influxdata/influxdb-client-go/v2"
	influxV1 "github.com/influxdata/influxdb1-client/v2"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/poller"
	"github.com/unpoller/unpoller/pkg/webserver"
	"golift.io/cnfg"
)

// PluginName is the name of this plugin.
const PluginName = "influxdb"

const (
	defaultInterval     = 30 * time.Second
	minimumInterval     = 10 * time.Second
	defaultInfluxDB     = "unifi"
	defaultInfluxUser   = "unifipoller"
	defaultInfluxOrg    = "unifi"
	defaultInfluxBucket = "unifi"
	defaultInfluxURL    = "http://127.0.0.1:8086"
	defaultInfluxDBV3   = "unifi"
)

// Config defines the data needed to store metrics in InfluxDB.
type Config struct {
	Interval cnfg.Duration `json:"interval,omitempty" toml:"interval,omitempty" xml:"interval" yaml:"interval"`

	// RoundPollTimestamps rounds the poll time to the nearest second for points without an explicit timestamp.
	RoundPollTimestamps bool `json:"round_poll_timestamps" toml:"round_poll_timestamps" xml:"round_poll_timestamps" yaml:"round_poll_timestamps"`

	// Pass controls the influxdb v1 password to write metrics with
	Pass string `json:"pass,omitempty" toml:"pass,omitempty" xml:"pass" yaml:"pass"`
	// User controls the influxdb v1 user to write metrics with
	User string `json:"user,omitempty" toml:"user,omitempty" xml:"user" yaml:"user"`
	// DB controls the influxdb v1 database to write metrics to
	DB string `json:"db,omitempty" toml:"db,omitempty" xml:"db" yaml:"db"`

	// AuthToken is the secret for v2 influxdb
	AuthToken string `json:"auth_token,omitempty" toml:"auth_token,omitempty" xml:"auth_token" yaml:"auth_token"`
	// Org is the influx org to put metrics under for v2 influxdb
	Org string `json:"org,omitempty" toml:"org,omitempty" xml:"org" yaml:"org"`
	// Bucket is the influx bucket to put metrics under for v2 influxdb
	Bucket string `json:"bucket,omitempty" toml:"bucket,omitempty" xml:"bucket" yaml:"bucket"`
	// BatchSize controls the async batch size for v2 influxdb client mode
	BatchSize uint `json:"batch_size,omitempty" toml:"batch_size,omitempty" xml:"batch_size" yaml:"batch_size"`

	// Version selects the InfluxDB API: 1, 2, or 3. When unset, auth_token enables v2, otherwise v1.
	Version uint `json:"version,omitempty" toml:"version,omitempty" xml:"version" yaml:"version"`
	// Database is the InfluxDB v3 database to write metrics to.
	Database string `json:"database,omitempty" toml:"database,omitempty" xml:"database" yaml:"database"`
	// UseV2API when true sends v3 writes through the v2-compatible API (InfluxDB Cloud).
	UseV2API bool `json:"use_v2_api,omitempty" toml:"use_v2_api,omitempty" xml:"use_v2_api" yaml:"use_v2_api"`

	// URL details which influxdb url to use to report metrics to.
	URL string `json:"url,omitempty" toml:"url,omitempty" xml:"url" yaml:"url"`
	// Disable when true will disable the influxdb output.
	Disable bool `json:"disable" toml:"disable" xml:"disable,attr" yaml:"disable"`
	// VerifySSL when true will require ssl verification.
	VerifySSL bool `json:"verify_ssl" toml:"verify_ssl" xml:"verify_ssl" yaml:"verify_ssl"`
	// DeadPorts when true will save data for dead ports, for example ports that are down or disabled.
	DeadPorts bool `json:"dead_ports" toml:"dead_ports" xml:"dead_ports" yaml:"dead_ports"`
	// Tags are global tags applied to every metric written to InfluxDB. Per-metric
	// tags take precedence and will not be overwritten by a global tag of the same name.
	Tags map[string]string `json:"tags,omitempty" toml:"tags,omitempty" xml:"tags" yaml:"tags,omitempty"`
}

// InfluxDB allows the data to be nested in the config file.
type InfluxDB struct {
	*Config `json:"influxdb" toml:"influxdb" xml:"influxdb" yaml:"influxdb"`
}

// InfluxUnifi is returned by New() after you provide a Config.
type InfluxUnifi struct {
	Collector      poller.Collect
	InfluxV1Client influxV1.Client
	InfluxV2Client influx.Client
	InfluxV3Client *influxdb3.Client
	LastCheck      time.Time
	Version        InfluxVersion
	*InfluxDB
}

var _ poller.OutputPlugin = &InfluxUnifi{}

type metric struct {
	Table  string
	Tags   map[string]string
	Fields map[string]any
	TS     time.Time
}

func init() { // nolint: gochecknoinits
	u := &InfluxUnifi{InfluxDB: &InfluxDB{}, LastCheck: time.Now()}

	poller.NewOutput(&poller.Output{
		Name:         PluginName,
		Config:       u.InfluxDB,
		OutputPlugin: u,
	})
}

// PollController runs forever, polling UniFi and pushing to InfluxDB
// This is started by Run() or RunBoth() after everything checks out.
func (u *InfluxUnifi) PollController() {
	interval := u.Interval.Round(time.Second)
	ticker := time.NewTicker(interval)
	version := strconv.FormatUint(uint64(u.Version), 10)

	u.Logf("Poller->InfluxDB started, version: %s, interval: %v, dp: %v, db: %s, url: %s, bucket: %s, org: %s, database: %s",
		version, interval, u.DeadPorts, u.DB, u.URL, u.Bucket, u.Org, u.Database)

	for u.LastCheck = range ticker.C {
		u.Poll(interval)
	}
}

func (u *InfluxUnifi) Poll(interval time.Duration) {
	metrics, err := u.Collector.Metrics(&poller.Filter{Name: "unifi"})
	if err != nil {
		u.LogErrorf("metric fetch for InfluxDB failed: %v", err)

		return
	}

	events, err := u.Collector.Events(&poller.Filter{Name: "unifi", Dur: interval})
	if err != nil {
		u.LogErrorf("event fetch for InfluxDB failed: %v", err)

		return
	}

	report, err := u.ReportMetrics(metrics, events)
	if err != nil {
		// XXX: reset and re-auth? not sure..
		u.LogErrorf("%v", err)

		return
	}

	u.Logf("UniFi Metrics Recorded. %v", report)
}

func (u *InfluxUnifi) Enabled() bool {
	if u == nil {
		return false
	}

	if u.Config == nil {
		return false
	}

	return !u.Disable
}

func (u *InfluxUnifi) DebugOutput() (bool, error) {
	if u == nil {
		return true, nil
	}

	if !u.Enabled() {
		return true, nil
	}

	u.setConfigDefaults()

	_, err := url.Parse(u.URL)
	if err != nil {
		return false, fmt.Errorf("invalid influx URL: %v", err)
	}

	switch u.Version {
	case InfluxV3:
		client, err := u.newInfluxV3Client()
		if err != nil {
			return false, err
		}

		u.InfluxV3Client = client
	case InfluxV2:
		// we're a version 2
		tlsConfig := &tls.Config{InsecureSkipVerify: !u.VerifySSL} // nolint: gosec
		serverOptions := influx.DefaultOptions().SetTLSConfig(tlsConfig).SetBatchSize(u.BatchSize)
		u.InfluxV2Client = influx.NewClientWithOptions(u.URL, u.AuthToken, serverOptions)

		ctx, cancel := context.WithTimeout(context.Background(), time.Second*2)
		defer cancel()

		ok, err := u.InfluxV2Client.Ping(ctx)
		if err != nil {
			return false, err
		}

		if !ok {
			return false, fmt.Errorf("unsuccessful ping to influxdb2")
		}
	default:
		u.InfluxV1Client, err = influxV1.NewHTTPClient(influxV1.HTTPConfig{
			Addr:      u.URL,
			Username:  u.User,
			Password:  u.Pass,
			TLSConfig: &tls.Config{InsecureSkipVerify: !u.VerifySSL}, // nolint: gosec
		})
		if err != nil {
			return false, fmt.Errorf("making client: %w", err)
		}

		_, _, err = u.InfluxV1Client.Ping(time.Second * 2)
		if err != nil {
			return false, fmt.Errorf("unsuccessful ping to influxdb1")
		}
	}

	return true, nil
}

// Run runs a ticker to poll the unifi server and update influxdb.
func (u *InfluxUnifi) Run(c poller.Collect) error {
	u.Collector = c

	if !u.Enabled() {
		u.LogDebugf("InfluxDB config missing (or disabled), InfluxDB output disabled!")

		return nil
	}

	u.Logf("InfluxDB enabled")

	var err error

	u.setConfigDefaults()

	_, err = url.Parse(u.URL)
	if err != nil {
		u.LogErrorf("invalid influx URL: %v", err)

		return err
	}

	switch u.Version {
	case InfluxV3:
		client, err := u.newInfluxV3Client()
		if err != nil {
			return err
		}

		u.InfluxV3Client = client
	case InfluxV2:
		// we're a version 2
		tlsConfig := &tls.Config{InsecureSkipVerify: !u.VerifySSL} // nolint: gosec
		serverOptions := influx.DefaultOptions().SetTLSConfig(tlsConfig).SetBatchSize(u.BatchSize)
		u.InfluxV2Client = influx.NewClientWithOptions(u.URL, u.AuthToken, serverOptions)
	default:
		u.InfluxV1Client, err = influxV1.NewHTTPClient(influxV1.HTTPConfig{
			Addr:      u.URL,
			Username:  u.User,
			Password:  u.Pass,
			TLSConfig: &tls.Config{InsecureSkipVerify: !u.VerifySSL}, // nolint: gosec
		})
		if err != nil {
			return fmt.Errorf("making client: %w", err)
		}
	}

	fake := *u.Config
	fake.Pass = strconv.FormatBool(fake.Pass != "")
	fake.AuthToken = strconv.FormatBool(fake.AuthToken != "")

	webserver.UpdateOutput(&webserver.Output{Name: PluginName, Config: fake})
	u.PollController()

	return nil
}

func (u *InfluxUnifi) setConfigDefaults() {
	if u.URL == "" {
		u.URL = defaultInfluxURL
	}

	if strings.HasPrefix(u.AuthToken, "file://") {
		u.AuthToken = u.getPassFromFile(strings.TrimPrefix(u.AuthToken, "file://"))
	}

	u.Version = u.resolveInfluxVersion()

	switch u.Version {
	case InfluxV3:
		if u.Database == "" {
			u.Database = defaultInfluxDBV3
		}
	case InfluxV2:
		if u.Org == "" {
			u.Org = defaultInfluxOrg
		}

		if u.Bucket == "" {
			u.Bucket = defaultInfluxBucket
		}

		if u.BatchSize == 0 {
			u.BatchSize = 20
		}
	default:
		if u.User == "" {
			u.User = defaultInfluxUser
		}

		if strings.HasPrefix(u.Pass, "file://") {
			u.Pass = u.getPassFromFile(strings.TrimPrefix(u.Pass, "file://"))
		}

		if u.Pass == "" {
			u.Pass = defaultInfluxUser
		}

		if u.DB == "" {
			u.DB = defaultInfluxDB
		}
	}

	if u.Interval.Duration == 0 {
		u.Interval = cnfg.Duration{Duration: defaultInterval}
	} else if u.Interval.Duration < minimumInterval {
		u.Interval = cnfg.Duration{Duration: minimumInterval}
	}

	u.Interval = cnfg.Duration{Duration: u.Interval.Round(time.Second)}
}

func (u *InfluxUnifi) resolveInfluxVersion() InfluxVersion {
	switch u.Config.Version {
	case 3:
		return InfluxV3
	case 2:
		return InfluxV2
	case 1:
		return InfluxV1
	default:
		if u.AuthToken != "" {
			return InfluxV2
		}

		return InfluxV1
	}
}

func (u *InfluxUnifi) newInfluxV3Client() (*influxdb3.Client, error) {
	if u.AuthToken == "" {
		return nil, fmt.Errorf("influxdb v3 requires auth_token")
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: !u.VerifySSL}, //nolint:gosec
		},
	}

	return influxdb3.New(influxdb3.ClientConfig{
		Host:       u.URL,
		Token:      u.AuthToken,
		Database:   u.Database,
		HTTPClient: httpClient,
		WriteOptions: &influxdb3.WriteOptions{
			UseV2Api: u.UseV2API,
		},
	})
}

func (u *InfluxUnifi) getPassFromFile(filename string) string {
	b, err := os.ReadFile(filename)
	if err != nil {
		u.LogErrorf("Reading InfluxDB Password File: %v", err)
	}

	return strings.TrimSpace(string(b))
}

// ReportMetrics batches all device and client data into influxdb data points.
// Call this after you've collected all the data you care about.
// Returns an error if influxdb calls fail, otherwise returns a report.
func (u *InfluxUnifi) ReportMetrics(m *poller.Metrics, e *poller.Events) (*Report, error) {
	r := &Report{
		Version: u.Version,
		Metrics: m,
		Events:  e,
		ch:      make(chan *metric),
		Start:   time.Now(),
		Counts:  &Counts{Val: make(map[item]int)},
	}
	defer close(r.ch)

	switch u.Version {
	case InfluxV3:
		go u.collect(r, r.ch)

		u.loopPoints(r)
		r.wg.Wait()

		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		if err := u.InfluxV3Client.WritePoints(ctx, r.v3); err != nil {
			return nil, fmt.Errorf("influxdb3.WritePoints: %w", err)
		}
	case InfluxV2:
		// Make a new Influx Points Batcher.
		r.writer = u.InfluxV2Client.WriteAPI(u.Org, u.Bucket)

		go u.collect(r, r.ch)
		// Batch all the points.
		u.loopPoints(r)
		r.wg.Wait() // wait for all points to finish batching!

		// Flush all the points.
		r.writer.Flush()
	default:
		var err error

		// Make a new Influx Points Batcher.
		r.bp, err = influxV1.NewBatchPoints(influxV1.BatchPointsConfig{Database: u.DB})
		if err != nil {
			return nil, fmt.Errorf("influx.NewBatchPoint: %w", err)
		}

		go u.collect(r, r.ch)
		// Batch all the points.
		u.loopPoints(r)
		r.wg.Wait() // wait for all points to finish batching!

		// Send all the points.
		if err = u.InfluxV1Client.Write(r.bp); err != nil {
			return nil, fmt.Errorf("influxdb.Write(points): %w", err)
		}
	}

	r.Elapsed = time.Since(r.Start)

	return r, nil
}

// collect runs in a go routine and batches all the points.
func (u *InfluxUnifi) collect(r report, ch chan *metric) {
	pollTime := r.metrics().TS
	if u.RoundPollTimestamps {
		pollTime = pollTime.Round(time.Second)
	}

	for m := range ch {
		if m.TS.IsZero() {
			m.TS = pollTime
		}

		tags := u.mergeGlobalTags(m.Tags)

		switch u.Version {
		case InfluxV3:
			pt := influxdb3.NewPoint(m.Table, tags, m.Fields, m.TS)
			r.batchV3(m, pt)
		case InfluxV2:
			pt := influx.NewPoint(m.Table, tags, m.Fields, m.TS)
			r.batchV2(m, pt)
		default:
			pt, err := influxV1.NewPoint(m.Table, tags, m.Fields, m.TS)
			if err == nil {
				r.batchV1(m, pt)
			}

			r.error(err)
		}

		r.done()
	}
}

// mergeGlobalTags returns a tag map containing the per-metric tags layered on
// top of the configured global tags. Per-metric tags win on key collision so
// device/site identifiers can never be overwritten by a misconfigured global.
func (u *InfluxUnifi) mergeGlobalTags(tags map[string]string) map[string]string {
	if len(u.Tags) == 0 {
		return tags
	}

	merged := make(map[string]string, len(u.Tags)+len(tags))
	for k, v := range u.Tags {
		merged[k] = v
	}

	for k, v := range tags {
		merged[k] = v
	}

	return merged
}

// loopPoints kicks off 3 or 7 go routines to process metrics and send them
// to the collect routine through the metric channel.
func (u *InfluxUnifi) loopPoints(r report) {
	m := r.metrics()

	for _, s := range m.RogueAPs {
		u.switchExport(r, s)
	}

	for _, s := range m.Sites {
		u.switchExport(r, s)
	}

	for _, s := range m.SitesDPI {
		u.batchSiteDPI(r, s)
	}

	for _, s := range m.Clients {
		u.switchExport(r, s)
	}

	for _, s := range m.Devices {
		u.switchExport(r, s)
	}

	for _, st := range m.SpeedTests {
		u.switchExport(r, st)
	}

	for _, s := range r.events().Logs {
		u.switchExport(r, s)
	}

	appTotal := make(totalsDPImap)
	catTotal := make(totalsDPImap)

	for _, s := range m.ClientsDPI {
		u.batchClientDPI(r, s, appTotal, catTotal)
	}

	reportClientDPItotals(r, appTotal, catTotal)

	for _, w := range m.WANConfigs {
		u.switchExport(r, w)
	}

	for _, p := range m.FirewallPolicies {
		u.switchExport(r, p)
	}

	for _, t := range m.Topologies {
		u.switchExport(r, t)
	}

	for _, a := range m.PortAnomalies {
		u.switchExport(r, a)
	}

	for _, v := range m.VPNMeshes {
		u.switchExport(r, v)
	}

	// v5.26.0 additions.
	for _, ds := range m.IntegrationDevStats {
		if d, ok := ds.(*unifi.IntegrationDeviceStats); ok {
			u.batchIntegrationDeviceStats(r, d)
		}
	}

	for _, ws := range m.WANStatuses {
		if w, ok := ws.(*unifi.WANStatus); ok {
			u.batchWANStatus(r, w)
		}
	}

	for _, pf := range m.PortForwards {
		if v, ok := pf.(*unifi.PortForward); ok {
			u.batchPortForward(r, v)
		}
	}

	for _, sc := range m.SSLCertificates {
		if v, ok := sc.(*unifi.SSLCertificate); ok {
			u.batchSSLCertificate(r, v)
		}
	}

	for _, ud := range m.UPSDevices {
		if v, ok := ud.(*unifi.UPSDeviceSelector); ok {
			u.batchUPSDevice(r, v)
		}
	}

	for _, nd := range m.UNASDevices {
		if v, ok := nd.(*unifi.UNASDevice); ok {
			u.batchUNASDevice(r, v)
		}
	}

	for _, pd := range m.ProtectDevices {
		if v, ok := pd.(*unifi.ProtectDevices); ok {
			u.batchProtectDevices(r, v)
		}
	}

	for _, wb := range m.WifiBroadcasts {
		if v, ok := wb.(*unifi.WifiBroadcast); ok {
			u.batchWifiBroadcast(r, v)
		}
	}

	for _, fz := range m.FirewallZones {
		if v, ok := fz.(*unifi.FirewallZone); ok {
			u.batchFirewallZone(r, v)
		}
	}

	for _, ar := range m.ACLRules {
		if v, ok := ar.(*unifi.ACLRule); ok {
			u.batchACLRule(r, v)
		}
	}

	for _, vs := range m.VPNServers {
		if v, ok := vs.(*unifi.VPNServer); ok {
			u.batchVPNServer(r, v)
		}
	}

	for _, st := range m.SiteToSiteTunnels {
		if v, ok := st.(*unifi.SiteToSiteTunnel); ok {
			u.batchSiteToSiteTunnel(r, v)
		}
	}

	for _, lag := range m.LAGs {
		if v, ok := lag.(*unifi.LAG); ok {
			u.batchLAG(r, v)
		}
	}

	for _, md := range m.MCLAGDomains {
		if v, ok := md.(*unifi.MCLAGDomain); ok {
			u.batchMCLAGDomain(r, v)
		}
	}

	for _, ss := range m.SwitchStacks {
		if v, ok := ss.(*unifi.SwitchStack); ok {
			u.batchSwitchStack(r, v)
		}
	}

	for _, dp := range m.DNSPolicies {
		if v, ok := dp.(*unifi.DNSPolicy); ok {
			u.batchDNSPolicy(r, v)
		}
	}

	for _, rp := range m.RADIUSProfiles {
		if v, ok := rp.(*unifi.RADIUSProfile); ok {
			u.batchRADIUSProfile(r, v)
		}
	}

	for _, tml := range m.TrafficMatchingLists {
		if v, ok := tml.(*unifi.TrafficMatchingList); ok {
			u.batchTrafficMatchingList(r, v)
		}
	}

	for _, hv := range m.HotspotVouchers {
		if v, ok := hv.(*unifi.HotspotVoucher); ok {
			u.batchHotspotVoucher(r, v)
		}
	}

	for _, da := range m.DPIApplications {
		if v, ok := da.(*unifi.DPIApplication); ok {
			u.batchDPIApplication(r, v)
		}
	}

	for _, dc := range m.DPICategories {
		if v, ok := dc.(*unifi.DPICategory); ok {
			u.batchDPICategory(r, v)
		}
	}

	for _, pd := range m.PendingDevices {
		if v, ok := pd.(*unifi.PendingDevice); ok {
			u.batchPendingDevice(r, v)
		}
	}

	for _, co := range m.Countries {
		if v, ok := co.(*unifi.Country); ok {
			u.batchCountry(r, v)
		}
	}
}

func (u *InfluxUnifi) switchExport(r report, v any) { //nolint:cyclop
	switch v := v.(type) {
	case *unifi.RogueAP:
		u.batchRogueAP(r, v)
	case *unifi.UAP:
		u.batchUAP(r, v)
	case *unifi.USW:
		u.batchUSW(r, v)
	case *unifi.PDU:
		u.batchPDU(r, v)
	case *unifi.USG:
		u.batchUSG(r, v)
	case *unifi.UXG:
		u.batchUXG(r, v)
	case *unifi.UBB:
		u.batchUBB(r, v)
	case *unifi.UCI:
		u.batchUCI(r, v)
	case *unifi.UDB:
		u.batchUDB(r, v)
	case *unifi.UMBB:
		u.batchUMBB(r, v)
	case *unifi.UDM:
		u.batchUDM(r, v)
	case *unifi.Site:
		u.batchSite(r, v)
	case *unifi.Client:
		u.batchClient(r, v)
	case *unifi.Event:
		u.batchEvent(r, v)
	case *unifi.IDS:
		u.batchIDs(r, v)
	case *unifi.Alarm:
		u.batchAlarms(r, v)
	case *unifi.Anomaly:
		u.batchAnomaly(r, v)
	case *unifi.SpeedTestResult:
		u.batchSpeedTest(r, v)
	case *unifi.WANEnrichedConfiguration:
		u.batchWAN(r, v)
	case *unifi.FirewallPolicy:
		u.batchFirewallPolicy(r, v)
	case *unifi.Topology:
		u.batchTopology(r, v)
	case *unifi.PortAnomaly:
		u.batchPortAnomaly(r, v)
	case *unifi.MagicSiteToSiteVPN:
		u.batchMagicSiteToSiteVPN(r, v)
	default:
		if u.Collector.Poller().LogUnknownTypes {
			u.LogDebugf("unknown export type: %T", v)
		}
	}
}
