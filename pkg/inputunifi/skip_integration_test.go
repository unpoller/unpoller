package inputunifi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/inputunifi"
	"github.com/unpoller/unpoller/pkg/poller"
	"golift.io/cnfg"
	"golift.io/cnfgfile"
)

// integrationFake is a fake Network controller serving enough of the legacy and
// Integration/v1 APIs for API-key initialization and one poll to succeed, while
// recording every Integration/v1 path requested.
type integrationFake struct {
	mu                sync.Mutex
	vouchersForbidden bool
	sitesStatus       int
	integrationPaths  []string
}

func (f *integrationFake) start(t *testing.T) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := `{"meta":{"rc":"ok"},"data":[]}`

		switch path := r.URL.Path; {
		case path == "/", path == unifi.APILoginPathNew:
		case path == "/proxy/network/status", path == unifi.APIStatusPath:
			body = `{"meta":{"server_version":"10.6.109"}}`
		case path == "/proxy/network/api/stat/sites", path == "/api/stat/sites":
			body = `{"data":[{"name":"default","desc":"Main"}]}`
		case strings.HasSuffix(path, "/stat/sysinfo"):
			body = `{"data":[{"hostname":"controller","version":"10.6.109","update_available":false}]}`
		case strings.HasSuffix(path, "/stat/device"), strings.HasSuffix(path, "/stat/sta"):
		case strings.HasSuffix(path, "/integration/v1/sites"):
			f.record(path)

			if f.sitesStatus != 0 {
				w.WriteHeader(f.sitesStatus)

				return
			}

			body = `{"offset":0,"limit":200,"count":1,"totalCount":1,` +
				`"data":[{"id":"site-1","internalReference":"default","name":"Default"}]}`
		case strings.Contains(path, "/integration/v1/"):
			f.record(path)

			if f.vouchersForbidden && strings.HasSuffix(path, "/hotspot/vouchers") {
				w.WriteHeader(http.StatusForbidden)

				return
			}

			body = `{"offset":0,"limit":200,"count":0,"totalCount":0,"data":[]}`
		default:
			w.WriteHeader(http.StatusNotFound)
		}

		_, err := w.Write([]byte(body))
		assert.NoError(t, err)
	}))
	t.Cleanup(srv.Close)

	return srv
}

func (f *integrationFake) record(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.integrationPaths = append(f.integrationPaths, path)
}

func (f *integrationFake) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.integrationPaths = nil
}

func (f *integrationFake) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.integrationPaths...)
}

func hasPathSuffix(paths []string, suffix string) bool {
	for _, p := range paths {
		if strings.HasSuffix(p, suffix) {
			return true
		}
	}

	return false
}

func hasPathContaining(paths []string, sub string) bool {
	for _, p := range paths {
		if strings.Contains(p, sub) {
			return true
		}
	}

	return false
}

func integrationInput(
	t *testing.T,
	srv *httptest.Server,
	logger poller.Logger,
	defaults, controller []string,
) *inputunifi.InputUnifi {
	t.Helper()

	disabled, enabled := false, true
	u := &inputunifi.InputUnifi{Config: &inputunifi.Config{
		Default: inputunifi.Controller{SkipIntegration: defaults},
		Controllers: []*inputunifi.Controller{{
			URL: srv.URL, APIKey: "test-api-key",
			SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
			SaveTraffic: &disabled, SaveSpeedTest: &disabled, SkipDeviceTags: &enabled,
			SkipIntegration: controller,
		}},
	}}
	require.NoError(t, u.Initialize(logger))
	require.NotNil(t, u.Controllers[0].Unifi)
	t.Cleanup(u.Controllers[0].Unifi.CloseIdleConnections)

	return u
}

