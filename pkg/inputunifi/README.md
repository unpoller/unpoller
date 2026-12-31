# inputunifi

## UnPoller Input Plugin

Polls UniFi controllers and hands their metrics and events to every configured output.
All configuration lives under `[unifi]` — see the commented `[[unifi.controller]]` block in
[`examples/up.conf.example`](../../examples/up.conf.example) for every available option.

## UniFi OS updates

For local controllers using username/password authentication with Network enabled,
UnPoller also reads the console's `/api/system` endpoint once per poll, regardless
of the number of sites. This supplies UniFi OS firmware information separately from
the Network controller and device update flags. Console names respect `hash_pii`
and `drop_pii`.

This endpoint is a private UniFi OS API. Older controllers, restricted accounts,
and firmware versions may not expose it. Failures are logged at debug level and
do not stop other metrics from being collected. API-key authentication, remote
controllers, and Protect-only configurations are not polled for this data.
Application versions and update offers come from `apps.controllers[]` in the same response.

See the [Prometheus console metrics](../promunifi/README.md#unifi-os-updates).

## Protect-only consoles (UNVR)

A **UNVR** or **UNVR Pro** runs UniFi Protect with *no Network application installed*.
UnPoller's normal startup probes the Network API to read the controller version, which on
these appliances returns the UniFi OS SPA HTML rather than JSON:

```
[ERROR] Controller 3 of 3 Auth or Connection Error, retrying: unifi controller:
        unable to get server version: invalid character '<' looking for beginning of value
```

Set `disable_network = true` on that controller. UnPoller then skips the Network API
entirely and collects only UniFi Protect:

```toml
[[unifi.controller]]
  url                  = "https://unvr.example.com"
  # Optional: a local read-only account. Only needed for save_protect_logs, which uses the
  # legacy Protect endpoints and authenticates with a session cookie.
  user                 = "unpoller"
  pass                 = "unpoller"
  # Required. Mint this in Protect under Settings -> Control Plane -> Integrations.
  protect_api_key      = "unifiprotectapikey"

  disable_network      = true
  save_protect_devices = true
  save_protect_logs    = false
  verify_ssl           = false
```

As an environment variable this is `UP_UNIFI_CONTROLLER_0_DISABLE_NETWORK=true`.

### What is and isn't collected

| | With `disable_network = true` |
| --- | --- |
| Protect devices — cameras, sensors, lights, bridges, link stations, NVR | ✅ `save_protect_devices` |
| Protect event logs | ✅ `save_protect_logs` |
| Sites, clients, devices, DPI, traffic, rogue APs, speed tests | ❌ never polled |
| Events, syslog, alarms, anomalies, IDs | ❌ never polled |

The Network-only `save_*` options are ignored rather than honoured, so leaving them at their
defaults is fine. UnPoller logs an error at startup if `disable_network` is set with neither
`save_protect_devices` nor `save_protect_logs` — that combination collects nothing at all.

A console that runs *both* applications (a UDM, UCG, or a UniFi OS Server with Protect
installed) should leave `disable_network` at its default of `false` and simply set
`save_protect_devices = true`. This flag is only for consoles with no Network application.

On such a console `protect_api_key` is optional. Without a key, UnPoller reads Protect
devices with the `user`/`pass` session. Only the Owner can create a Protect API key, and the
key has the Owner's full rights. A local account with a custom role can be limited to
"View Only", or to selected Protect devices. UnPoller then sees only those devices.

Mixing is fine: a Protect-only console is configured as one more `[[unifi.controller]]`
alongside your normal ones.

See [unpoller/unpoller#1066](https://github.com/unpoller/unpoller/issues/1066).

## Integration-only API keys (read-only Site Manager keys)

Some API keys are only granted the Network application's public Integration/v1 API. The
common case is a **read-only UniFi Site Manager key** used in remote mode: the cloud
connector (`api.ui.com`) answers it on `/proxy/network/integration/` and refuses every
other Network path, including the `/proxy/network/status` probe UnPoller starts with:

```
[ERROR] Controller 1 of 18 Auth or Connection Error, retrying: unifi controller: (user: ):
        https://api.ui.com/v1/connector/consoles/<id>/proxy/network/status
        (status: 403 Forbidden): authentication failed
```

The body of that 403 says why: `insufficient permissions: a read grant reaches each
application's public integration API (/proxy/{app}/integration/) only; private application
APIs need full access`. Discovery still works, so the consoles are listed and then every
one of them fails.

Set `integration_only = true` to poll such a controller through Integration/v1 alone
(Network 9.3.43+). In remote mode set it under `[unifi.defaults]`, which discovered
consoles inherit:

```toml
[unifi]
  remote         = true
  remote_api_key = "read-only-site-manager-key"

[unifi.defaults]
  integration_only = true
```

As environment variables this is `UP_UNIFI_DEFAULT_INTEGRATION_ONLY=true`, or
`UP_UNIFI_CONTROLLER_0_INTEGRATION_ONLY=true` for one controller.

| | With `integration_only = true` |
|---|---|
| Authentication | `api_key` only; validated against `/proxy/network/integration/v1/info` |
| Site list and the `sites` filter | ✅ from Integration/v1 |
| Device statistics (`integration_device_*`: CPU, memory, load, uptime, uplink rate, radio retries) | ✅ |
| Other Integration/v1 collections (Wi-Fi broadcasts, firewall zones, VPN, …) | ✅ unless named in `skip_integration` |
| Protect devices (`save_protect_devices`) | ✅ unchanged |
| Clients, devices, switch ports, site health, DPI, speed tests, DHCP, topology | ❌ never polled |
| Events, syslog, alarms, anomalies, IDs | ❌ never polled |

This is much less data than a normal poll: everything in the last two rows comes from the
private API, which the key cannot read. The Network-only `save_*` options are ignored. Use
it when a key that cannot change anything on the console matters more than the full metric
set; a key or account with full access should leave it at `false`.

UnPoller logs an error at startup if `integration_only` is set without an `api_key`,
together with `disable_network` (which wins), or with every collection skipped.

## Integration/v1 API opt-out

When `api_key` is configured, UnPoller queries the UniFi Network Integration/v1 API
(Network 9.3.43+) in addition to legacy endpoints. Some view-only API keys do not have
permission for every Integration/v1 resource (for example, hosted consoles returning
`403 Forbidden` on `/hotspot/vouchers`, logging an error on every poll).

Use `skip_integration` under `[unifi.defaults]` or on an individual `[[unifi.controller]]`
to skip specific Integration/v1 collections completely so their endpoints are never
requested:

```toml
[unifi.defaults]
  skip_integration = ["hotspot_vouchers"]

[[unifi.controller]]
  url              = "https://controller-with-full-key.example.com"
  api_key          = "full-admin-api-key"
  # Explicit empty list (or ["none"]) overrides [unifi.defaults] to collect everything.
  skip_integration = []
```

Environment variables use the indexed `UP_UNIFI_DEFAULT_SKIP_INTEGRATION_<n>` and
`UP_UNIFI_CONTROLLER_<idx>_SKIP_INTEGRATION_<n>` names (comma-separated values in a
single variable are also accepted):

```bash
UP_UNIFI_DEFAULT_SKIP_INTEGRATION_0=hotspot_vouchers
UP_UNIFI_DEFAULT_SKIP_INTEGRATION_1=acl_rules
# Override defaults on controller 0 to collect every Integration/v1 endpoint:
UP_UNIFI_CONTROLLER_0_SKIP_INTEGRATION_0=none
```

### Valid `skip_integration` values

Names are matched case-insensitively. Unknown values log an error at startup without
stopping collection. `"none"` acts as an override placeholder so a controller's
`["none"]` overrides `[unifi.defaults]`; if `"all"` and `"none"` are combined in the
same list, `"all"` wins.

| Scope | Value | Integration/v1 collection skipped |
| --- | --- | --- |
| Special | `all` | Every Integration/v1 call (including site discovery) |
| Special | `none` | Skip nothing (explicit override for defaults) |
| Per-site | `device_stats` | Integration device statistics |
| Per-site | `wifi_broadcasts` | WiFi SSID broadcasts |
| Per-site | `firewall_zones` | Firewall zones |
| Per-site | `acl_rules` | ACL rules |
| Per-site | `vpn_servers` | VPN servers |
| Per-site | `site_to_site_tunnels` | Site-to-site VPN tunnels |
| Per-site | `lags` | Link aggregation groups |
| Per-site | `mclag_domains` | Multi-chassis LAG domains |
| Per-site | `switch_stacks` | Switch stacks |
| Per-site | `dns_policies` | DNS policies |
| Per-site | `radius_profiles` | RADIUS profiles |
| Per-site | `traffic_matching_lists` | Traffic matching lists |
| Per-site | `hotspot_vouchers` | Hotspot vouchers |
| Global | `dpi_applications` | DPI application catalog |
| Global | `dpi_categories` | DPI category catalog |
| Global | `pending_devices` | Devices pending adoption |
| Global | `countries` | Country geo-filter catalog |

If every per-site collection is skipped, UnPoller also skips the Integration/v1 site
lookup request.

See [unpoller/unpoller#1129](https://github.com/unpoller/unpoller/issues/1129).
