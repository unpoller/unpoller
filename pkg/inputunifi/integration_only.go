package inputunifi

import (
	"fmt"

	"github.com/unpoller/unifi/v6"
)

// ErrIntegrationOnly is returned when something that needs the private Network API is asked
// of a controller that is limited to Integration/v1.
var ErrIntegrationOnly = fmt.Errorf("controller has integration_only set: the private Network API is not queried")

// listSites returns the controller's sites in the legacy shape the rest of the plugin
// filters and logs. An integration-only controller cannot call the private sites endpoint,
// so its sites come from Integration/v1 instead.
func (u *InputUnifi) listSites(c *Controller) ([]*unifi.Site, error) {
	if !*c.IntegrationOnly {
		return c.Unifi.GetSites()
	}

	integrationSites, err := c.Unifi.GetIntegrationSites()
	if err != nil {
		return nil, err
	}

	return legacySites(integrationSites), nil
}

// legacySites maps Integration/v1 sites onto the two legacy fields site filtering and
// logging read. InternalReference is the legacy short name ("default"); Name is what the
// legacy API calls the description ("Default").
func legacySites(integrationSites []*unifi.IntegrationSite) []*unifi.Site {
	sites := make([]*unifi.Site, 0, len(integrationSites))

	for _, is := range integrationSites {
		if is == nil {
			continue
		}

		sites = append(sites, &unifi.Site{Name: is.InternalReference, Desc: is.Name})
	}

	return sites
}

// pollIntegrationOnly collects what Integration/v1 serves and nothing else. It replaces
// getFilteredSites + pollNetwork for a controller whose API key is refused on the private
// Network API, such as a read-only UniFi Site Manager key used through api.ui.com.
//
// m.Sites is deliberately left empty: a site built from Integration/v1 carries a name and
// nothing more, and exporting it would publish zeros for every site health metric.
//
// Unlike collectIntegrationV1, a failure to list the sites is returned. There it is one
// optional addition to a poll that already succeeded; here it is the whole poll, and
// swallowing it would report a controller that answers nothing as up.
func (u *InputUnifi) pollIntegrationOnly(c *Controller, m *Metrics) error {
	skip := c.effectiveSkipMask()

	integrationSites, err := c.Unifi.GetIntegrationSites()
	if err != nil {
		return fmt.Errorf("unifi.GetIntegrationSites(%s): %w", c.URL, err)
	}

	u.LogDebugf("Found %d IntegrationSites", len(integrationSites))

	if !skip.skipAllPerSite() {
		pollAll := len(c.Sites) == 0 || StringInSlice("all", c.Sites)

		for _, is := range integrationSites {
			if is == nil || (!pollAll && !StringInSlice(is.InternalReference, c.Sites)) {
				continue
			}

			u.collectIntegrationV1Site(c, is, m, skip)
		}
	}

	if !skip.skipAllGlobal() {
		u.collectIntegrationV1Global(c, m, skip)
	}

	return nil
}

// warnIntegrationOnly reports an integration_only controller that cannot work as configured.
// None of these is fatal -- the controller is still polled -- but each is always a mistake,
// and silently collecting nothing is the failure mode hardest to diagnose from a log.
func (u *InputUnifi) warnIntegrationOnly(c *Controller) {
	if !*c.IntegrationOnly {
		return
	}

	target := c.URL
	if target == "" {
		target = "default"
	}

	if *c.DisableNetwork {
		u.LogErrorf("Controller %s sets both integration_only and disable_network: disable_network wins "+
			"and the Network Integration API is not polled", target)

		return
	}

	// A remote controller gets its key from remote_api_key during discovery.
	if c.APIKey == "" && !c.Remote {
		u.LogErrorf("Controller %s sets integration_only but no api_key: "+
			"the Network Integration API cannot be authenticated", target)
	}

	if c.effectiveSkipMask().skipAll() {
		u.LogErrorf("Controller %s sets integration_only and skips every Integration/v1 collection "+
			"with skip_integration: nothing will be collected from it", target)
	}
}