// TestSkipIntegrationHotspotVouchers covers unpoller/unpoller#1129: a view-only API key
// gets 403 Forbidden on /hotspot/vouchers, and skipping hotspot_vouchers avoids issuing
// the request (and therefore suppresses the error log) while keeping other collections.
func TestSkipIntegrationHotspotVouchers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name             string
		defaults         []string
		controller       []string
		wantSkipped      bool
		wantAllSkipped   bool
		wantOtherEnabled bool
	}{
		{
			name:             "unset fetches hotspot vouchers",
			wantSkipped:      false,
			wantOtherEnabled: true,
		},
		{
			name:             "defaults skips hotspot vouchers",
			defaults:         []string{inputunifi.IntegrationHotspotVouchers},
			wantSkipped:      true,
			wantOtherEnabled: true,
		},
		{
			name:             "controller skips hotspot vouchers",
			controller:       []string{inputunifi.IntegrationHotspotVouchers},
			wantSkipped:      true,
			wantOtherEnabled: true,
		},
		{
			name:             "controller empty slice overrides defaults",
			defaults:         []string{inputunifi.IntegrationHotspotVouchers},
			controller:       []string{},
			wantSkipped:      false,
			wantOtherEnabled: true,
		},
		{
			name:             "controller none overrides defaults",
			defaults:         []string{inputunifi.IntegrationHotspotVouchers},
			controller:       []string{inputunifi.IntegrationSkipNone},
			wantSkipped:      false,
			wantOtherEnabled: true,
		},
		{
			name:             "controller other collection overrides defaults",
			defaults:         []string{inputunifi.IntegrationHotspotVouchers},
			controller:       []string{inputunifi.IntegrationACLRules},
			wantSkipped:      false,
			wantOtherEnabled: true,
		},
		{
			name:             "case-insensitive and comma-separated entries",
			controller:       []string{" HOTSPOT_VOUCHERS , acl_rules "},
			wantSkipped:      true,
			wantOtherEnabled: true,
		},
		{
			name:           "all skips every integration endpoint",
			defaults:       []string{inputunifi.IntegrationSkipAll},
			wantSkipped:    true,
			wantAllSkipped: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &integrationFake{vouchersForbidden: true}
			srv := fake.start(t)
			logger := &captureLogger{}
			u := integrationInput(t, srv, logger, tc.defaults, tc.controller)

			fake.reset()

			_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
			require.NoError(t, err)

			paths := fake.paths()

			if tc.wantSkipped {
				assert.False(t, hasPathSuffix(paths, "/hotspot/vouchers"), "hotspot vouchers must not be requested")
				assert.NotContains(t, logger.errors(), "/hotspot/vouchers")
				assert.NotContains(t, logger.errors(), "403")
			} else {
				assert.True(t, hasPathSuffix(paths, "/hotspot/vouchers"), "hotspot vouchers must be requested")
				assert.Contains(t, logger.errors(), "/hotspot/vouchers")
				assert.Contains(t, logger.errors(), "403")
			}

			if tc.wantAllSkipped {
				assert.Empty(t, paths, "skip_integration=all must not call any Integration/v1 endpoint")
			}

			if tc.wantOtherEnabled {
				assert.True(t, hasPathSuffix(paths, "/integration/v1/sites"), "other Integration/v1 calls must still run")
			}
		})
	}
}

// TestSkipIntegrationEveryCollection verifies that every documented Integration/v1 collection
// name skips its corresponding HTTP request, and that skipping all per-site collections also
// skips the Integration/v1 site lookup.
func TestSkipIntegrationEveryCollection(t *testing.T) {
	t.Parallel()

	baselineFake := &integrationFake{}
	baselineSrv := baselineFake.start(t)
	baselineInput := integrationInput(t, baselineSrv, nil, nil, nil)

	baselineFake.reset()

	_, err := baselineInput.Metrics(&poller.Filter{Path: baselineInput.Controllers[0].URL})
	require.NoError(t, err)

	baseline := baselineFake.paths()
	require.NotEmpty(t, baseline)
	require.True(t, hasPathSuffix(baseline, "/integration/v1/sites"))
	require.True(t, hasPathSuffix(baseline, "/hotspot/vouchers"))

	for _, name := range inputunifi.IntegrationCollections() {
		t.Run("skip_"+name, func(t *testing.T) {
			t.Parallel()

			fake := &integrationFake{}
			srv := fake.start(t)
			u := integrationInput(t, srv, nil, nil, []string{name})

			fake.reset()

			_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
			require.NoError(t, err)

			got := fake.paths()
			assert.Less(t, len(got), len(baseline),
				"skipping %q must omit at least one Integration/v1 request", name)
		})
	}

	t.Run("skip_all_per_site_skips_site_lookup_but_keeps_global", func(t *testing.T) {
		t.Parallel()

		perSite := []string{
			inputunifi.IntegrationDeviceStats,
			inputunifi.IntegrationWifiBroadcasts,
			inputunifi.IntegrationFirewallZones,
			inputunifi.IntegrationACLRules,
			inputunifi.IntegrationVPNServers,
			inputunifi.IntegrationSiteToSiteTunnels,
			inputunifi.IntegrationLAGs,
			inputunifi.IntegrationMCLAGDomains,
			inputunifi.IntegrationSwitchStacks,
			inputunifi.IntegrationDNSPolicies,
			inputunifi.IntegrationRADIUSProfiles,
			inputunifi.IntegrationTrafficMatchingLists,
			inputunifi.IntegrationHotspotVouchers,
		}

		fake := &integrationFake{}
		srv := fake.start(t)
		u := integrationInput(t, srv, nil, nil, perSite)

		fake.reset()

		_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
		require.NoError(t, err)

		got := fake.paths()
		assert.False(t, hasPathContaining(got, "/integration/v1/sites"),
			"skipping every per-site collection must skip Integration/v1 site discovery too")
		assert.NotEmpty(t, got, "global Integration/v1 collections must still run")
	})

	t.Run("skip_all_named_collections_makes_no_integration_requests", func(t *testing.T) {
		t.Parallel()

		fake := &integrationFake{}
		srv := fake.start(t)
		u := integrationInput(t, srv, nil, nil, inputunifi.IntegrationCollections())

		fake.reset()

		_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
		require.NoError(t, err)

		assert.Empty(t, fake.paths())
	})
}

