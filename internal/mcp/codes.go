package mcp

// The codes of mac-lookup's tool errors (ADR-0002), beside mcptool's own
// invalid_arguments, missing_argument and internal_error. usage.md's recovery
// table lists every one; usage_test.go pins that.
const (
	CodeNoDatabase    = "no_database"    // the registries have not been downloaded
	CodeDatabaseError = "database_error" // the store exists but cannot be read
	CodeUpdateFailed  = "update_failed"  // update_db could not fetch or rebuild
)
