//nolint:testpackage // white-box: exercises the unexported descriptors and export path.
package promunifi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unifi/v6"
)

// TestExportSiteDropsUnderBothNames keeps dashboards built on the misspelled
// name working while the correct one is adopted.
func TestExportSiteDropsUnderBothNames(t *testing.T) {
	t.Parallel()

	// Site.Health is a slice of an anonymous struct, so it can't be built as a literal.
	site := &unifi.Site{SiteName: "default", SourceName: "https://udm.example"}
	require.NoError(t, json.Unmarshal([]byte(`{"health":[{"subsystem":"www","drops":3}]}`), site))

	r := &fakeReport{}
	u := &promUnifi{Site: descSite("unpoller_site_")}
	u.exportSite(r, site)

	drops := map[string]any{}

	for _, m := range r.sent {
		if name := m.Desc.String(); strings.Contains(name, "drops_total") {
			drops[name] = m.Value
		}
	}

	a := assert.New(t)
	a.Len(drops, 2)

	for name, v := range drops {
		a.Equal(site.Health[0].Drops, v, name)
	}

	a.Contains(u.Site.Drops.String(), `"unpoller_site_internet_drops_total"`)
	a.Contains(u.Site.DropsMisspelled.String(), `"unpoller_site_intenet_drops_total"`)
}
