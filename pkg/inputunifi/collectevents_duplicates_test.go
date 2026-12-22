package inputunifi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
	"github.com/unpoller/unpoller/pkg/inputunifi"
)

// eventsController is a fake Network application that serves one alarm and one event for its
// only site, and an empty answer for everything else.
func eventsController(t *testing.T) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := `{"meta":{"rc":"ok"},"data":[]}`

		switch path := r.URL.Path; {
		case path == "/", path == unifi.APILoginPathNew:
		case path == "/proxy/network/status":
			body = `{"meta":{"server_version":"10.6.109"}}`
		case path == "/proxy/network/api/stat/sites":
			body = `{"data":[{"name":"default","desc":"Main"}]}`
		case strings.HasSuffix(path, "/stat/sysinfo"):
			body = `{"data":[{"hostname":"controller","version":"10.6.109","update_available":false}]}`
		case path == unifi.APIConsoleSystemPath:
			body = consoleBody
		case strings.HasSuffix(path, "/list/alarm"):
			body = `{"data":[{"_id":"alarm-1","key":"EVT_GW_WANTransition","msg":"WAN went down"}]}`
		case strings.HasSuffix(path, "/stat/event"):
			body = `{"data":[{"_id":"event-1","key":"EVT_WU_Connected","msg":"client connected"}]}`
		default:
			w.WriteHeader(http.StatusNotFound)
		}

		_, err := w.Write([]byte(body))
		assert.NoError(t, err)
	}))
	t.Cleanup(srv.Close)

	return srv
}

// Every collector is handed the entries gathered so far and returns them plus its own. The loop
// in collectControllerEvents must therefore replace its list with the result, not append the
// result to itself: doing so repeated every earlier entry once per later collector, so with
// save_alarms and save_events on, the one alarm and one event below were sent several times each.
func TestEventsAreNotDuplicated(t *testing.T) {
	t.Parallel()

	srv := eventsController(t)

	enabled, disabled := true, false
	u := &inputunifi.InputUnifi{Config: &inputunifi.Config{
		Controllers: []*inputunifi.Controller{{
			URL: srv.URL, User: "monitor", Pass: "test-password",
			SaveSites: &disabled, SaveDPI: &disabled, SaveRogue: &disabled,
			SaveTraffic: &disabled, SaveSpeedTest: &disabled,
			SaveAlarms: &enabled, SaveEvents: &enabled,
		}},
	}}
	require.NoError(t, u.Initialize(nil))
	require.NotNil(t, u.Controllers[0].Unifi)
	t.Cleanup(u.Controllers[0].Unifi.CloseIdleConnections)

	events, err := u.Events(nil)
	require.NoError(t, err)
	require.NotNil(t, events)

	var alarms, siteEvents int

	for _, l := range events.Logs {
		switch l.(type) {
		case *unifi.Alarm:
			alarms++
		case *unifi.Event:
			siteEvents++
		}
	}

	assert.Equal(t, 1, alarms, "the one alarm must be sent once")
	assert.Equal(t, 1, siteEvents, "the one event must be sent once")
	assert.Len(t, events.Logs, 2)
}
