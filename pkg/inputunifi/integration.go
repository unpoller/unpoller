package inputunifi

import (
	"fmt"
	"strconv"
	"strings"
)

// Integration/v1 collection names accepted by Controller.SkipIntegration.
const (
	// IntegrationSkipAll skips every Integration/v1 collection, including site lookup.
	IntegrationSkipAll = "all"
	// IntegrationSkipNone explicitly skips nothing, overriding any inherited defaults.
	IntegrationSkipNone = "none"

	// Per-site Integration/v1 collections.
	IntegrationDeviceStats          = "device_stats"
	IntegrationWifiBroadcasts       = "wifi_broadcasts"
	IntegrationFirewallZones        = "firewall_zones"
	IntegrationACLRules             = "acl_rules"
	IntegrationVPNServers           = "vpn_servers"
	IntegrationSiteToSiteTunnels    = "site_to_site_tunnels"
	IntegrationLAGs                 = "lags"
	IntegrationMCLAGDomains         = "mclag_domains"
	IntegrationSwitchStacks         = "switch_stacks"
	IntegrationDNSPolicies          = "dns_policies"
	IntegrationRADIUSProfiles       = "radius_profiles"
	IntegrationTrafficMatchingLists = "traffic_matching_lists"
	IntegrationHotspotVouchers      = "hotspot_vouchers"

	// Global Integration/v1 collections.
	IntegrationDPIApplications = "dpi_applications"
	IntegrationDPICategories   = "dpi_categories"
	IntegrationPendingDevices  = "pending_devices"
	IntegrationCountries       = "countries"
)

var (
	integrationPerSiteCollections = []string{
		IntegrationDeviceStats,
		IntegrationWifiBroadcasts,
		IntegrationFirewallZones,
		IntegrationACLRules,
		IntegrationVPNServers,
		IntegrationSiteToSiteTunnels,
		IntegrationLAGs,
		IntegrationMCLAGDomains,
		IntegrationSwitchStacks,
		IntegrationDNSPolicies,
		IntegrationRADIUSProfiles,
		IntegrationTrafficMatchingLists,
		IntegrationHotspotVouchers,
	}

	integrationGlobalCollections = []string{
		IntegrationDPIApplications,
		IntegrationDPICategories,
		IntegrationPendingDevices,
		IntegrationCountries,
	}
)

// IntegrationCollections returns every Integration/v1 collection name accepted by
// Controller.SkipIntegration (per-site collections first, then global collections).
func IntegrationCollections() []string {
	out := make([]string, 0, len(integrationPerSiteCollections)+len(integrationGlobalCollections))
	out = append(out, integrationPerSiteCollections...)
	out = append(out, integrationGlobalCollections...)

	return out
}

var validIntegrationValues = strings.Join(
	append(IntegrationCollections(), IntegrationSkipAll, IntegrationSkipNone),
	", ",
)

const maxUnknownSkipWarnings = 16

// integrationSkipMask is a compact bitmask covering all 17 Integration/v1 collections.
type integrationSkipMask uint32

const (
	skipDeviceStats integrationSkipMask = 1 << iota
	skipWifiBroadcasts
	skipFirewallZones
	skipACLRules
	skipVPNServers
	skipSiteToSiteTunnels
	skipLAGs
	skipMCLAGDomains
	skipSwitchStacks
	skipDNSPolicies
	skipRADIUSProfiles
	skipTrafficMatchingLists
	skipHotspotVouchers
	skipDPIApplications
	skipDPICategories
	skipPendingDevices
	skipCountries

	skipAllPerSiteMask = skipDeviceStats |
		skipWifiBroadcasts |
		skipFirewallZones |
		skipACLRules |
		skipVPNServers |
		skipSiteToSiteTunnels |
		skipLAGs |
		skipMCLAGDomains |
		skipSwitchStacks |
		skipDNSPolicies |
		skipRADIUSProfiles |
		skipTrafficMatchingLists |
		skipHotspotVouchers

	skipAllGlobalMask = skipDPIApplications |
		skipDPICategories |
		skipPendingDevices |
		skipCountries

	skipAllMask = skipAllPerSiteMask | skipAllGlobalMask
)

func (m integrationSkipMask) skip(bit integrationSkipMask) bool {
	return m&bit != 0
}

func (m integrationSkipMask) skipAllPerSite() bool {
	return m&skipAllPerSiteMask == skipAllPerSiteMask
}

func (m integrationSkipMask) skipAllGlobal() bool {
	return m&skipAllGlobalMask == skipAllGlobalMask
}

func (m integrationSkipMask) skipAll() bool {
	return m&skipAllMask == skipAllMask
}

