package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/mac-lookup/internal/config"
	"github.com/nlink-jp/mac-lookup/internal/engine"
	"github.com/nlink-jp/mac-lookup/internal/ieee"
	"github.com/nlink-jp/mac-lookup/internal/ouidb"
)

// --- harness ----------------------------------------------------------------

// newServer returns an engine whose store is either absent or seeded with a
// small registry, plus the temp directory holding it.
func newServer(t *testing.T, seeded bool) (*engine.Engine, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		BaseURL:   "https://registry.invalid",
		StorePath: filepath.Join(dir, "ouidb.json"),
		TTL:       config.DefaultTTL,
	}
	if seeded {
		db := ouidb.New([]ouidb.Entry{
			{Registry: ouidb.RegistryMAL, Assignment: "286FB9", PrefixBits: 24, Organization: "Nokia Shanghai Bell Co., Ltd.", Address: "Shanghai CN"},
			{Registry: ouidb.RegistryMAL, Assignment: "8C1F64", PrefixBits: 24, Organization: ouidb.RegistryHeldOrganization},
			{Registry: ouidb.RegistryMAS, Assignment: "8C1F64AFA", PrefixBits: 36, Organization: "DATA ELECTRONIC DEVICES, INC"},
			{Registry: ouidb.RegistryCID, Assignment: "EA2701", PrefixBits: 24, Organization: "ACCE Technology Corp."},
		}, []ouidb.Source{{Registry: ouidb.RegistryMAL, URL: "https://registry.invalid/oui/oui.csv", Count: 2}}, 1753488000)

		f, err := os.Create(cfg.StorePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := ouidb.Serialize(f, db); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return engine.New(cfg, nil), dir
}

// --- protocol ---------------------------------------------------------------

func TestInitializeAdvertisesUsage(t *testing.T) {
	e, _ := newServer(t, false)
	cl := open(t, e)
	if name := cl.Server().Name; name != "mac-lookup" {
		t.Errorf("serverInfo.name = %v", name)
	}
	instructions := cl.Instructions()
	if instructions != Instructions {
		t.Errorf("instructions = %q, want the package's Instructions", instructions)
	}
	// The instructions are the only thing a client is guaranteed to read, so
	// the one dangerous misreading must be pre-empted there.
	for _, want := range []string{"get_usage", "vendor_lookup_applicable", "db_status"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions omit %q", want)
		}
	}
	if text, isErr := call(t, cl, ToolGetUsage, ""); isErr || text != usageMarkdown {
		t.Errorf("get_usage did not answer the manual (isErr=%v)", isErr)
	}
}