// TestSkipIntegrationDefaultOnlyController checks single-controller setups that configure only
// [unifi.defaults] without any [[unifi.controller]] block.
func TestSkipIntegrationDefaultOnlyController(t *testing.T) {
	t.Parallel()

	fake := &integrationFake{vouchersForbidden: true}
	srv := fake.start(t)
	logger := &captureLogger{}
	disabled, enabled := false, true

	u := &inputunifi.InputUnifi{Config: &inputunifi.Config{
		Default: inputunifi.Controller{
			URL: srv.URL, APIKey: "test-api-key",
			SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
			SaveTraffic: &disabled, SaveSpeedTest: &disabled, SkipDeviceTags: &enabled,
			SkipIntegration: []string{inputunifi.IntegrationHotspotVouchers},
		},
	}}
	require.NoError(t, u.Initialize(logger))
	require.Len(t, u.Controllers, 1)
	require.NotNil(t, u.Controllers[0].Unifi)
	t.Cleanup(u.Controllers[0].Unifi.CloseIdleConnections)

	assert.Contains(t, logger.infoLines(), "Skip Integration: hotspot_vouchers")

	fake.reset()

	_, err := u.Metrics(nil)
	require.NoError(t, err)

	assert.False(t, hasPathSuffix(fake.paths(), "/hotspot/vouchers"))
	assert.NotContains(t, logger.errors(), "403")
}

// TestSkipIntegrationWarnsOnUnknownValue verifies that typos in skip_integration are surfaced
// at startup rather than silently leaving the endpoint enabled.
func TestSkipIntegrationWarnsOnUnknownValue(t *testing.T) {
	t.Parallel()

	t.Run("unknown names log warning", func(t *testing.T) {
		t.Parallel()

		fake := &integrationFake{}
		srv := fake.start(t)
		logger := &captureLogger{}

		integrationInput(t, srv, logger, nil, []string{"hotspot_voucher", "bogus", "hotspot_voucher"})

		errs := logger.errors()
		assert.Contains(t, errs, "unknown skip_integration")
		assert.Contains(t, errs, "hotspot_voucher")
		assert.Contains(t, errs, "bogus")
		assert.Contains(t, errs, inputunifi.IntegrationHotspotVouchers)
	})

	t.Run("valid names do not warn", func(t *testing.T) {
		t.Parallel()

		fake := &integrationFake{}
		srv := fake.start(t)
		logger := &captureLogger{}

		integrationInput(t, srv, logger, nil, []string{" HOTSPOT_VOUCHERS , acl_rules ", "none"})

		assert.NotContains(t, logger.errors(), "unknown skip_integration")
	})
}

