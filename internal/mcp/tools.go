package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/mac-lookup/internal/engine"
	"github.com/nlink-jp/mac-lookup/internal/macaddr"
	"github.com/nlink-jp/mac-lookup/internal/ouidb"
)

// usageMarkdown is the operating manual returned by the get_usage tool. Its
// coherence with the real tools/results is pinned by usage_test.go.
//
//go:embed usage.md
var usageMarkdown string

// Tool names exposed to MCP clients. They mirror the asn-lookup and
// tor-exit-lookup naming so an agent that knows one knows the others.
const (
	// ToolLookupMAC resolves a MAC address, BSSID or prefix.
	ToolLookupMAC = "lookup_mac"
	// ToolSearchVendor reverse-resolves a vendor name to its assignments. A
	// popular vendor holds hundreds of prefixes, so the result is file-mediated:
	// the caller pages through the matches with limit + offset.
	ToolSearchVendor = "search_vendor"
	// ToolDBStatus reports the cached registry's freshness and size.
	ToolDBStatus = "db_status"
	// ToolUpdateDB refetches the registries.
	ToolUpdateDB = "update_db"
	// ToolGetUsage returns the embedded operating manual.
	ToolGetUsage = "get_usage"
)

// Instructions is the hint a client receives when it opens the server (the MCP
// `instructions` field, in initialize or server/discover) that makes get_usage discoverable and steers clients away from the one
// mistake that matters most here.
const Instructions = "mac-lookup resolves a MAC address or BSSID to its manufacturer and to the kind of address it is, fully offline from a locally cached copy of the IEEE registries. " +
	"Call db_status first; if there is no cache, call update_db (no credentials needed). " +
	"Read vendor_lookup_applicable before reading vendor: when it is false the address is broadcast, multicast, or locally administered (a randomized MAC or virtual NIC), and no manufacturer exists to find — that is an answer, not a failed lookup. " +
	"Call get_usage for the full tool reference and error-recovery table."

// obj builds a tool's input schema. Every schema goes through here so that
// org ADR-021 §10's `additionalProperties: false` is set once instead of being
// remembered per tool — the next tool added gets the closed schema for free.
func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// toolsList returns the advertised tool set with JSON Schema for each input.
func toolsList() []map[string]any {
	strArray := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	return []map[string]any{
		{
			"name":        ToolGetUsage,
			"description": "Return this server's operating manual (markdown): the tools, the offline registry lifecycle, how to read a result, and the error-recovery table. Call it once before first use.",
			"inputSchema": obj(map[string]any{}),
		},
		{
			"name": ToolLookupMAC,
			"description": "Resolve one or more MAC addresses, BSSIDs, or registry prefixes, answered offline from the cached IEEE registries. " +
				"Returns the address classification (cast, administration, well_known) and, when applicable, the matched assignment. " +
				"Check vendor_lookup_applicable: when false there is no manufacturer to find.",
			"inputSchema": obj(map[string]any{
				"mac":  map[string]any{"type": "string", "description": "A single MAC address, BSSID, or 24/28/36-bit prefix. Colon, hyphen, dot, or bare hex."},
				"macs": strArray,
			}),
		},
		{
			"name": ToolSearchVendor,
			"description": "Find the IEEE assignments whose registrant name contains a substring (case-insensitive). " +
				"Matches are returned inline, one page at a time: a large registrant holds hundreds of prefixes, so limit bounds the page (default 50) and offset walks the rest. has_more says whether any are left.",
			"inputSchema": obj(map[string]any{
				"query":  map[string]any{"type": "string", "description": "Substring of the registrant name, e.g. \"Apple\"."},
				"limit":  map[string]any{"type": "integer", "description": "Matches per page (default 50). 0 means all of them."},
				"offset": map[string]any{"type": "integer", "description": "0-based index of the first match to return (default 0)."},
			}, "query"),
		},
		{
			"name":        ToolUpdateDB,
			"description": "Download the five IEEE Registration Authority registry files (MA-L, MA-M, MA-S, IAB, CID) and rebuild the local store. Conditional, so unchanged files cost nothing. No credentials required.",
			"inputSchema": obj(map[string]any{}),
		},
		{
			"name":        ToolDBStatus,
			"description": "Report the cached registry's generation time, assignment count per registry, sources, and whether it is stale.",
			"inputSchema": obj(map[string]any{}),
		},
	}
}

