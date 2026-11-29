# mac-lookup MCP server — operating manual

Resolves a MAC address or BSSID to its manufacturer **and to the kind of
address it is**, entirely offline from a locally cached copy of the IEEE
Registration Authority registries. No credentials are required. No lookup
touches the network, so investigating an address leaves no trace anywhere the
observed party can see.

## The one thing to get right

Read `vendor_lookup_applicable` **before** reading `vendor`.

When it is `false`, the address is broadcast, multicast, or locally
administered — a randomized MAC from a phone, a virtual NIC, a container
interface. There is no manufacturer, and no further lookup will produce one.
An empty `vendor` in that case does not mean the lookup missed; it means there
is nothing to miss. Treating a randomized MAC as an unidentified device is the
single most common way to reach a wrong conclusion from this data.

Every result also carries a `note` explaining, in words, why no vendor name is
present. Prefer it to inferring from an empty field.

**One exception worth knowing.** A locally administered address can still carry
a `vendor`, when it matches the CID registry — the registry that exists
precisely to assign locally administered prefixes. `vendor_lookup_applicable`
stays `false` there, because the OUI registries genuinely do not cover the
address. The name tells you which organization assigned the prefix; it does not
make the address a stable device identity, and it is still not safe to
correlate across networks. The `note` says so on every such result.

## Lifecycle

1. Call `db_status`. If it errors with code `no_database`, call `update_db`
   once (about 5.6 MB, no credentials).
2. Call `lookup_mac` freely — it is a local, in-memory match.
3. `update_db` again only when `db_status` reports `stale: true`. IEEE
   regenerates the files roughly daily, and refreshes are conditional, so an
   unchanged file costs nothing.

## Tools

### `get_usage`

Returns this manual. No arguments.

### `lookup_mac`

| Argument | Type | Notes |
|---|---|---|
| `mac` | string | A single address, BSSID, or 24/28/36-bit prefix |
| `macs` | string[] | Several at once |

Accepted forms: `00:11:22:33:44:55`, `00-11-22-33-44-55`, `001122334455`,
`0011.2233.4455`, and bare prefixes (`00:11:22`, `8C:1F:64:AF:A`).

Result fields, per address:

| Field | Meaning |
|---|---|
| `input` | Your original text |
| `mac` | Canonical upper-case form |
| `bits` | 24, 28, 36 or 48 — how much address you supplied |
| `cast` | `unicast`, `multicast`, or `broadcast` |
| `administration` | `universal` (an IEEE assignment) or `local` (assigned locally) |
| `vendor_lookup_applicable` | Whether the OUI registries can say anything at all |
| `status` | `vendor`, `private`, `subdivided`, `not_found`, or `not_applicable` |
| `vendor` | The registrant name, present only for `status: vendor` |
| `match` | The assignment: `registry`, `assignment`, `prefix_bits`, `organization`, `address`, `private` |
| `well_known` | Name of a reserved range (STP, IPv6 multicast, VRRP, ...) when one applies |
| `note` | Why there is no vendor name |
| `error` | Set instead of everything else when the input could not be parsed |

Reading `status`:

- **`vendor`** — a named registrant. `match.prefix_bits` says how specific the
  assignment was (24, 28, or 36 bits).
- **`private`** — assigned, but the registrant withheld their name from the
  public registry. Nothing further will reveal it.
- **`subdivided`** — the 24-bit block is one IEEE retains and resells as
  smaller assignments, and none of them covers this address. If you supplied
  only a prefix, supply the full 48-bit address and try again. Never report
  "IEEE Registration Authority" as a manufacturer.
- **`not_found`** — a universally administered address with no assignment.
  Rare; usually a typo or a synthetic address.
- **`not_applicable`** — broadcast, multicast, or a locally administered
  address matching no CID. See "The one thing to get right" above.

### `search_vendor`

| Argument | Type | Notes |
|---|---|---|
| `query` | string | **Required.** Substring of the registrant name, case-insensitive |
| `limit` | integer | Matches per page (default 50); `0` means all of them |
| `offset` | integer | 0-based index of the first match to return (default 0) |

**Returned inline, a page at a time.** A large registrant holds hundreds of
assignments, so `limit` bounds the page and `offset` walks the rest. No file is
written and no path comes back.

| Field | Meaning |
|---|---|
| `matches` | This page, one object per assignment |
| `total` | Matches found, in all |
| `offset` / `limit` | What this page covers |
| `has_more` | More matches exist past this page — re-request with `offset` advanced by `limit` |

### `update_db`

Downloads MA-L, MA-M, MA-S, IAB and CID and rebuilds the store. No arguments.

`not_modified` lists registries the server confirmed unchanged (a 304).
`served_from_cache_after_failure` lists registries it could **not** reach, whose
cached entries were kept — the data is stale, not merely unchanged. Check that
field before trusting a fresh-looking `generated` timestamp.

### `db_status`

Reports `generated`, `assignments`, per-registry counts, `sources`, `stale`,
and `age_hours`. No arguments.

## Arguments are strict

Every tool refuses an argument it does not declare, naming it, and an argument
of the wrong type. Errors are JSON — `{"code": …, "message": …, "details": …}`
— with the argument in `details.argument`: `{"code":"invalid_arguments",
"message":"unknown argument \"offest\"","details":{"argument":"offest"}}`.
Nothing runs before the arguments decode, so a rejected call reads no
registry and downloads nothing — fix the name or the type and call again. This
is the enforcing half of the closed schemas (org ADR-021 §4); a misspelt
`offset` used to make every page of a broad `search_vendor` come back as the
first one.

## Error recovery

| Error `code` (or message) | Cause | Do this |
|---|---|---|
| `invalid_arguments` | An argument this tool does not declare (usually a typo), one of the wrong JSON type (`mac`/`query` are strings, `macs` an array, `limit`/`offset` integers), or an empty `search_vendor` `query`; `details.argument` names it | Fix that argument and call again |
| `internal_error` | A failure of the server's own (a result that could not be encoded), not caused by the arguments | Report it; calling again will not help |
| `missing_argument`, `details.one_of` | Neither `mac` nor `macs` was given | Pass `mac` or `macs` |
| `missing_argument`, `details.argument` | `search_vendor` without `query` | Pass a registrant substring |
| `no_database` | Nothing downloaded yet | Call `update_db` once |
| `database_error` | The cache exists but cannot be read | Call `update_db` to rebuild it |
| `update_failed`, `... HTTP 418 ...` | Something rewrote the User-Agent to look like a browser | The IEEE origin rejects browser-like agents; the tool's own agent is correct — check for an intercepting proxy |
| `update_failed`, `MA-L is required` | The base registry could not be fetched and nothing was cached | Check connectivity, then retry `update_db` |
| `update_failed` (other) | `update_db` could not download or rebuild; the message says why | Retry later; the previous cache is left as it was |
| `invalid address: expected 12 hex digits ...` (in a result's `error`) | Input is not a MAC or a valid prefix | Check for a truncated paste; prefixes must be 24, 28, or 36 bits |
| `search_vendor` response too large to hold | `limit` was too large for your context (or `0`) | Re-request with a smaller `limit` and page with `offset` |

## Data

IEEE Registration Authority public registries — MA-L (24-bit), MA-M (28-bit),
MA-S (36-bit), IAB (36-bit) and CID — about 58,000 assignments.
<https://standards.ieee.org/products-programs/regauth/>

Matching is longest-prefix-first (36 → 28 → 24), because IEEE subdivides 24-bit
blocks and several vendors can share one OUI. CID is consulted only for locally
administered addresses, which is what that registry exists for.

The cached data is local and is not redistributed.
