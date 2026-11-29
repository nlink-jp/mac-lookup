package mcp

import (
	"testing"

	"github.com/nlink-jp/mcptool"
)

// Org ADR-021 §4, now enforced by mcptool (ADR-0002): every tool refuses an
// argument it does not declare, naming it, before it reads the registry or
// downloads anything. A misspelt `offset` would otherwise hand back the first
// page again and again.
func TestUnknownArgumentIsRefusedByName(t *testing.T) {
	cases := []struct {
		tool  string
		args  string
		field string
	}{
		{ToolLookupMAC, `{"mac":"286FB9000001","verbose":true}`, "verbose"},
		{ToolLookupMAC, `{"mac_":"286FB9000001"}`, "mac_"},
		{ToolSearchVendor, `{"query":"Nokia","offest":50}`, "offest"},
		{ToolSearchVendor, `{"query":"Nokia","max":10}`, "max"},
		{ToolDBStatus, `{"verbose":true}`, "verbose"},
		{ToolUpdateDB, `{"force":true}`, "force"},
		{ToolGetUsage, `{"topic":"registries"}`, "topic"},
		// The schema names are lower case; another case is another name.
		{ToolLookupMAC, `{"MAC":"286FB9000001"}`, "MAC"},
		{ToolSearchVendor, `{"query":"Nokia","Limit":1}`, "Limit"},
	}
	for _, tc := range cases {
		t.Run(tc.tool+"/"+tc.field, func(t *testing.T) {
			e, _ := newServer(t, true)
			te := toolErr(t, open(t, e), tc.tool, tc.args)
			if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != tc.field {
				t.Errorf("%s: %+v, want invalid_arguments naming %q", tc.tool, te, tc.field)
			}
		})
	}
}

// A wrong-typed argument is refused as malformed — not answered as if it were
// absent ("provide 'mac'" would be the wrong answer to a call that did
// provide it).
func TestMalformedArgumentsAreRefused(t *testing.T) {
	cases := []struct {
		name, tool, args, argument string
	}{
		{"number for string", ToolLookupMAC, `{"mac":1}`, "mac"},
		{"string for array", ToolLookupMAC, `{"macs":"286FB9000001"}`, "macs"},
		{"string for integer", ToolSearchVendor, `{"query":"Nokia","limit":"all"}`, "limit"},
		{"number for string", ToolSearchVendor, `{"query":7}`, "query"},
	}
	for _, tc := range cases {
		t.Run(tc.tool+"/"+tc.name, func(t *testing.T) {
			e, _ := newServer(t, true)
			te := toolErr(t, open(t, e), tc.tool, tc.args)
			if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != tc.argument {
				t.Errorf("%s: %+v, want invalid_arguments naming %q", tc.tool, te, tc.argument)
			}
		})
	}
}

// Strict decoding must not turn a legitimately argument-less call into an
// error.
func TestOmittedArgumentsStillMeanNone(t *testing.T) {
	for _, args := range []string{``, `{}`, `null`} {
		e, _ := newServer(t, true)
		if text, isErr := call(t, open(t, e), ToolDBStatus, args); isErr {
			t.Errorf("db_status with arguments %q was refused: %s", args, text)
		}
	}
}