// register adds every tool of toolsList to ms, in order, each with its
// arguments decoded by mcptool before the handler runs (ADR-0002).
func (s *server) register(ms *mcptool.Server) error {
	handlers := map[string]func(t mcptool.Tool) error{
		ToolGetUsage: func(t mcptool.Tool) error {
			return mcptool.AddNoArgs(ms, t, func(context.Context) (any, error) { return mcptool.Text(usageMarkdown), nil })
		},
		ToolLookupMAC:    func(t mcptool.Tool) error { return mcptool.Add(ms, t, s.toolLookupMAC) },
		ToolSearchVendor: func(t mcptool.Tool) error { return mcptool.Add(ms, t, s.toolSearchVendor) },
		ToolUpdateDB:     func(t mcptool.Tool) error { return mcptool.AddNoArgs(ms, t, s.toolUpdateDB) },
		ToolDBStatus: func(t mcptool.Tool) error {
			return mcptool.AddNoArgs(ms, t, func(context.Context) (any, error) { return s.toolDBStatus() })
		},
	}
	for _, def := range toolsList() {
		name, _ := def["name"].(string)
		desc, _ := def["description"].(string)
		schema, err := json.Marshal(def["inputSchema"])
		if err != nil {
			return fmt.Errorf("tool %s: %w", name, err)
		}
		add, ok := handlers[name]
		if !ok {
			return fmt.Errorf("tool %s has no handler", name)
		}
		if err := add(mcptool.Tool{Name: name, Description: desc, InputSchema: schema}); err != nil {
			return fmt.Errorf("tool %s: %w", name, err)
		}
	}
	return nil
}

// matchEntry is the assignment behind a lookup_mac result.
type matchEntry struct {
	Registry     ouidb.Registry `json:"registry"`
	Assignment   string         `json:"assignment"`
	PrefixBits   int            `json:"prefix_bits"`
	Organization string         `json:"organization"`
	Address      string         `json:"address"`
	Private      bool           `json:"private"`
}

// lookupEntry is the per-address result of lookup_mac.
type lookupEntry struct {
	Input                  string            `json:"input"`
	MAC                    string            `json:"mac,omitempty"`
	Bits                   int               `json:"bits,omitempty"`
	Cast                   string            `json:"cast,omitempty"`
	Administration         string            `json:"administration,omitempty"`
	VendorLookupApplicable bool              `json:"vendor_lookup_applicable"`
	Status                 ouidb.MatchStatus `json:"status,omitempty"`
	Vendor                 string            `json:"vendor,omitempty"`
	Match                  *matchEntry       `json:"match"`
	WellKnown              string            `json:"well_known,omitempty"`
	Note                   string            `json:"note,omitempty"`
	Error                  string            `json:"error,omitempty"`
}

// note explains a result that carries no vendor name. An agent that only reads
// `vendor` would treat every one of these the same way; they are not the same.
func note(r engine.Result) string {
	switch {
	case r.Address.Cast == macaddr.CastBroadcast:
		return "broadcast address; no manufacturer is involved"
	case r.Address.Cast == macaddr.CastMulticast:
		return "multicast address; it identifies a group, not a device"
	case r.Address.Administration == macaddr.AdminLocal && r.Status == engine.StatusNotApplicable:
		return "locally administered: a randomized MAC, a virtual NIC, or a container interface. There is no IEEE assignment to find — do not treat this address as identifying a device model, and do not correlate it across networks"
	case r.Address.Administration == macaddr.AdminLocal && r.HasEntry:
		// vendor_lookup_applicable is false here — the OUI registries do not
		// cover this address — yet a vendor name is present, because CID exists
		// precisely to assign locally administered prefixes. Say so, or the two
		// fields look like they contradict each other.
		return "locally administered, but matched a CID assignment: the prefix identifies the organization that assigned it, not a stable device identity. The OUI registries do not cover this address, so do not correlate it across networks"
	case r.Status == ouidb.MatchPrivate:
		return "assigned, but the registrant withheld their name from the public registry"
	case r.Status == ouidb.MatchSubdivided && r.Address.Bits < 48:
		return "this OUI is subdivided into smaller assignments; supply the full 48-bit address to resolve the vendor"
	case r.Status == ouidb.MatchSubdivided:
		return "this OUI is subdivided into smaller assignments and none covers this address"
	case r.Status == ouidb.MatchNotFound:
		return "no IEEE assignment covers this address"
	}
	return ""
}

// lookupMACArgs are lookup_mac's arguments; their names are its schema's.
type lookupMACArgs struct {
	MAC  string   `json:"mac"`
	MACs []string `json:"macs"`
}