func TestSkipIntegrationBindsInEveryConfigFormat(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, name, body string) string {
		t.Helper()

		path := filepath.Join(t.TempDir(), name)
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))

		return path
	}

	for _, tc := range []struct {
		name string
		file string
		body string
	}{
		{
			name: "toml",
			file: "up.conf",
			body: "[unifi.defaults]\n  skip_integration = [\"hotspot_vouchers\", \"acl_rules\"]\n" +
				"[[unifi.controller]]\n  url = \"https://udm-a\"\n  skip_integration = []\n" +
				"[[unifi.controller]]\n  url = \"https://udm-b\"\n",
		},
		{
			name: "json",
			file: "up.json",
			body: `{"unifi":{"defaults":{"skip_integration":["hotspot_vouchers","acl_rules"]},` +
				`"controllers":[{"url":"https://udm-a","skip_integration":[]},{"url":"https://udm-b"}]}}`,
		},
		{
			name: "yaml",
			file: "up.yaml",
			body: "unifi:\n  defaults:\n    skip_integration:\n      - hotspot_vouchers\n      - acl_rules\n" +
				"  controllers:\n    - url: \"https://udm-a\"\n      skip_integration: []\n" +
				"    - url: \"https://udm-b\"\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
			require.NoError(t, cnfgfile.Unmarshal(input, write(t, tc.file, tc.body)))
			assert.Equal(t, []string{"hotspot_vouchers", "acl_rules"}, input.Default.SkipIntegration,
				"skip_integration did not bind on defaults from %s", tc.name)
			require.Len(t, input.Controllers, 2)
			assert.NotNil(t, input.Controllers[0].SkipIntegration,
				"explicit empty skip_integration must stay non-nil in %s", tc.name)
			assert.Empty(t, input.Controllers[0].SkipIntegration)
			assert.Nil(t, input.Controllers[1].SkipIntegration,
				"omitted skip_integration must stay nil in %s so it inherits defaults", tc.name)
		})
	}
}

// TestSkipIntegrationFileEndToEnd verifies the full TOML/JSON/YAML unmarshal + defaults
// inheritance/override + polling pipeline against a local fake controller.
func TestSkipIntegrationFileEndToEnd(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		file   string
		format string
	}{
		{
			name: "toml",
			file: "up.conf",
			format: "[unifi.defaults]\n" +
				"  save_sites = false\n  save_speedtest = false\n  skip_device_tags = true\n" +
				"  skip_integration = [\"hotspot_vouchers\"]\n" +
				"[[unifi.controller]]\n  url = %q\n  api_key = \"key-a\"\n  skip_integration = []\n" +
				"[[unifi.controller]]\n  url = %q\n  api_key = \"key-b\"\n",
		},
		{
			name: "json",
			file: "up.json",
			format: `{"unifi":{"defaults":{"save_sites":false,"save_speedtest":false,` +
				`"skip_device_tags":true,"skip_integration":["hotspot_vouchers"]},` +
				`"controllers":[{"url":%q,"api_key":"key-a","skip_integration":[]},` +
				`{"url":%q,"api_key":"key-b"}]}}`,
		},
		{
			name: "yaml",
			file: "up.yaml",
			format: "unifi:\n  defaults:\n    save_sites: false\n    save_speedtest: false\n" +
				"    skip_device_tags: true\n    skip_integration: [hotspot_vouchers]\n" +
				"  controllers:\n" +
				"    - url: %q\n      api_key: key-a\n      skip_integration: []\n" +
				"    - url: %q\n      api_key: key-b\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fakeOverride := &integrationFake{}
			srvOverride := fakeOverride.start(t)
			fakeInherit := &integrationFake{}
			srvInherit := fakeInherit.start(t)

			path := filepath.Join(t.TempDir(), tc.file)
			body := fmt.Sprintf(tc.format, srvOverride.URL, srvInherit.URL)
			require.NoError(t, os.WriteFile(path, []byte(body), 0o600))

			input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
			require.NoError(t, cnfgfile.Unmarshal(input, path))
			require.NoError(t, input.Initialize(nil))
			require.Len(t, input.Controllers, 2)

			for _, c := range input.Controllers {
				require.NotNil(t, c.Unifi)
				t.Cleanup(c.Unifi.CloseIdleConnections)
			}

			fakeOverride.reset()
			fakeInherit.reset()

			_, err := input.Metrics(nil)
			require.NoError(t, err)

			assert.True(t, hasPathSuffix(fakeOverride.paths(), "/hotspot/vouchers"),
				"controller with skip_integration=[] must override defaults in %s", tc.name)
			assert.False(t, hasPathSuffix(fakeInherit.paths(), "/hotspot/vouchers"),
				"controller omitting skip_integration must inherit defaults in %s", tc.name)
		})
	}
}

// Not parallel: t.Setenv is incompatible with a parallel test or parent.
func TestSkipIntegrationBindsFromEnvironment(t *testing.T) {
	t.Setenv("UP_UNIFI_DEFAULT_SKIP_INTEGRATION_0", "hotspot_vouchers")
	t.Setenv("UP_UNIFI_DEFAULT_SKIP_INTEGRATION_1", "acl_rules")
	t.Setenv("UP_UNIFI_CONTROLLER_0_URL", "https://udm")
	t.Setenv("UP_UNIFI_CONTROLLER_0_SKIP_INTEGRATION_0", "none")

	input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
	_, err := cnfg.UnmarshalENV(input, "UP")
	require.NoError(t, err)
	assert.Equal(t, []string{"hotspot_vouchers", "acl_rules"}, input.Default.SkipIntegration,
		"UP_UNIFI_DEFAULT_SKIP_INTEGRATION_* did not bind")
	require.Len(t, input.Controllers, 1)
	assert.Equal(t, []string{"none"}, input.Controllers[0].SkipIntegration,
		"UP_UNIFI_CONTROLLER_0_SKIP_INTEGRATION_0 did not bind")
}

