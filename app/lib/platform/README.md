# NEVERDARK VPN channel contract (proposal, not native implementation)

No channel is invoked by this prototype. `MockVpnEngine` emits in-process
events only. No socket, VPN tunnel, protocol, country list, remote endpoint,
backend, analytics, account service or payment service exists.

## Future method channel: `neverdark/vpn`

| Method | Arguments | Result |
| --- | --- | --- |
| `prepare` | none | `{granted: bool}` |
| `connect` | `{ghostSplit: bool, useBothNetworks: bool}` | `void` |
| `disconnect` | none | `void` |
| `getState` | none | connection event below |

Future event channel name: `neverdark/vpn/events`.

Event schema:

```json
{"state":"idle","route":"standard","path":"both"}
```

State values: `idle`, `connecting`, `connected`, `whitelistRoute`,
`whitelistNoRoute`, `cutOff`, `failed`, `wifiSignIn`, `wifiNoInternet`,
`noNetwork`. Route: `standard`, `stealth`, `whitelist`. Path: `wifi`,
`mobile`, `both`. Optional error: `{code:"E-NET-02"}`.

The event must not include account keys, IP addresses, sites or browsing data.
`whitelistNoRoute`, `cutOff`, `failed` and `noNetwork` must never be presented
as connected. The mock reaches a terminal scenario within two seconds.
Disconnect invalidates a pending connection completion.

## Consent work not implemented

Android future `prepare`: invoke `VpnService.prepare(activity)` and request
consent if its returned intent is non-null. Resolve denial as `granted:false`;
never start a service or tunnel. iOS must present an explainer only in this
prototype; do not create a Network Extension or install a VPN configuration.

## Disguise work not implemented

Android needs launcher `activity-alias` entries and component-enable switching
for four icon/name pairs. iOS needs alternate icon asset sets and
`CFBundleAlternateIcons`, switched via `setAlternateIconName`; its name stays
unchanged. The current mock only persists the selection. No icons are bundled.