func TestToolsListCoversEveryTool(t *testing.T) {
	e, _ := newServer(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	list, err := open(t, e).ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	// The listing keeps toolsList's order (get_usage first).
	if got := strings.Join(names, ","); got != strings.Join([]string{ToolGetUsage, ToolLookupMAC, ToolSearchVendor, ToolUpdateDB, ToolDBStatus}, ",") {
		t.Errorf("tools = %s", got)
	}
}

// --- tools ------------------------------------------------------------------

// With no registry, the tools that read it are no_database, with today's
// message: a bare "no cache" is a dead end for an agent, so the recovery is
// named (ADR-0002).
func TestLookupMACWithoutCacheHints(t *testing.T) {
	e, _ := newServer(t, false)
	_, loadErr := e.LoadDB()
	cl := open(t, e)
	for _, tc := range [][2]string{{ToolLookupMAC, `{"mac":"28:6F:B9:12:34:56"}`}, {ToolSearchVendor, `{"query":"nokia"}`}, {ToolDBStatus, ``}} {
		te := toolErr(t, cl, tc[0], tc[1])
		if te.Code != CodeNoDatabase || te.Message != loadErr.Error()+"\nCall the update_db tool to download the IEEE registries." {
			t.Errorf("%s: %+v, want no_database pointing at %s", tc[0], te, ToolUpdateDB)
		}
	}
}

// A store that exists but cannot be read is database_error (ADR-0002).
func TestAnUnreadableStoreIsDatabaseError(t *testing.T) {
	e, _ := newServer(t, false)
	if err := os.WriteFile(e.Cfg.StorePath, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, loadErr := e.LoadDB()
	cl := open(t, e)
	for _, tc := range [][2]string{{ToolLookupMAC, `{"mac":"28:6F:B9:12:34:56"}`}, {ToolDBStatus, ``}} {
		if te := toolErr(t, cl, tc[0], tc[1]); te.Code != CodeDatabaseError || te.Message != loadErr.Error() {
			t.Errorf("%s: %+v, want database_error", tc[0], te)
		}
	}
}

// A download that fails with nothing cached is update_failed, with today's
// message, and no store is written (ADR-0002). With a cache, the engine keeps
// it and says so in the result instead.
func TestAFailedDownloadIsUpdateFailed(t *testing.T) {
	e, _ := newServer(t, false)
	e.Fetcher = failingFetcher{}
	te := toolErr(t, open(t, e), ToolUpdateDB, "")
	if te.Code != CodeUpdateFailed || !strings.HasPrefix(te.Message, "update failed: ") || !strings.Contains(te.Message, "MA-L") {
		t.Errorf("%+v", te)
	}
	if _, err := os.Stat(e.Cfg.StorePath); !os.IsNotExist(err) {
		t.Errorf("a failed update wrote a store (stat: %v)", err)
	}
}

// A call refused for its arguments does nothing: update_db with an unknown
// argument downloads nothing.
func TestARefusedCallDoesNothing(t *testing.T) {
	e, _ := newServer(t, true)
	cf := &countingFetcher{}
	e.Fetcher = cf
	if te := toolErr(t, open(t, e), ToolUpdateDB, `{"force":true}`); te.Code != mcptool.CodeInvalidArguments {
		t.Fatalf("%+v", te)
	}
	if cf.n != 0 {
		t.Errorf("a refused update_db fetched %d times", cf.n)
	}
}

// failingFetcher fails every download; countingFetcher counts them.
type failingFetcher struct{}

func (failingFetcher) Fetch(context.Context, string, ieee.Conditional) (*ieee.Response, error) {
	return nil, errors.New("registry unreachable")
}

type countingFetcher struct{ n int }

func (c *countingFetcher) Fetch(context.Context, string, ieee.Conditional) (*ieee.Response, error) {
	c.n++
	return nil, errors.New("not fetched in this test")
}

func TestLookupMACResolvesVendor(t *testing.T) {
	e, _ := newServer(t, true)
	text, isErr := call(t, open(t, e), ToolLookupMAC, `{"mac":"8c:1f:64:af:a0:01"}`)
	if isErr {
		t.Fatalf("isError = true: %s", text)
	}
	var entries []lookupEntry
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		t.Fatalf("result is not the documented array: %v (%s)", err, text)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	got := entries[0]
	if got.Vendor != "DATA ELECTRONIC DEVICES, INC" {
		t.Errorf("Vendor = %q", got.Vendor)
	}
	if !got.VendorLookupApplicable {
		t.Error("vendor_lookup_applicable = false for a universal unicast address")
	}
	if got.Match == nil || got.Match.PrefixBits != 36 {
		t.Error("the 36-bit assignment was not reported")
	}
}

func TestLookupMACLocallyAdministered(t *testing.T) {
	e, _ := newServer(t, true)
	text, _ := call(t, open(t, e), ToolLookupMAC, `{"mac":"DA:A1:19:12:34:56"}`)
	var entries []lookupEntry
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		t.Fatal(err)
	}
	got := entries[0]
	if got.VendorLookupApplicable {
		t.Error("vendor_lookup_applicable = true for a randomized MAC")
	}
	if got.Status != engine.StatusNotApplicable {
		t.Errorf("Status = %q, want %q", got.Status, engine.StatusNotApplicable)
	}
	// An agent reading only `vendor` would treat this like a miss. The note is
	// what tells it not to keep hunting for a device.
	if !strings.Contains(got.Note, "locally administered") {
		t.Errorf("Note = %q", got.Note)
	}
}

func TestLookupMACCIDMatchIsExplained(t *testing.T) {
	e, _ := newServer(t, true)
	text, _ := call(t, open(t, e), ToolLookupMAC, `{"mac":"EA:27:01:00:00:01"}`)
	var entries []lookupEntry
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		t.Fatal(err)
	}
	got := entries[0]
	// vendor is set and vendor_lookup_applicable is false at the same time.
	// Without the note an agent has no way to reconcile them.
	if got.Vendor != "ACCE Technology Corp." {
		t.Errorf("Vendor = %q, want the CID assignee", got.Vendor)
	}
	if got.VendorLookupApplicable {
		t.Error("vendor_lookup_applicable = true for a locally administered address")
	}
	if !strings.Contains(got.Note, "CID") {
		t.Errorf("Note = %q, want an explanation of the CID match", got.Note)
	}
}

func TestLookupMACSubdividedNeverNamesIEEE(t *testing.T) {
	e, _ := newServer(t, true)
	text, _ := call(t, open(t, e), ToolLookupMAC, `{"mac":"8C:1F:64:00:00:01"}`)
	var entries []lookupEntry
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		t.Fatal(err)
	}
	if entries[0].Vendor != "" {
		t.Errorf("Vendor = %q, want empty for a registry-held block", entries[0].Vendor)
	}
	if entries[0].Status != ouidb.MatchSubdivided {
		t.Errorf("Status = %q, want %q", entries[0].Status, ouidb.MatchSubdivided)
	}
}

func TestLookupMACBatchAndBadInput(t *testing.T) {
	e, _ := newServer(t, true)
	text, _ := call(t, open(t, e), ToolLookupMAC, `{"macs":["28:6F:B9:12:34:56","not-a-mac"]}`)
	var entries []lookupEntry
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	// One bad address must not discard the batch.
	if entries[0].Vendor == "" {
		t.Error("the valid address was not resolved")
	}
	if entries[1].Error == "" {
		t.Error("the invalid address carries no error")
	}
}