// The shipped examples must keep every Integration/v1 collection enabled by default,
// so upgrading UnPoller never silently stops collecting existing metrics.
func TestShippedExamplesDoNotSkipIntegration(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		"up.conf.example", "up.json.example", "up.yaml.example",
		"remote_api_example.conf", "remote_api_example.json", "remote_api_example.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
			require.NoError(t, cnfgfile.Unmarshal(input, filepath.Join("..", "..", "examples", name)))
			assert.Empty(t, input.Default.SkipIntegration,
				"%s ships with skip_integration set on defaults", name)

			for i, c := range input.Controllers {
				assert.Empty(t, c.SkipIntegration,
					"%s controller %d ships with skip_integration set", name, i)
			}
		})
	}
}

func TestSkipIntegrationGetSitesError(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name             string
		status           int
		wantGlobal       bool
		wantInfoContains string
	}{
		{
			name:       "404 skips both per-site and global",
			status:     http.StatusNotFound,
			wantGlobal: false,
		},
		{
			name:             "403 skips per-site only and still collects global",
			status:           http.StatusForbidden,
			wantGlobal:       true,
			wantInfoContains: "skipping Integration/v1 per-site collection",
		},
		{
			name:             "500 skips per-site only and still collects global",
			status:           http.StatusInternalServerError,
			wantGlobal:       true,
			wantInfoContains: "skipping Integration/v1 per-site collection",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &integrationFake{sitesStatus: tc.status}
			srv := fake.start(t)
			logger := &captureLogger{}
			u := integrationInput(t, srv, logger, nil, nil)

			fake.reset()

			_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
			require.NoError(t, err)

			paths := fake.paths()
			assert.True(t, hasPathSuffix(paths, "/integration/v1/sites"))
			assert.False(t, hasPathSuffix(paths, "/hotspot/vouchers"), "per-site endpoints must be skipped")

			if tc.wantGlobal {
				assert.True(t, hasPathSuffix(paths, "/dpi/applications"))
				assert.True(t, hasPathSuffix(paths, "/dpi/categories"))
				assert.True(t, hasPathSuffix(paths, "/pending-devices"))
				assert.True(t, hasPathSuffix(paths, "/countries"))
				assert.Contains(t, logger.infoLines(), tc.wantInfoContains)
			} else {
				assert.False(t, hasPathSuffix(paths, "/dpi/applications"))
				assert.False(t, hasPathSuffix(paths, "/dpi/categories"))
				assert.False(t, hasPathSuffix(paths, "/pending-devices"))
				assert.False(t, hasPathSuffix(paths, "/countries"))
			}
		})
	}
}

