package inputunifi_test

import (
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

const (
	readOnlyKey          = "read-only-key"
	integrationPrefix    = "/proxy/network/integration/"
	integrationSiteID    = "88f7af54-98f8-306a-a1c7-c9349722b1f6"
	integrationOtherSite = "11111111-2222-3333-4444-555555555555"
	integrationDeviceID  = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	integrationInfoJSON  = `{"applicationVersion":"10.1.85"}`
	integrationSitesJSON = `{"offset":0,"limit":200,"count":2,"totalCount":2,"data":[` +
		`{"id":"` + integrationSiteID + `","internalReference":"default","name":"Default"},` +
		`{"id":"` + integrationOtherSite + `","internalReference":"abc123","name":"Warehouse"}]}`
	integrationDevicesJSON = `{"offset":0,"limit":200,"count":1,"totalCount":1,"data":[{"id":"` + integrationDeviceID + `"}]}`
	integrationStatsJSON   = `{"uptimeSec":4242,"cpuUtilizationPct":7.5,"memoryUtilizationPct":41.2,` +
		`"uplink":{"txRateBps":345320,"rxRateBps":71248},"interfaces":{}}`
	emptyPageJSON = `{"offset":0,"limit":200,"count":0,"totalCount":0,"data":[]}`
	// What the UniFi cloud connector (api.ui.com) answers a read-only Site Manager key on
	// every Network path outside /proxy/network/integration/.
	privateAPIForbiddenJSON = `{"code":"forbidden","httpStatusCode":403,"message":"insufficient permissions: ` +
		`a read grant reaches each application's public integration API (/proxy/{app}/integration/) only; ` +
		`private application APIs need full access"}`
)

// readOnlyConsole is a fake console reached with a key that is granted the public
// Integration/v1 API only. Integration paths answer; every other path is refused with the
// connector's 403, /proxy/network/status included -- which is what breaks NewUnifi.
type readOnlyConsole struct {
	mu        sync.Mutex
	requested []string
	sitesDown bool
}

func (s *readOnlyConsole) start(t *testing.T) *httptest.Server {
	t.Helper()

	devices := "/proxy/network/integration/v1/sites/" + integrationSiteID + "/devices"
	stats := devices + "/" + integrationDeviceID + "/statistics/latest"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requested = append(s.requested, r.URL.Path)
		sitesDown := s.sitesDown
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Header.Get("X-API-Key") != readOnlyKey:
			w.WriteHeader(http.StatusUnauthorized)
		case !strings.HasPrefix(r.URL.Path, integrationPrefix):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(privateAPIForbiddenJSON))
		case r.URL.Path == unifi.APIIntegrationInfoPath:
			_, _ = w.Write([]byte(integrationInfoJSON))
		case r.URL.Path == unifi.APIIntegrationSitesPath && sitesDown:
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == unifi.APIIntegrationSitesPath:
			_, _ = w.Write([]byte(integrationSitesJSON))
		case r.URL.Path == devices:
			_, _ = w.Write([]byte(integrationDevicesJSON))
		case r.URL.Path == stats:
			_, _ = w.Write([]byte(integrationStatsJSON))
		default:
			_, _ = w.Write([]byte(emptyPageJSON))
		}
	}))
	t.Cleanup(srv.Close)

	return srv
}

func (s *readOnlyConsole) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.requested...)
}

// privatePaths returns every requested path outside the public Integration API.
func (s *readOnlyConsole) privatePaths() []string {
	var private []string

	for _, p := range s.paths() {
		if !strings.HasPrefix(p, integrationPrefix) {
			private = append(private, p)
		}
	}

	return private
}

func (s *readOnlyConsole) failSites() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sitesDown = true
}

// newIntegrationOnlyInput builds an input with a single integration-only controller.
// Options are applied before defaults are filled in, so a test can flip any flag it needs.
func newIntegrationOnlyInput(url string, opts ...func(*inputunifi.Controller)) *inputunifi.InputUnifi {
	enabled := true
	c := &inputunifi.Controller{
		URL:             url,
		APIKey:          readOnlyKey,
		IntegrationOnly: &enabled,
	}

	for _, opt := range opts {
		opt(c)
	}

	return &inputunifi.InputUnifi{Config: &inputunifi.Config{Controllers: []*inputunifi.Controller{c}}}
}

