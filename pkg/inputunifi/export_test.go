package inputunifi

// ParseSkipIntegrationMask exposes parseSkipIntegrationMask for unit tests and benchmarks.
func ParseSkipIntegrationMask(entries []string) uint32 {
	return uint32(parseSkipIntegrationMask(entries))
}

// SyncSkipMaskForTest precomputes the controller skip bitmask for benchmark and unit tests.
func SyncSkipMaskForTest(c *Controller) {
	c.syncSkipMask()
}

// ControllerSkipMaskForTest returns the controller's cached skip bitmask and whether it was set.
func ControllerSkipMaskForTest(c *Controller) (uint32, bool) {
	return uint32(c.skipMask), c.skipMaskSet
}

// CheckSkipMaskForTest exercises effectiveSkipMask, skipAllPerSite, skipAllGlobal, and all 17
// collection skip checks for zero-allocation benchmarks and fallback verification.
func CheckSkipMaskForTest(c *Controller) bool {
	mask := c.effectiveSkipMask()
	hit := mask.skipAllPerSite() || mask.skipAllGlobal()

	return hit ||
		mask.skip(skipDeviceStats) ||
		mask.skip(skipWifiBroadcasts) ||
		mask.skip(skipFirewallZones) ||
		mask.skip(skipACLRules) ||
		mask.skip(skipVPNServers) ||
		mask.skip(skipSiteToSiteTunnels) ||
		mask.skip(skipLAGs) ||
		mask.skip(skipMCLAGDomains) ||
		mask.skip(skipSwitchStacks) ||
		mask.skip(skipDNSPolicies) ||
		mask.skip(skipRADIUSProfiles) ||
		mask.skip(skipTrafficMatchingLists) ||
		mask.skip(skipHotspotVouchers) ||
		mask.skip(skipDPIApplications) ||
		mask.skip(skipDPICategories) ||
		mask.skip(skipPendingDevices) ||
		mask.skip(skipCountries)
}

// FormatConfigForTest exposes formatConfig for webserver redaction and slice-isolation tests.
func FormatConfigForTest(cfg *Config) *Config {
	return formatConfig(cfg)
}

// FormatControllersForTest exposes formatControllers for slice-isolation tests.
func FormatControllersForTest(controllers []*Controller) []*Controller {
	return formatControllers(controllers)
}

// NewDynamicControllerForTest exposes newDynamicCntrlr for dynamic clone and mask tests.
func NewDynamicControllerForTest(u *InputUnifi, url string) (bool, *Controller) {
	return u.newDynamicCntrlr(url)
}
