package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/jp2195/netkit/buildinfo"
	"github.com/jp2195/vantage/webui"
)

// getModule asks srv for its discovery document with testToken, and fails
// the test on anything but a 200.
func getModule(t *testing.T, srv *Server) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/module", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return doc
}

// TestModuleNamesItselfAtTheTopLevel. Another module confirms this one by
// reading `id` off the top of the document and comparing it to "routing",
// so wrapping the document in the {data, meta} envelope, or renaming the
// id, would hide every link to this daemon with no error on either side.
//
// The id is written out here rather than taken from ModuleID, because the
// string is what other programs hold.
func TestModuleNamesItselfAtTheTopLevel(t *testing.T) {
	was := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = was })
	buildinfo.Version = "v9.8.7-test"

	doc := getModule(t, newTestServerNoDB(t, testToken))
	for key, want := range map[string]string{
		"id":       "routing",
		"title":    "Routing",
		"version":  "v9.8.7-test",
		"api_base": "/v1",
	} {
		if doc[key] != want {
			t.Errorf("%s = %v, want %q", key, doc[key], want)
		}
	}
	// An array, never null: "no optional features" is a claim, and null
	// would read as not knowing.
	if caps, ok := doc["capabilities"].([]any); !ok || len(caps) != 0 {
		t.Errorf("capabilities = %#v, want an empty array", doc["capabilities"])
	}
}

// TestModuleUIEntryFollowsTheBuild covers both kinds of binary by swapping
// the embedded file system, since any one checkout has only one of them.
func TestModuleUIEntryFollowsTheBuild(t *testing.T) {
	was := webui.FS
	t.Cleanup(func() { webui.FS = was })

	webui.FS = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html></html>")}}
	if got := getModule(t, newTestServerNoDB(t, testToken))["ui_entry"]; got != "/" {
		t.Errorf("with a UI built in, ui_entry = %v, want /", got)
	}

	webui.FS = fstest.MapFS{}
	doc := getModule(t, newTestServerNoDB(t, testToken))
	if got, present := doc["ui_entry"]; !present || got != nil {
		t.Errorf("with no UI built in, ui_entry = %v (present %v), want an explicit null", got, present)
	}
}