func TestSkipIntegrationDynamicDefaultsAndClone(t *testing.T) {
	t.Parallel()

	staticFake := &integrationFake{}
	staticSrv := staticFake.start(t)
	dynFake := &integrationFake{vouchersForbidden: true}
	dynSrv := dynFake.start(t)

	disabled, enabled := false, true
	initLogger := &captureLogger{}
	u := &inputunifi.InputUnifi{Config: &inputunifi.Config{
		Dynamic: true,
		Default: inputunifi.Controller{
			SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
			SaveTraffic: &disabled, SaveSpeedTest: &disabled, SkipDeviceTags: &enabled,
			APIKey:          "dynamic-api-key",
			SkipIntegration: []string{"bogus_dynamic", inputunifi.IntegrationHotspotVouchers},
		},
		Controllers: []*inputunifi.Controller{{
			URL: staticSrv.URL, APIKey: "static-api-key",
			SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
			SaveTraffic: &disabled, SaveSpeedTest: &disabled, SkipDeviceTags: &enabled,
			SkipIntegration: []string{},
		}},
	}}
	require.NoError(t, u.Initialize(initLogger))
	require.NotNil(t, u.Controllers[0].Unifi)
	t.Cleanup(u.Controllers[0].Unifi.CloseIdleConnections)

	assert.Contains(t, initLogger.errors(), "unknown skip_integration")
	assert.Contains(t, initLogger.errors(), "bogus_dynamic")

	// DebugInput must also warn on dynamic defaults when static controllers exist.
	debugLogger := &captureLogger{}
	uDebug := &inputunifi.InputUnifi{
		Logger: debugLogger,
		Config: &inputunifi.Config{
			Dynamic: true,
			Default: inputunifi.Controller{
				SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
				SaveTraffic: &disabled, SaveSpeedTest: &disabled, SkipDeviceTags: &enabled,
				APIKey:          "dynamic-api-key",
				SkipIntegration: []string{"bogus_debug_dynamic"},
			},
			Controllers: []*inputunifi.Controller{{
				URL: staticSrv.URL, APIKey: "static-api-key",
				SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
				SaveTraffic: &disabled, SaveSpeedTest: &disabled, SkipDeviceTags: &enabled,
				SkipIntegration: []string{},
			}},
		},
	}

	ok, err := uDebug.DebugInput()
	require.NoError(t, err)
	assert.True(t, ok)

	if uDebug.Controllers[0].Unifi != nil {
		t.Cleanup(uDebug.Controllers[0].Unifi.CloseIdleConnections)
	}

	assert.Contains(t, debugLogger.errors(), "unknown skip_integration")
	assert.Contains(t, debugLogger.errors(), "bogus_debug_dynamic")

	// NewDynamicControllerForTest must clone SkipIntegration and set skipMask.
	created, dyn := inputunifi.NewDynamicControllerForTest(u, "https://dynamic-clone.example.com")
	require.True(t, created)
	require.NotNil(t, dyn)
	mask, set := inputunifi.ControllerSkipMaskForTest(dyn)
	assert.True(t, set)
	assert.NotZero(t, mask)

	// Mutating Default.SkipIntegration must not affect already-created dynamic controllers.
	_, err = u.Metrics(&poller.Filter{Path: dynSrv.URL})
	require.NoError(t, err)
	assert.False(t, hasPathSuffix(dynFake.paths(), "/hotspot/vouchers"))
	assert.NotContains(t, initLogger.errors(), "403")

	u.Default.SkipIntegration[1] = inputunifi.IntegrationACLRules
	assert.Equal(t, inputunifi.IntegrationHotspotVouchers, dyn.SkipIntegration[1])

	dynFake.reset()

	_, err = u.Metrics(&poller.Filter{Path: dynSrv.URL})
	require.NoError(t, err)
	assert.False(t, hasPathSuffix(dynFake.paths(), "/hotspot/vouchers"))
}

func TestSkipIntegrationFormatControllersIsolation(t *testing.T) {
	t.Parallel()

	cfg := &inputunifi.Config{
		RemoteAPIKey: "top-secret-remote-key",
		Default: inputunifi.Controller{
			Pass:            "default-pass",
			APIKey:          "default-api-key",
			ProtectAPIKey:   "default-protect-key",
			SkipIntegration: []string{inputunifi.IntegrationHotspotVouchers},
		},
		Controllers: []*inputunifi.Controller{
			{
				URL:             "https://nil-skip.example.com",
				Pass:            "ctrl-pass",
				SkipIntegration: nil,
			},
			{
				URL:             "https://empty-skip.example.com",
				APIKey:          "ctrl-api-key",
				SkipIntegration: []string{},
			},
			{
				URL:             "https://populated-skip.example.com",
				ProtectAPIKey:   "ctrl-protect-key",
				SkipIntegration: []string{inputunifi.IntegrationACLRules},
			},
		},
	}

	formatted := inputunifi.FormatConfigForTest(cfg)
	assert.Empty(t, formatted.RemoteAPIKey)
	assert.Equal(t, "true", formatted.Default.Pass)
	assert.Equal(t, "true", formatted.Default.APIKey)
	assert.Equal(t, "true", formatted.Default.ProtectAPIKey)

	require.Len(t, formatted.Controllers, 3)
	assert.Equal(t, "true", formatted.Controllers[0].Pass)
	assert.Equal(t, "false", formatted.Controllers[0].APIKey)
	assert.Nil(t, formatted.Controllers[0].SkipIntegration)

	assert.Equal(t, "true", formatted.Controllers[1].APIKey)
	assert.NotNil(t, formatted.Controllers[1].SkipIntegration)
	assert.Empty(t, formatted.Controllers[1].SkipIntegration)

	assert.Equal(t, "true", formatted.Controllers[2].ProtectAPIKey)
	assert.Equal(t, []string{inputunifi.IntegrationACLRules}, formatted.Controllers[2].SkipIntegration)

	// Mutating formatted slices must not mutate source config slices.
	formatted.Default.SkipIntegration[0] = inputunifi.IntegrationCountries
	formatted.Controllers[2].SkipIntegration[0] = inputunifi.IntegrationCountries

	assert.Equal(t, []string{inputunifi.IntegrationHotspotVouchers}, cfg.Default.SkipIntegration)
	assert.Equal(t, []string{inputunifi.IntegrationACLRules}, cfg.Controllers[2].SkipIntegration)

	direct := inputunifi.FormatControllersForTest(cfg.Controllers)
	require.Len(t, direct, 3)
	direct[2].SkipIntegration[0] = inputunifi.IntegrationLAGs
	assert.Equal(t, []string{inputunifi.IntegrationACLRules}, cfg.Controllers[2].SkipIntegration)
}

