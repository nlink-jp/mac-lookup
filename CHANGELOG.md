# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

## [0.5.1] - 2026-12-31

### Fixed

- Release archives no longer contain the absolute paths of the machine that built
  them (`go build -trimpath`), and `make verify-release` refuses an
  archive that does.
- Linux archives record `root:root` as the owner of every file. They named the
  account that built them.
- Built with Go 1.27.5, which `go.mod` now requires (it was 1.27.4). The
  published binaries were built with Go 1.27.4, whose standard library has
  GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052.

## [0.5.0] - 2026-11-29

### Changed

- **The MCP tools run on the organization's tool-conventions module,
  nlink-jp/mcptool** (ADR-0002, organization ADR-031): arguments are decoded
  before a tool runs, errors are structured, and the server is run by
  mcptool's `serve.Run`. What a client sees:
  - **Errors are JSON with a code**: `{"code": …, "message": …, "details": …}`
    in place of plain text. An unknown or wrong-typed argument is
    `invalid_arguments` with the argument in `details.argument` (worded
    `unknown argument "…"` / `argument "…" must be …`); neither `mac` nor
    `macs` is `missing_argument` with `details.one_of`; the others are
    `no_database`, `database_error` and `update_failed`, with today's
    messages. The `get_usage` manual's recovery table is read by code.
  - **`search_vendor` without `query`** (or with `null`) is
    `missing_argument` naming `query`; an empty or blank `query` is
    `invalid_arguments` naming it. Both used to answer the same plain text.
  - Results are JSON on one line (no indentation), and `<`, `>` and `&` arrive
    unescaped (a registrant name's `&`, as in `AT&T`, no longer arrives as
    `\u0026`). The values are the same.
  - With several problems in one call, the first one reported may change
    (unknown → missing → type).
  - A result that cannot be encoded (none of today's can fail to) is
    `internal_error`; it used to be the plain text `encode result: …`.

## [0.4.0] - 2026-11-28

### Added

- **The MCP server speaks both eras of the protocol** (ADR-0001): the
  2026-07-28 revision, whose clients probe with `server/discover`, as well as
  the earlier `initialize` handshake (2025-11-25, 2025-06-18, 2024-11-05). The
  protocol layer is now the organization's shared module nlink-jp/mcp
  (organization ADR-030); the tools, their arguments and their results are
  unchanged.

### Changed

- Protocol details now follow the module:
  - `tools/list`, `tools/call` and unknown methods before `initialize` are
    refused with -32602 (an unknown method was -32601);
  - `arguments` that is not an object is refused with -32602 before reaching
    the tool;
  - a request with `"id":null`, or without `"jsonrpc":"2.0"`, gets -32600;
  - messages are read one per line (up to 16 MiB) instead of as a JSON stream;
  - a parse error or a batch no longer ends the server (a batch gets -32600);
  - a panic in a tool is answered -32603 and the server goes on (it crashed);
  - up to 256 calls wait behind a running one; more are refused with -32603
    "server busy";
  - `notifications/cancelled` now cancels the call.
    A cancelled `update_db` stops its download and writes nothing; the store
    is written to a temporary file and renamed (a test pins it).

  Requests piped in are still all answered before the server exits at end of
  input.

### Fixed

- An argument spelt in another case (`{"MAC": ...}`) was accepted as the declared one; it is now refused by name.
- SIGINT or SIGTERM ended the MCP server by killing the process; a signal now ends it through its context, so its cleanup runs.
- A cancelled `update_db` fell back to the cached registries as if the download had failed, and rewrote the store; a cancellation at any registry, in the download or part-way through the body, now stops the update.

## [0.3.2] - 2026-11-27

### Changed

- `make vuln` — and so `make package` — scans every platform in `PLATFORMS`,
  with the environment `build-all` builds each with. It scanned the host's
  build alone, so an advisory in a Linux- or Windows-only package could not
  stop a release.

### Fixed

- **`initialize` no longer echoes back whichever protocol version the client
  asks for.** The server answers with the requested revision only when it
  satisfies it (2025-11-25, 2025-06-18 or 2024-11-05), and with 2025-11-25
  otherwise, as the MCP lifecycle requires. A client asking for 2026-07-28 was
  told the server spoke it, while the server went on speaking the
  handshake-based protocol. 2025-03-26 is not offered: it requires accepting
  JSON-RPC batches, which this server does not.

## [0.3.1] - 2026-11-14

### Security

- **Rebuilt with Go 1.27.4, which `go.mod` now requires** (it was `go 1.25.0`).
  No code of the tool changed. v0.3.0 was built with Go 1.27.1; `govulncheck
  -mode binary` finds 10 standard-library advisories in its darwin-arm64
  binary, in `crypto/tls`, `crypto/x509`, `net/http` and `net/textproto`:
  GO-2026-6603, GO-2026-6605, GO-2026-6607, GO-2026-6608, GO-2026-6610,
  GO-2026-6611, GO-2026-6613, GO-2026-6617, GO-2026-6809, GO-2026-6859. All are
  fixed by Go 1.27.4. Binary mode shows that an affected function is linked
  into the binary, not that the tool calls it; each advisory is described at
  `https://pkg.go.dev/vuln/<ID>`.

### Changed

- `make package` runs `govulncheck ./...` first (`make vuln`) and stops on a
  finding, so a release cannot be built past one.

### Fixed

- **`make verify-release` now fails closed.** Its last block chained unzip, the
  packaged binary's `--version` and `spctl` with `&&` and ended the whole chain
  in `|| true`, so a zip that did not unpack or a binary that did not run exited
  0 and the upload proceeded. Each step is now judged on its own, the packaged
  binary's `--version` must contain the tag being released, and only the
  informational `spctl` line may be ignored. Matches the org template
  (CONVENTIONS.md §Code Signing → Verifying a release).
- **The Linux archives no longer carry macOS file metadata.** macOS `tar` wrote
  each bundled file's extended attributes (`com.apple.provenance`, and a Dropbox
  attribute where the tree is synced) into the `.tar.gz` twice: as AppleDouble
  `._` members, which GNU tar extracts as stray `._<name>` files beside the real
  ones, and as `LIBARCHIVE.xattr.*` / `SCHILY.xattr.*` pax headers, which it
  reports as unknown keywords. `make package` now archives with
  `COPYFILE_DISABLE=1 tar --no-xattrs`; each setting stops one of the two.
  Archives already published still carry them; the files themselves are
  unaffected.

