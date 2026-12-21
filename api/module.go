package api

import (
	"encoding/json"
	"net/http"

	"github.com/jp2195/netkit/buildinfo"
	"github.com/jp2195/vantage/webui"
)

// ModuleID is this module's identifier in GET /v1/module. Other programs
// hold the string -- they list this daemon under it and draw links to it
// only while the answer matches -- so it does not change.
const ModuleID = "routing"

const (
	// apiBase is the prefix of every path in the contract.
	apiBase = "/v1"
	// uiEntry is where the embedded UI starts: uiFallback serves it at
	// every path outside /v1.
	uiEntry = "/"
)

// WireModule is the discovery document GET /v1/module answers with. It is
// deliberately not wrapped in Envelope: a caller identifies a module by a
// top-level id, before it knows which module's conventions apply.
type WireModule struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Version      string   `json:"version"`
	APIBase      string   `json:"api_base"`
	UIEntry      *string  `json:"ui_entry"`
	Capabilities []string `json:"capabilities"`
}

// newWireModule builds the document for a build of the given version, with
// or without a UI compiled in.
func newWireModule(version string, hasUI bool) WireModule {
	m := WireModule{
		ID:           ModuleID,
		Title:        "Routing",
		Version:      version,
		APIBase:      apiBase,
		Capabilities: []string{},
	}
	if hasUI {
		m.UIEntry = new(uiEntry)
	}
	return m
}

// handleModule answers GET /v1/module, from the binary alone: a module is
// present whether or not its database is answering.
func (s *Server) handleModule(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(newWireModule(buildinfo.Version, webui.Present())); err != nil {
		s.logger.Error("encoding module", "err", err)
	}
}