func (s *server) toolLookupMAC(_ context.Context, a lookupMACArgs) (any, error) {
	inputs := a.MACs
	if a.MAC != "" {
		inputs = append([]string{a.MAC}, inputs...)
	}
	if len(inputs) == 0 {
		return nil, mcptool.NewError(mcptool.CodeMissingArgument, "provide 'mac' (string) or 'macs' (array of strings)").With("one_of", []string{"mac", "macs"})
	}
	db, err := s.database()
	if err != nil {
		return nil, dbError(err)
	}

	entries := make([]lookupEntry, 0, len(inputs))
	for _, in := range inputs {
		r, rerr := engine.Resolve(db, in)
		if rerr != nil {
			entries = append(entries, lookupEntry{Input: in, Error: "invalid address: expected 12 hex digits (full address) or 6/7/9 (24/28/36-bit prefix)"})
			continue
		}
		le := lookupEntry{
			Input:                  in,
			MAC:                    r.Address.Canonical(),
			Bits:                   r.Address.Bits,
			Cast:                   string(r.Address.Cast),
			Administration:         string(r.Address.Administration),
			VendorLookupApplicable: r.Address.VendorLookupApplicable(),
			Status:                 r.Status,
			Vendor:                 r.VendorName(),
			Note:                   note(r),
		}
		if r.HasEntry {
			le.Match = &matchEntry{
				Registry:     r.Entry.Registry,
				Assignment:   r.Entry.Assignment,
				PrefixBits:   r.Entry.PrefixBits,
				Organization: r.Entry.Organization,
				Address:      r.Entry.Address,
				Private:      r.Entry.Private(),
			}
		}
		if r.HasWellKnown {
			le.WellKnown = r.WellKnown.Name
		}
		entries = append(entries, le)
	}
	return entries, nil
}

// defaultVendorPageSize bounds one page of matches. A broad substring ("tech")
// matches hundreds of registrants, and an unbounded default would put all of
// them in a model's context on the first, most naive call.
const defaultVendorPageSize = 50

// searchVendorArgs are search_vendor's arguments; their names are its
// schema's. query is required: mcptool refuses a call without it.
type searchVendorArgs struct {
	Query  string `json:"query"`
	Limit  *int   `json:"limit"`
	Offset *int   `json:"offset"`
}

func (s *server) toolSearchVendor(_ context.Context, a searchVendorArgs) (any, error) {
	query := strings.TrimSpace(a.Query)
	if query == "" {
		return nil, mcptool.NewError(mcptool.CodeInvalidArguments, "provide 'query' (a substring of the registrant name)").With("argument", "query")
	}
	db, err := s.database()
	if err != nil {
		return nil, dbError(err)
	}

	limit := defaultVendorPageSize
	if a.Limit != nil && *a.Limit >= 0 {
		limit = *a.Limit
	}
	offset := 0
	if a.Offset != nil && *a.Offset > 0 {
		offset = *a.Offset
	}

	// Search unbounded and page here: the registries are a local file of a few
	// tens of thousands of rows, so the whole match set is cheap to hold, and
	// `total` has to be the true count for `has_more` to mean anything.
	all, total := engine.SearchVendor(db, query, 0)
	matches := make([]map[string]any, 0, limit)
	end := len(all)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	if offset < len(all) {
		for _, m := range all[offset:end] {
			matches = append(matches, map[string]any{
				"registry":     m.Registry,
				"assignment":   m.Assignment,
				"prefix":       macaddr.Canonical(m.Assignment),
				"prefix_bits":  m.PrefixBits,
				"organization": m.Organization,
				"address":      m.Address,
			})
		}
	} else {
		end = offset
	}

	return map[string]any{
		"query":    query,
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"has_more": end < len(all),
		"matches":  matches,
	}, nil
}

func (s *server) toolUpdateDB(ctx context.Context) (any, error) {
	res, err := s.e.Update(ctx)
	if err != nil {
		return nil, mcptool.NewError(CodeUpdateFailed, "update failed: "+err.Error())
	}
	counts := map[string]int{}
	for reg, n := range res.Counts {
		counts[string(reg)] = n
	}
	out := map[string]any{
		"updated":     true,
		"generated":   res.Generated,
		"assignments": res.Total,
		"registries":  counts,
		"downloaded":  res.Downloaded,
		"path":        res.StorePath,
	}
	if len(res.NotModified) > 0 {
		out["not_modified"] = res.NotModified
	}
	// "Unchanged upstream" and "IEEE was unreachable, serving old data" both
	// leave the cache in place but mean very different things.
	if len(res.Fallback) > 0 {
		out["served_from_cache_after_failure"] = res.Fallback
	}
	if len(res.Warnings) > 0 {
		out["warnings"] = res.Warnings
	}
	return out, nil
}

func (s *server) toolDBStatus() (any, error) {
	db, err := s.database()
	if err != nil {
		return nil, dbError(err)
	}
	counts := map[string]int{}
	for reg, n := range db.CountsByRegistry() {
		counts[string(reg)] = n
	}
	stale, age := s.e.IsStale(db.Generated())
	return map[string]any{
		"generated":   db.Generated(),
		"assignments": db.Len(),
		"registries":  counts,
		"stale":       stale,
		"age_hours":   int(age.Hours()),
		"sources":     db.Sources,
		"path":        s.e.Cfg.StorePath,
	}, nil
}

// dbError gives a store load error its code, adding an update hint when no
// registry has been downloaded yet.
func dbError(err error) error {
	if errors.Is(err, engine.ErrNoDB) {
		return mcptool.NewError(CodeNoDatabase, err.Error()+"\nCall the update_db tool to download the IEEE registries.")
	}
	return mcptool.NewError(CodeDatabaseError, err.Error())
}
