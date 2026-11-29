# ADR-0002: The tool conventions come from nlink-jp/mcptool

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-29) |
| Date | 2026-11-29 |
| Binds | mac-lookup |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-031 (the MCP tool conventions live in one module, and the servers stop copying them). Issue nlink-jp/mac-lookup#2 |

## Context

ADR-0001 moved the protocol layer onto nlink-jp/mcp. The conventions above it stayed copied into this repository:
- the shell in `internal/mcp/server.go` (`toolResult`, `textResult`, `jsonResult`, the dispatch);
- `decodeArgs` and `argNames`;
- the serving hooks (`notifyContext`, `mcpStdin`, `mcpStdout`);
- the tests of the three probe clients and of a client over a pipe.

mac-lookup is in family A; its reference is asn-lookup (its ADR-0002).

## Decision

Follow mcptool's migration policy (`docs/en/migration.md`, up to v0.1.5), as asn-lookup did. What applies here:

1. **Registering the tools (policy §2.1)**:
   - `lookup_mac` and `search_vendor` are registered with `mcptool.Add` over a struct of their arguments.
   - `get_usage`, `update_db` and `db_status` are registered with `AddNoArgs`. Their schemas carry an empty `properties: {}`, kept as they are.
   - The schema and the struct name the same set (registration checks it).
2. **Handlers and errors (policy §2.2)**: the failures answered in plain text get codes, kept in `internal/mcp/codes.go`.

| Failure | Code | details |
|---|---|---|
| `lookup_mac` with neither `mac` nor `macs` | `missing_argument` | `one_of: ["mac","macs"]` |
| `search_vendor` with an empty (or blank) `query` | `invalid_arguments` | `argument: "query"` |
| No registry | `no_database` | — |
| The registry cannot be read | `database_error` | — |
| `update_db` cannot fetch or rebuild | `update_failed` | — |

   - An unknown name or a wrong type is `invalid_arguments`, a required argument left out `missing_argument` (mcptool).
   - The messages are today's, word for word (including `no_database`'s sentence pointing at `update_db`).
   - `search_vendor`'s `query` is required by its schema. Today a call without it and a call with it empty got the same plain text (`provide 'query' …`). From now on, left out or `null` it is mcptool's `missing_argument` (`details.argument` `query`), and empty it is the handler's `invalid_arguments` (policy §2.2).
3. **Serving (policy §2.3)**: `cmdMCP` builds the server with `mcp.New(e, version)` and runs it with `serve.Run`. `notifyContext`, `mcpStdin` and `mcpStdout` go; the signal test uses the `serve.NotifyContext` hook, and the streams go in through `serve.Options`. mcptool's default options (`Workers` 1, `QueueDepth` 256, a logger of Warn and above to stderr) are today's values (ADR-0001's decision 2).
4. **Tests (policy §5)**:
   - The tool tests are rewritten on `tooltest`.
   - One `tooltest.ProbeMatrix` and one `tooltest.SchemaContract` (no tool returns a path).
   - What `strict_args_test.go` holds — a misspelling refused by name, a wrong type refused, another case refused — stays, on `tooltest`. The test of arguments that are not an object goes (nlink-jp/mcp tests it).
   - Before and after are compared with `mcpsnap` (the before is v0.4.0).
5. **Dependency**: add `github.com/nlink-jp/mcptool` v0.1.5 (the floor is v0.1.1; ADR-031 §3).
6. **Version**: a minor bump (v0.5.0).

## What a client sees change (from mcptool's detailed design §5.1)

- The value's JSON is one line (no more indentation). The values are the same.
- `<`, `>` and `&` arrive unescaped: a registrant name's `&` (`AT&T`, say) arrives as `&`, not `\u0026`. The values are the same.
- An argument error is `{code, message, details}` JSON instead of plain text (`arguments: json: unknown field "…"`): the code is `invalid_arguments`, with the name in `details.argument`, worded `unknown argument "…"` / `argument "…" must be …`.
- With several problems in one call, the first one reported may change (unknown → missing → type).
- A result that cannot be encoded (none of today's results can fail to) is mcptool's `internal_error`, not the plain-text `encode result: …`; the manual's recovery table gains its row.
- The failures answered in plain text become the coded JSON of the table above.
- The manual's (`usage.md`) recovery table is rewritten to be read by code, not by wording.

These changes share one commit: each follows from swapping the shell for mcptool, and none can be had without the others.

## Defects found (closed by the migration)

- Errors had no code, so a caller could tell them apart only by their wording (one of policy §2.2's five).

## Consequences

- `internal/mcp` keeps only the tools, their schemas, the list of codes and the registry cache.
- A defect in a convention is fixed once in mcptool and reaches this server by a floor raise.

## Alternatives considered

| Option | Why not |
|---|---|
| Keep the shell and call mcptool inside it | The copy stays, and ADR-031 §6's check (no `ToolServer` built outside mcptool) fails |

## References

- Organization ADR-031, ADR-030, ADR-021 §4
- nlink-jp/mcptool v0.1.5: `docs/en/migration.md`, `docs/en/design.md` §5.1
- ADR-0001, asn-lookup's ADR-0002
- Issue nlink-jp/mac-lookup#2
