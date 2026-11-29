// Package mcp serves mac-lookup's cached IEEE registries as Model Context
// Protocol tools over stdio. The protocol — both eras, framing, versions,
// cancellation — is nlink-jp/mcp's (organization ADR-030, ADR-0001); the tool
// conventions — argument decoding, structured errors, results, serving — are
// nlink-jp/mcptool's (organization ADR-031, ADR-0002). This package holds the
// tools, their schemas, their error codes and the registry cache.
package mcp

import (
	"os"
	"time"

	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/mac-lookup/internal/engine"
	"github.com/nlink-jp/mac-lookup/internal/ouidb"
)

// server holds the engine and a modtime-keyed registry cache so repeated tool
// calls do not reparse the store, while still picking up update_db changes.
// The cache has no lock: the server runs one call at a time (Workers 1, the
// mcptool default).
type server struct {
	e     *engine.Engine
	db    *ouidb.DB
	dbMod time.Time
}

// New returns the MCP server for e, its tools registered in their listed
// order. Serve it with mcptool/serve's Run.
func New(e *engine.Engine, version string) (*mcptool.Server, error) {
	s := &server{e: e}
	ms, err := mcptool.New(mcptool.Info{Name: "mac-lookup", Version: version, Instructions: Instructions}, mcptool.Options{})
	if err != nil {
		return nil, err
	}
	if err := s.register(ms); err != nil {
		return nil, err
	}
	return ms, nil
}

// database returns the cached registry, reloading it when the store changed on
// disk (for example after update_db).
func (s *server) database() (*ouidb.DB, error) {
	fi, err := os.Stat(s.e.Cfg.StorePath)
	if err != nil {
		// Fall through to LoadDB so the caller gets the wrapped ErrNoDB message.
		return s.e.LoadDB()
	}
	if s.db != nil && fi.ModTime().Equal(s.dbMod) {
		return s.db, nil
	}
	db, err := s.e.LoadDB()
	if err != nil {
		return nil, err
	}
	s.db, s.dbMod = db, fi.ModTime()
	return db, nil
}