### Internal

- `make verify-release` also judges each Linux archive: no AppleDouble or other
  macOS metadata members — listed with `--options 'tar:!mac-ext'`, because a
  plain macOS listing folds `._` members away — no extended attributes as pax
  headers, and exactly the canonical binary, `README.md` and `LICENSE`, compared
  in the C locale.
- The Linux-archive check in `make verify-release` reads each archive's pax
  headers with Python's `tarfile` instead of grepping the decompressed stream,
  which also matched file text that names the keywords (a bundled CHANGELOG,
  for one).

## [0.3.0] - 2026-09-21

### Changed

- **An MCP tool call carrying an argument the tool does not declare now fails
  instead of being quietly ignored.** This is a deliberate behaviour change,
  required by org ADR-021 §4. Until now a misspelt argument was dropped and the
  call ran without it, which was worst on `search_vendor`: send `offest`
  instead of `offset` and every page of a broad registrant search comes back as
  the first 50 matches, so a loop that walks `has_more` repeats page one forever
  and never sees the rest. Every tool — including `get_usage`, `update_db` and
  `db_status`, which take no arguments — now decodes with
  `DisallowUnknownFields` and refuses the call, naming the offending field:
  `arguments: json: unknown field "offest"`.

  A malformed argument object is refused for the same reason. The decode error
  used to be discarded along with the unknown field, so `{"macs": "286FB9…"}` —
  one address where an array was expected — ran as if no address had been
  supplied and came back with "provide 'mac' … or 'macs'", an answer that
  contradicted the request. It now reports the type mismatch.

  Nothing runs before the arguments decode, so a rejected call reads no
  registry and downloads nothing. Omitting `arguments`, or sending `{}` or
  `null`, still means "no arguments" and is not an error. There is no
  compatibility shim: an argument name this server does not declare has never
  meant anything, so the only fix is to correct it.

### Fixed

- **Every MCP tool input schema is closed.** The schemas omitted
  `additionalProperties: false`, so a mistyped argument read as a legitimate one
  to any client that validates against them. Schemas are now built through a
  single `obj()` helper that sets the flag, and an arch test fails if a tool's
  schema omits it — org ADR-021 §10 requires the test as well as the flag,
  because a rule stated only in prose is re-decided by whoever adds the next
  tool.

## [0.2.1] - 2026-09-21

