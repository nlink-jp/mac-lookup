# mac-lookup

Resolve a MAC address or BSSID to its manufacturer — and, before that, to
**what kind of address it actually is**. Offline, from a locally cached copy of
the IEEE Registration Authority public registries. Runs as a CLI and as a local
MCP server.

The L2 sibling of [`asn-lookup`](https://github.com/nlink-jp/asn-lookup)
(IP → AS/country) and [`tor-exit-lookup`](https://github.com/nlink-jp/tor-exit-lookup)
(offline membership).

## Why

A vendor table alone gives wrong answers. Three things have to happen first:

- **A randomized MAC has no manufacturer.** Modern phones rotate a locally
  administered address per network, and virtual NICs and containers do the same
  thing. Reporting that as "vendor unknown" invites an investigator to keep
  hunting for a device that was never registered. `mac-lookup` reports it as
  *locally administered — vendor lookup does not apply*.
- **The first six digits are not enough.** IEEE splits 24-bit prefixes into
  28-bit (MA-M) and 36-bit (MA-S/IAB) assignments, so several vendors share one
  OUI. `mac-lookup` matches longest-prefix-first (36 → 28 → 24).
- **Some blocks belong to IEEE itself.** About 429 MA-L rows are registered to
  "IEEE Registration Authority" — those are blocks held back for subdivision,
  not manufacturers. `mac-lookup` reports them as *OUI subdivided*, never as a
  vendor name.

Everything is answered from a local cache, so looking up an address never
touches a network the target can observe.

## Install

```bash
brew install nlink-jp/tap/mac-lookup
```

Or build from source (Go 1.27.4+, no third-party dependencies):

```bash
make build
```

The binary lands in `dist/mac-lookup`.

## Usage

```bash
mac-lookup update                        # download the IEEE registries once
mac-lookup lookup 8C:1F:64:AF:A0:01      # resolve an address
mac-lookup lookup --json < captured.txt  # batch from stdin, JSON Lines out
mac-lookup search Apple                  # vendor name → assigned prefixes
mac-lookup status                        # cache freshness and size
mac-lookup mcp                           # run as a local MCP server (stdio)
```

Accepted address forms: `00:11:22:33:44:55`, `00-11-22-33-44-55`,
`001122334455`, Cisco's `0011.2233.4455`, and bare prefixes at 24, 28 or 36
bits (`00:11:22`, `8C:1F:64:AF:A`).

```
$ mac-lookup lookup 8C:1F:64:AF:A0:01 8C:1F:64:00:00:01 DA:A1:19:12:34:56 00:00:5E:00:01:2A FF:FF:FF:FF:FF:FF
8C:1F:64:AF:A0:01  DATA ELECTRONIC DEVICES, INC  [MA-S /36]
8C:1F:64:00:00:01  Suzhou Xingxiangyi Precision Manufacturing Co.,Ltd.  [MA-S /36]
DA:A1:19:12:34:56  Google, Inc.  [CID /24]  (locally administered)
00:00:5E:00:01:2A  ICANN, IANA Department  [MA-L /24]  (VRRP (IPv4, RFC 5798))
FF:FF:FF:FF:FF:FF  (broadcast — Broadcast)
```

Two of those lines are the reason this tool exists. `8C:1F:64` is an
IEEE-held block, so the vendor comes from the 36-bit assignment inside it, not
from the OUI. And `DA:A1:19` is locally administered: the CID registry names
Google as the organization that assigned the prefix, but the address is not a
stable device identity and must not be correlated across networks — which is
why the line says so.

### Exit codes

`lookup` uses grep-style exit codes for a **single address in text mode**:

| Code | Meaning |
|---|---|
| `0` | resolved to a named vendor |
| `1` | no vendor name — unassigned, locally administered, multicast, a subdivided OUI, or a `Private` registration |
| `2` | error |

```bash
if mac-lookup lookup "$mac"; then echo "vendor known"; fi
```

Multiple addresses, stdin, or `--json` switch to batch mode: results go to
stdout and the exit code reports errors only (`0`/`2`).

## Configuration

Optional. Copy [`config.example.toml`](config.example.toml) to
`~/.config/mac-lookup/config.toml`. Every value also has a `MAC_LOOKUP_*`
environment override.

**There are no credentials.** The IEEE registry files are public, so there is
no token or API key to configure, log, or leak.

The cache auto-refetches when older than the TTL (default 24h, floored at 6h —
IEEE regenerates the files about once a day). Disable with `--no-update` or
`[ieee] auto_update = false`.

## MCP server

The server speaks both eras of the protocol: the 2026-07-28 revision (clients
that probe with `server/discover`) and the earlier `initialize` handshake
(2025-11-25, 2025-06-18, 2024-11-05). Requests piped in are all answered before
it exits at end of input.

`mac-lookup mcp` speaks JSON-RPC 2.0 over stdio and exposes `lookup_mac`,
`search_vendor`, `db_status`, `update_db` and `get_usage`. Call `get_usage`
first — it returns the full tool reference and error-recovery table.

**Arguments are checked strictly.** A call carrying an argument a tool does not
declare fails, naming it — `{"code":"invalid_arguments","message":"unknown
argument \"offest\"","details":{"argument":"offest"}}` — rather than running
without it. A misspelt `offset` used to make every page of a broad
`search_vendor` come back as the first one. Wrong-typed arguments are refused
the same way, and nothing runs before the arguments decode. Omitting arguments
entirely still means "none".

**Errors are structured.** A tool failure is JSON —
`{"code": …, "message": …, "details": …}` — with a code to branch on
(`invalid_arguments`, `missing_argument`, `no_database`, `database_error`,
`update_failed`, `internal_error`); the `get_usage` manual lists them. The MCP layer is the
organization's modules [nlink-jp/mcp](https://github.com/nlink-jp/mcp) (the
protocol) and [nlink-jp/mcptool](https://github.com/nlink-jp/mcptool)
(argument decoding, structured errors, serving), written on the same rule.

`search_vendor` returns its matches inline, a page at a time: a popular vendor
holds hundreds of prefixes, so `limit` (default 50) bounds the page and `offset`
walks the rest, with `has_more` saying whether any are left. The server writes no
files and takes no path argument.

### JSON output

`--json` emits one object per address. Read `vendor_lookup_applicable` before
`vendor`: when it is `false`, an empty vendor means there is nothing to find,
not that the lookup missed. Every result also carries a `note` spelling out
which of those it is. The registrant address is kept exactly as IEEE wrote it —
it is free text, so no country code is parsed out of it.

## Data

IEEE Registration Authority public registries — MA-L, MA-M, MA-S, IAB and CID
(<https://standards.ieee.org/products-programs/regauth/>). 58,212 assignments
as of 2026-07-26. No authentication is required.

The registry data is downloaded at runtime and cached locally; it is not
redistributed with this tool.

## License

MIT. See [LICENSE](LICENSE).