// integrationBitForName maps a single trimmed collection token (case-insensitively)
// to its bitmask flag without allocating.
//
//nolint:cyclop
func integrationBitForName(name string) (integrationSkipMask, bool) {
	switch len(name) {
	case len(IntegrationLAGs):
		if strings.EqualFold(name, IntegrationLAGs) {
			return skipLAGs, true
		}
	case len(IntegrationACLRules):
		if strings.EqualFold(name, IntegrationACLRules) {
			return skipACLRules, true
		}

		if strings.EqualFold(name, IntegrationCountries) {
			return skipCountries, true
		}
	case len(IntegrationVPNServers):
		if strings.EqualFold(name, IntegrationVPNServers) {
			return skipVPNServers, true
		}
	case len(IntegrationDeviceStats):
		if strings.EqualFold(name, IntegrationDeviceStats) {
			return skipDeviceStats, true
		}

		if strings.EqualFold(name, IntegrationDNSPolicies) {
			return skipDNSPolicies, true
		}
	case len(IntegrationMCLAGDomains):
		if strings.EqualFold(name, IntegrationMCLAGDomains) {
			return skipMCLAGDomains, true
		}

		if strings.EqualFold(name, IntegrationSwitchStacks) {
			return skipSwitchStacks, true
		}
	case len(IntegrationFirewallZones):
		if strings.EqualFold(name, IntegrationFirewallZones) {
			return skipFirewallZones, true
		}

		if strings.EqualFold(name, IntegrationDPICategories) {
			return skipDPICategories, true
		}
	case len(IntegrationWifiBroadcasts):
		if strings.EqualFold(name, IntegrationWifiBroadcasts) {
			return skipWifiBroadcasts, true
		}

		if strings.EqualFold(name, IntegrationRADIUSProfiles) {
			return skipRADIUSProfiles, true
		}

		if strings.EqualFold(name, IntegrationPendingDevices) {
			return skipPendingDevices, true
		}
	case len(IntegrationHotspotVouchers):
		if strings.EqualFold(name, IntegrationHotspotVouchers) {
			return skipHotspotVouchers, true
		}

		if strings.EqualFold(name, IntegrationDPIApplications) {
			return skipDPIApplications, true
		}
	case len(IntegrationSiteToSiteTunnels):
		if strings.EqualFold(name, IntegrationSiteToSiteTunnels) {
			return skipSiteToSiteTunnels, true
		}
	case len(IntegrationTrafficMatchingLists):
		if strings.EqualFold(name, IntegrationTrafficMatchingLists) {
			return skipTrafficMatchingLists, true
		}
	}

	return 0, false
}

// parseSkipIntegrationMask parses configured skip_integration entries into a bitmask
// with zero heap allocations.
//
// "none" is intentionally treated as a valid no-op placeholder rather than resetting
// earlier bits: a controller setting skip_integration = ["none"] stays non-nil so
// setControllerDefaults does not inherit defaults (including ["all"]), while combining
// "all" and "none" in the same slice keeps parsing order-independent ("all" wins).
func parseSkipIntegrationMask(entries []string) integrationSkipMask {
	if len(entries) == 0 {
		return 0
	}

	var mask integrationSkipMask

	for _, entry := range entries {
		rest := entry

		for {
			part, after, found := strings.Cut(rest, ",")
			part = strings.TrimSpace(part)

			switch {
			case part == "" || strings.EqualFold(part, IntegrationSkipNone):
			case strings.EqualFold(part, IntegrationSkipAll):
				mask |= skipAllMask
			default:
				if bit, ok := integrationBitForName(part); ok {
					mask |= bit
				}
			}

			if !found {
				break
			}

			rest = after
		}
	}

	return mask
}

// unknownSkipIntegration returns unrecognized skip_integration names (lowercased,
// deduplicated in order of appearance, capped at maxUnknownSkipWarnings with a summary
// entry when exceeded).
func unknownSkipIntegration(entries []string) []string {
	if len(entries) == 0 {
		return nil
	}

	var (
		seen    map[string]struct{}
		unknown []string
		extra   int
	)

	for _, entry := range entries {
		rest := entry

		for {
			part, after, found := strings.Cut(rest, ",")
			part = strings.TrimSpace(part)

			if part != "" &&
				!strings.EqualFold(part, IntegrationSkipNone) &&
				!strings.EqualFold(part, IntegrationSkipAll) {
				if _, ok := integrationBitForName(part); !ok {
					name := strings.ToLower(part)

					if seen == nil {
						seen = make(map[string]struct{})
					}

					if _, dup := seen[name]; !dup {
						seen[name] = struct{}{}

						if len(unknown) < maxUnknownSkipWarnings {
							unknown = append(unknown, name)
						} else {
							extra++
						}
					}
				}
			}

			if !found {
				break
			}

			rest = after
		}
	}

	if extra > 0 {
		unknown = append(unknown, fmt.Sprintf("... (+%d more)", extra))
	}

	return unknown
}

// sanitizeLogValue returns s unchanged when printable, or quotes it via strconv.Quote
// if any ASCII control character (< 0x20 or 0x7f) is present to prevent log injection.
func sanitizeLogValue(s string) string {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return strconv.Quote(s)
		}
	}

	return s
}

// warnSkipIntegration reports unrecognized skip_integration entries at startup so
// a typo (such as "hotspot_voucher" instead of "hotspot_vouchers") does not silently
// leave the offending endpoint enabled.
func (u *InputUnifi) warnSkipIntegration(c *Controller) {
	if len(c.SkipIntegration) == 0 {
		return
	}

	unknown := unknownSkipIntegration(c.SkipIntegration)
	if len(unknown) == 0 {
		return
	}

	for i, val := range unknown {
		unknown[i] = sanitizeLogValue(val)
	}

	target := c.URL
	if target == "" {
		target = "default"
	}

	u.LogErrorf("Controller %s has unknown skip_integration value(s): %s (valid values: %s)",
		target, strings.Join(unknown, ", "), validIntegrationValues)
}