func TestSkipIntegrationConcurrentMetricsRace(t *testing.T) {
	t.Parallel()

	fake := &integrationFake{vouchersForbidden: true}
	srv := fake.start(t)
	logger := &captureLogger{}
	u := integrationInput(t, srv, logger, nil, []string{
		inputunifi.IntegrationHotspotVouchers,
		inputunifi.IntegrationDPIApplications,
	})

	const workers = 8

	var wg sync.WaitGroup

	for range workers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for range 3 {
				_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
				assert.NoError(t, err)
			}
		}()
	}

	wg.Wait()

	paths := fake.paths()
	assert.False(t, hasPathSuffix(paths, "/hotspot/vouchers"))
	assert.False(t, hasPathSuffix(paths, "/dpi/applications"))
	assert.True(t, hasPathSuffix(paths, "/acl-rules"))

	// Also exercise uninitialized fallback concurrently under -race.
	uninit := &inputunifi.Controller{
		SkipIntegration: []string{inputunifi.IntegrationHotspotVouchers, inputunifi.IntegrationCountries},
	}

	for range workers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for range 10 {
				assert.True(t, inputunifi.CheckSkipMaskForTest(uninit))
			}
		}()
	}

	wg.Wait()

	_, set := inputunifi.ControllerSkipMaskForTest(uninit)
	assert.False(t, set, "read-only fallback must never mutate Controller")
}

func TestSkipIntegrationTokenPrecedenceAndEdgeCases(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name           string
		defaults       []string
		controller     []string
		wantAllSkipped bool
		wantSitesCall  bool
		wantVouchers   bool
		wantWarnSubstr string
	}{
		{
			name:           "all then none keeps all skipped",
			controller:     []string{inputunifi.IntegrationSkipAll, inputunifi.IntegrationSkipNone},
			wantAllSkipped: true,
		},
		{
			name:           "none then all keeps all skipped",
			controller:     []string{inputunifi.IntegrationSkipNone, inputunifi.IntegrationSkipAll},
			wantAllSkipped: true,
		},
		{
			name:           "comma combined all and none keeps all skipped",
			controller:     []string{"all,none"},
			wantAllSkipped: true,
		},
		{
			name:          "controller none overrides defaults all",
			defaults:      []string{inputunifi.IntegrationSkipAll},
			controller:    []string{inputunifi.IntegrationSkipNone},
			wantSitesCall: true,
			wantVouchers:  true,
		},
		{
			name:           "none with unknown warns and collects",
			controller:     []string{inputunifi.IntegrationSkipNone, "sites"},
			wantSitesCall:  true,
			wantVouchers:   true,
			wantWarnSubstr: "sites",
		},
		{
			name:           "all with unknown warns and skips all",
			controller:     []string{inputunifi.IntegrationSkipAll, "sites"},
			wantAllSkipped: true,
			wantWarnSubstr: "sites",
		},
		{
			name:          "empty string overrides defaults without warning",
			defaults:      []string{inputunifi.IntegrationHotspotVouchers},
			controller:    []string{""},
			wantSitesCall: true,
			wantVouchers:  true,
		},
		{
			name:          "whitespace string overrides defaults without warning",
			defaults:      []string{inputunifi.IntegrationHotspotVouchers},
			controller:    []string{"  "},
			wantSitesCall: true,
			wantVouchers:  true,
		},
		{
			name:          "comma-only string overrides defaults without warning",
			defaults:      []string{inputunifi.IntegrationHotspotVouchers},
			controller:    []string{","},
			wantSitesCall: true,
			wantVouchers:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &integrationFake{}
			srv := fake.start(t)
			logger := &captureLogger{}
			u := integrationInput(t, srv, logger, tc.defaults, tc.controller)

			fake.reset()

			_, err := u.Metrics(&poller.Filter{Path: u.Controllers[0].URL})
			require.NoError(t, err)

			paths := fake.paths()

			if tc.wantAllSkipped {
				assert.Empty(t, paths)
			}

			if tc.wantSitesCall {
				assert.True(t, hasPathSuffix(paths, "/integration/v1/sites"))
			}

			if tc.wantVouchers {
				assert.True(t, hasPathSuffix(paths, "/hotspot/vouchers"))
			}

			if tc.wantWarnSubstr != "" {
				assert.Contains(t, logger.errors(), "unknown skip_integration")
				assert.Contains(t, logger.errors(), tc.wantWarnSubstr)
			} else {
				assert.NotContains(t, logger.errors(), "unknown skip_integration")
			}
		})
	}

	t.Run("uninitialized controller fallback reads slice without mutating", func(t *testing.T) {
		t.Parallel()

		c := &inputunifi.Controller{SkipIntegration: []string{inputunifi.IntegrationHotspotVouchers}}
		assert.True(t, inputunifi.CheckSkipMaskForTest(c))

		_, set := inputunifi.ControllerSkipMaskForTest(c)
		assert.False(t, set)
	})

	t.Run("caps distinct unknown warnings at 16", func(t *testing.T) {
		t.Parallel()

		fake := &integrationFake{}
		srv := fake.start(t)
		logger := &captureLogger{}

		unknowns := make([]string, 0, 20)
		for i := 1; i <= 18; i++ {
			unknowns = append(unknowns, fmt.Sprintf("unknown_%02d", i))
		}

		// Add a duplicate to confirm deduplication happens before counting extra.
		unknowns = append(unknowns, "unknown_01")

		integrationInput(t, srv, logger, nil, unknowns)

		errs := logger.errors()
		assert.Contains(t, errs, "unknown_01")
		assert.Contains(t, errs, "unknown_16")
		assert.NotContains(t, errs, "unknown_17")
		assert.Contains(t, errs, "... (+2 more)")
	})
}