// A read-only key is refused on /proxy/network/status, so NewUnifi cannot build a client for
// it. With integration_only the controller comes up, and its sites come from Integration/v1.
func TestIntegrationOnlyControllerInitializes(t *testing.T) {
	t.Parallel()

	fake := &readOnlyConsole{}
	srv := fake.start(t)

	logger := &captureLogger{}
	u := newIntegrationOnlyInput(srv.URL)
	require.NoError(t, u.Initialize(logger))

	require.Len(t, u.Controllers, 1)
	c := u.Controllers[0]

	a := assert.New(t)
	require.NotNil(t, c.Unifi, "controller client is nil, so initialization failed")
	a.Equal("10.1.85", c.Unifi.ServerVersion)
	a.Empty(fake.privatePaths(), "an integration-only controller must never request the private Network API")
	a.Empty(logger.errors())
	a.Contains(logger.infoLines(), "Found 2 site(s)")
	a.Contains(logger.infoLines(), "default (Default), abc123 (Warehouse)")
	a.Contains(logger.infoLines(), "Integration API only")
}

// The control case: the same console without integration_only still fails, so this test pins
// that the flag -- not some unrelated change -- is what makes the difference.
func TestIntegrationOnlyControllerFailsWithoutFlag(t *testing.T) {
	t.Parallel()

	srv := (&readOnlyConsole{}).start(t)

	disabled := false
	u := newIntegrationOnlyInput(srv.URL, func(c *inputunifi.Controller) { c.IntegrationOnly = &disabled })
	require.NoError(t, u.Initialize(nil))

	assert.Nil(t, u.Controllers[0].Unifi, "NewUnifi should not survive a key refused on the private Network API")
}

func TestIntegrationOnlyControllerCollectsMetrics(t *testing.T) {
	t.Parallel()

	fake := &readOnlyConsole{}
	srv := fake.start(t)

	u := newIntegrationOnlyInput(srv.URL, func(c *inputunifi.Controller) { c.Sites = []string{"default"} })
	require.NoError(t, u.Initialize(nil))

	m, err := u.Metrics(nil)
	require.NoError(t, err)
	require.NotNil(t, m)
	require.Len(t, m.IntegrationDevStats, 1)

	ds, ok := m.IntegrationDevStats[0].(*unifi.IntegrationDeviceStats)
	require.True(t, ok, "outputs type-assert to *unifi.IntegrationDeviceStats, so nothing else may be appended")

	a := assert.New(t)
	a.Equal(integrationDeviceID, ds.DeviceID)
	a.InDelta(4242, ds.UptimeSec.Val, 0)

	// Nothing from the private API is collected, and nothing from it is requested.
	a.Empty(m.Devices)
	a.Empty(m.Clients)
	a.Empty(m.Sites)
	a.Empty(fake.privatePaths())

	// The site filter applies: the second site is never polled.
	for _, p := range fake.paths() {
		a.NotContains(p, integrationOtherSite)
	}

	require.Len(t, m.ControllerStatuses, 1)
	a.True(m.ControllerStatuses[0].Up)
}