### Fixed

- A number in the config file was accepted when it was not one. `NaN` passed the
  range check — it fails every comparison, so "reject what is below the floor"
  lets it through — and `Inf` or `1e300` overflowed the duration it became.
  Ranges are now stated from the inside, with a ceiling.

## [0.2.0] - 2026-08-31

### Changed

- **`search_vendor` returns its matches inline.** The MCP tool no longer writes
  a JSON Lines file: matches come back in `matches`, bounded by `limit`
  (default 50, was "no limit") and walked with the new `offset`, with `has_more`
  saying whether any are left. `total` is still the true count.

  Migration: replace a `workspace_root` call plus a file read with a loop that
  advances `offset` by `limit` while `has_more` is true.

### Added

- `search_vendor` takes `offset`, and every result carries `offset`, `limit` and
  `has_more`.

### Removed

- `search_vendor`'s `workspace_root` argument and the `matches_file` /
  `written` / `truncated` / `note` / `format` result fields.
- The `[workspace]` config section and `MAC_LOOKUP_WORKSPACE`. The server has no
  output directory: it touches no filesystem, so it works unchanged against a
  client that has none.

## [0.1.0] - 2026-07-26

### Added

- Phase 1 (Planning): RFP in `docs/{en,ja}/`, covering the problem statement,
  command surface, resolution order, exit-code contract, series placement and
  the measured IEEE constraints.
- Phase 2 (Scaffolding): repository structure, Makefile (`build` → `dist/`,
  `build-all`, `package` with Developer ID signing + notarization, `brew`),
  `.gitignore`, MIT LICENSE, `config.example.toml`, and the release scripts.
- `lookup <MAC>...` — resolve MAC addresses, BSSIDs, or 24/28/36-bit prefixes,
  answered offline from the cached registries. Accepts colon, hyphen, dot, and
  bare-hex notations. A single positional address in text mode uses grep-style
  exit codes (`0` = named vendor, `1` = no name, `2` = error); multiple
  addresses, stdin, or `--json` switch to batch mode (per-address results on
  stdout, error-only exit code). `--json` emits JSON Lines.
- Address classification before any registry lookup: broadcast, then the I/G
  bit (multicast, named from a table of reserved protocol ranges), then the U/L
  bit. A locally administered address reports
  `vendor_lookup_applicable: false`, so a randomized MAC is never mistaken for
  a device that merely went unfound. Every result carries a `note` explaining
  why no vendor name is present.
- Longest-prefix matching (36 → 28 → 24 bits) across MA-L, MA-M, MA-S and IAB,
  because IEEE subdivides 24-bit blocks and several vendors can share one OUI.
  A `Private` registration (name withheld) and a block IEEE retains for
  subdivision are each reported distinctly, never as a vendor name.
- CID is indexed separately and consulted only for locally administered
  addresses — the registry that exists for exactly that purpose.
- `search <query>` — find a registrant's assignments by name substring, with
  `--limit` and an explicit notice when the list is truncated.
- `update` — conditional download (ETag / Last-Modified) of all five registry
  files, rebuilding the store atomically (temp + rename, deterministic sorted
  serialization). A registry that 304s or that fails to fetch keeps its cached
  entries, and the two cases are reported separately so "unchanged upstream" is
  never confused with "IEEE unreachable". Only MA-L is indispensable.
- `status` — sources, generation time, per-registry counts, and staleness.
- `mcp` — local stdio MCP server (JSON-RPC 2.0, standard library only) exposing
  `lookup_mac`, `search_vendor`, `db_status`, `update_db` and `get_usage`.
  `search_vendor` is file-mediated. `get_usage` returns an embedded manual,
  advertised via the initialize `instructions` field.
- Auto-refetch when the cache is older than the TTL (default 24h, floored at 6h
  out of fetch etiquette). A refetch failure falls back to the cached copy with
  a warning. Disable with `--no-update` or `[ieee] auto_update = false`.
- Configuration via sectioned TOML (`~/.config/mac-lookup/config.toml`) and
  `MAC_LOOKUP_*` environment variables (`BASE_URL`, `STORE`, `WORKSPACE`,
  `TTL_MINUTES`, `AUTO_UPDATE`). No credentials required.
- Fetch etiquette: an honest `User-Agent` naming the tool — the IEEE origin
  answers browser-like agents with HTTP 418, which is reported with its cause.
- Zero external dependencies (standard library only).