func TestSkipIntegrationSanitizesControlChars(t *testing.T) {
	t.Parallel()

	fake := &integrationFake{}
	srv := fake.start(t)
	logger := &captureLogger{}

	integrationInput(t, srv, logger, nil, []string{
		inputunifi.IntegrationHotspotVouchers,
		"evil\n[INFO] forged\r\x1b[31m\x7f",
	})

	errs := logger.errors()
	infos := logger.infoLines()

	assert.Contains(t, infos, "Skip Integration: hotspot_vouchers,")
	assert.NotContains(t, errs, "\n[info] forged")
	assert.NotContains(t, infos, "\n[INFO] forged")
	assert.Contains(t, errs, `\n[info] forged\r\x1b[31m\x7f`)
	assert.Contains(t, infos, `\n[INFO] forged\r\x1b[31m\x7f`)
}

var benchmarkSkipSink uint32

var benchmarkCheckSink bool

func BenchmarkParseSkipIntegrationMask(b *testing.B) {
	all17 := inputunifi.IntegrationCollections()

	for _, tc := range []struct {
		name    string
		entries []string
	}{
		{name: "empty", entries: nil},
		{name: "single", entries: []string{inputunifi.IntegrationHotspotVouchers}},
		{name: "mixed_case_comma", entries: []string{" HOTSPOT_VOUCHERS , acl_rules , none "}},
		{name: "all_17", entries: all17},
		{name: "unknown", entries: []string{"not_a_real_collection", "also_unknown"}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()

			var out uint32

			for b.Loop() {
				out = inputunifi.ParseSkipIntegrationMask(tc.entries)
			}

			benchmarkSkipSink = out
		})
	}
}

func BenchmarkSkipMaskChecks(b *testing.B) {
	cached := &inputunifi.Controller{
		SkipIntegration: []string{inputunifi.IntegrationHotspotVouchers, inputunifi.IntegrationCountries},
	}
	inputunifi.SyncSkipMaskForTest(cached)

	uninit := &inputunifi.Controller{
		SkipIntegration: []string{inputunifi.IntegrationHotspotVouchers, inputunifi.IntegrationCountries},
	}

	for _, tc := range []struct {
		name string
		ctrl *inputunifi.Controller
	}{
		{name: "cached", ctrl: cached},
		{name: "uninitialized_fallback", ctrl: uninit},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()

			var hit bool

			for b.Loop() {
				hit = inputunifi.CheckSkipMaskForTest(tc.ctrl)
			}

			benchmarkCheckSink = hit
		})
	}
}