// Neither mac nor macs is a missing one-of argument (ADR-0002; mcptool's
// migration policy §2.2).
func TestLookupMACRequiresAnArgument(t *testing.T) {
	e, _ := newServer(t, true)
	cl := open(t, e)
	for _, args := range []string{`{}`, `{"mac":""}`, `{"macs":[]}`} {
		te := toolErr(t, cl, ToolLookupMAC, args)
		got, _ := te.Details["one_of"].([]any)
		if te.Code != mcptool.CodeMissingArgument || len(got) != 2 || got[0] != "mac" || got[1] != "macs" || te.Details["argument"] != nil ||
			te.Message != "provide 'mac' (string) or 'macs' (array of strings)" {
			t.Errorf("%s: %+v", args, te)
		}
	}
}

func TestSearchVendorReturnsMatchesInline(t *testing.T) {
	e, _ := newServer(t, true)
	text, isErr := call(t, open(t, e), ToolSearchVendor, `{"query":"nokia"}`)
	if isErr {
		t.Fatalf("isError = true: %s", text)
	}
	var out struct {
		Total   int              `json:"total"`
		HasMore bool             `json:"has_more"`
		Matches []map[string]any `json:"matches"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("result is not the documented object: %v (%s)", err, text)
	}
	if out.Total != 1 || len(out.Matches) != 1 || out.HasMore {
		t.Errorf("total=%d matches=%d has_more=%v, want 1/1/false", out.Total, len(out.Matches), out.HasMore)
	}
	if out.Matches[0]["organization"] != "Nokia Shanghai Bell Co., Ltd." {
		t.Errorf("match lacks the organization: %v", out.Matches[0])
	}
	// No path may survive: the caller may have no filesystem to read it with.
	for _, gone := range []string{"matches_file", "workspace", "truncated"} {
		if strings.Contains(text, gone) {
			t.Errorf("result still carries %q — file mediation was not removed: %s", gone, text)
		}
	}
}

// Paging is what replaced the file: every match must be reachable, and a page
// must never read as the complete answer.
func TestSearchVendorPagingReachesEveryMatch(t *testing.T) {
	e, _ := newServer(t, true)
	first, _ := call(t, open(t, e), ToolSearchVendor, `{"query":"e","limit":1}`)
	var page struct {
		Total   int              `json:"total"`
		HasMore bool             `json:"has_more"`
		Matches []map[string]any `json:"matches"`
	}
	if err := json.Unmarshal([]byte(first), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total <= 1 || len(page.Matches) != 1 || !page.HasMore {
		t.Fatalf("first page: total=%d matches=%d has_more=%v", page.Total, len(page.Matches), page.HasMore)
	}
	total := page.Total

	seen := map[string]bool{}
	for offset := 0; offset <= total; offset++ {
		req := fmt.Sprintf(`{"query":"e","limit":1,"offset":%d}`, offset)
		text, _ := call(t, open(t, e), ToolSearchVendor, req)
		var p struct {
			HasMore bool             `json:"has_more"`
			Matches []map[string]any `json:"matches"`
		}
		if err := json.Unmarshal([]byte(text), &p); err != nil {
			t.Fatalf("offset %d: %v (%s)", offset, err, text)
		}
		for _, m := range p.Matches {
			seen[m["assignment"].(string)] = true
		}
		if offset == total && p.HasMore {
			t.Errorf("has_more is still true past the end (offset %d)", offset)
		}
	}
	if len(seen) != total {
		t.Errorf("paging reached %d of %d matches", len(seen), total)
	}
}

// query is required: left out or null it is missing_argument (mcptool), and
// empty or blank it is invalid_arguments, both naming it (ADR-0002).
func TestSearchVendorRequiresAQuery(t *testing.T) {
	e, _ := newServer(t, true)
	cl := open(t, e)
	for _, args := range []string{`{}`, `{"query":null}`, `{"limit":5}`} {
		if te := toolErr(t, cl, ToolSearchVendor, args); te.Code != mcptool.CodeMissingArgument || te.Details["argument"] != "query" {
			t.Errorf("%s: %+v, want missing_argument naming query", args, te)
		}
	}
	for _, args := range []string{`{"query":""}`, `{"query":"  "}`} {
		if te := toolErr(t, cl, ToolSearchVendor, args); te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != "query" ||
			te.Message != "provide 'query' (a substring of the registrant name)" {
			t.Errorf("%s: %+v, want invalid_arguments naming query", args, te)
		}
	}
}

func TestDBStatus(t *testing.T) {
	e, _ := newServer(t, true)
	text, isErr := call(t, open(t, e), ToolDBStatus, "")
	if isErr {
		t.Fatalf("isError = true: %s", text)
	}
	var out struct {
		Assignments int            `json:"assignments"`
		Registries  map[string]int `json:"registries"`
		Stale       bool           `json:"stale"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if out.Assignments != 4 {
		t.Errorf("assignments = %d, want 4", out.Assignments)
	}
	if out.Registries["MA-S"] != 1 {
		t.Errorf("registries = %v", out.Registries)
	}
}