// In the normal pass a failure to list the Integration/v1 sites is logged and skipped,
// because the poll has already succeeded on the private API. Here it is the whole poll: a
// controller that cannot list its sites must be reported as failed, not as up with no data.
func TestIntegrationOnlyControllerReportsSiteListFailure(t *testing.T) {
	t.Parallel()

	fake := &readOnlyConsole{}
	srv := fake.start(t)

	u := newIntegrationOnlyInput(srv.URL)
	require.NoError(t, u.Initialize(nil))

	fake.failSites()

	_, err := u.Metrics(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GetIntegrationSites")
}

// Integration/v1 serves no events, and every event collector reads the private API or needs
// a session, so an integration-only controller yields none rather than a 403 per collector.
func TestIntegrationOnlyControllerHasNoEvents(t *testing.T) {
	t.Parallel()

	fake := &readOnlyConsole{}
	srv := fake.start(t)

	enabled := true
	u := newIntegrationOnlyInput(srv.URL, func(c *inputunifi.Controller) {
		c.SaveEvents = &enabled
		c.SaveAlarms = &enabled
		c.SaveIDs = &enabled
	})
	require.NoError(t, u.Initialize(nil))

	events, err := u.Events(nil)
	require.NoError(t, err)
	require.NotNil(t, events)
	assert.Empty(t, events.Logs)
	assert.Empty(t, fake.privatePaths())
}

func TestIntegrationOnlyRawMetrics(t *testing.T) {
	t.Parallel()

	fake := &readOnlyConsole{}
	srv := fake.start(t)

	u := newIntegrationOnlyInput(srv.URL)
	require.NoError(t, u.Initialize(nil))

	_, err := u.RawMetrics(&poller.Filter{Kind: "devices"})
	require.ErrorIs(t, err, inputunifi.ErrIntegrationOnly)

	body, err := u.RawMetrics(&poller.Filter{Kind: "other", Path: unifi.APIIntegrationInfoPath})
	require.NoError(t, err)
	assert.JSONEq(t, integrationInfoJSON, string(body))
	assert.Empty(t, fake.privatePaths())
}

func TestIntegrationOnlyWarnings(t *testing.T) {
	t.Parallel()

	enabled := true

	for _, tc := range []struct {
		name string
		opt  func(*inputunifi.Controller)
		want string
	}{
		{"no api key", func(c *inputunifi.Controller) { c.APIKey = "" }, "integration_only but no api_key"},
		{
			"with disable_network",
			func(c *inputunifi.Controller) { c.DisableNetwork = &enabled },
			"both integration_only and disable_network",
		},
		{
			"everything skipped",
			func(c *inputunifi.Controller) { c.SkipIntegration = []string{"all"} },
			"nothing will be collected",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			srv := (&readOnlyConsole{}).start(t)

			logger := &captureLogger{}
			u := newIntegrationOnlyInput(srv.URL, tc.opt)
			require.NoError(t, u.Initialize(logger))

			assert.Contains(t, logger.errors(), tc.want)
		})
	}
}

// integration_only has to survive four independent binding paths -- toml, json, yaml and the
// UP_ environment -- each driven by its own struct tag. A typo in any one tag leaves the
// option silently inert for users of that format.
func TestIntegrationOnlyBindsInEveryConfigFormat(t *testing.T) {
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
		{"toml", "up.conf", "[[unifi.controller]]\n  url = \"https://unifi\"\n  integration_only = true\n"},
		{"json", "up.json", `{"unifi":{"controllers":[{"url":"https://unifi","integration_only":true}]}}`},
		{"yaml", "up.yaml", "unifi:\n  controllers:\n    - url: \"https://unifi\"\n      integration_only: true\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
			require.NoError(t, cnfgfile.Unmarshal(input, write(t, tc.file, tc.body)))
			require.Len(t, input.Controllers, 1)
			require.NotNil(t, input.Controllers[0].IntegrationOnly, "integration_only did not bind from %s", tc.name)
			assert.True(t, *input.Controllers[0].IntegrationOnly)
		})
	}
}

// Not parallel: t.Setenv is incompatible with a parallel test or parent.
//
// Remote mode has no [[unifi.controller]] to set the option on: discovered consoles inherit
// it from [unifi.defaults], so the defaults variable is the one that matters there.
func TestIntegrationOnlyBindsFromEnvironment(t *testing.T) {
	t.Setenv("UP_UNIFI_DEFAULT_INTEGRATION_ONLY", "true")
	t.Setenv("UP_UNIFI_CONTROLLER_0_URL", "https://unifi")
	t.Setenv("UP_UNIFI_CONTROLLER_0_INTEGRATION_ONLY", "true")

	input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
	_, err := cnfg.UnmarshalENV(input, "UP")
	require.NoError(t, err)

	require.NotNil(t, input.Default.IntegrationOnly, "UP_UNIFI_DEFAULT_INTEGRATION_ONLY did not bind")
	assert.True(t, *input.Default.IntegrationOnly)

	require.Len(t, input.Controllers, 1)
	require.NotNil(t, input.Controllers[0].IntegrationOnly, "UP_UNIFI_CONTROLLER_0_INTEGRATION_ONLY did not bind")
	assert.True(t, *input.Controllers[0].IntegrationOnly)
}

// The shipped examples must keep the private API enabled, so upgrading unpoller never
// silently stops collecting most of a working controller's data.
func TestShippedExamplesAreNotIntegrationOnly(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"up.conf.example", "up.json.example", "up.yaml.example"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			input := &inputunifi.InputUnifi{Config: &inputunifi.Config{}}
			require.NoError(t, cnfgfile.Unmarshal(input, filepath.Join("..", "..", "examples", name)))

			for i, c := range input.Controllers {
				if c.IntegrationOnly != nil {
					assert.False(t, *c.IntegrationOnly, "%s controller %d ships with integration_only set", name, i)
				}
			}
		})
	}
}
