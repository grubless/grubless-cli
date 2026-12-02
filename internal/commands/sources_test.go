package commands

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/grubless/grubless-cli/internal/client"
	"github.com/grubless/grubless-cli/internal/output"
)

// `sources sync --all` leaves out an uploaded file: the server answers a
// sync of one with a 400 ("there is nothing to sync"), which stopped the
// whole run before the sources after it were queued.
func TestSyncAllSkipsFileImports(t *testing.T) {
	var mu sync.Mutex
	var synced []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/entities":
			fmt.Fprintf(w, `[{"id":%q,"name":"Acme Trading Pty Ltd","entityType":"company","role":"owner"}]`, entityID)
		case r.URL.Path == "/entities/"+entityID+"/sources":
			fmt.Fprint(w, `[
				{"id":"s1","label":"Kraken","sourceType":"exchange_api","syncEnabled":true},
				{"id":"s2","label":"trades.csv","sourceType":"csv_import","syncEnabled":true},
				{"id":"s3","label":"paused","sourceType":"on_chain","syncEnabled":false},
				{"id":"s4","label":"wallet","sourceType":"on_chain","syncEnabled":true}]`)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/sync"):
			id := strings.Split(r.URL.Path, "/")[2]
			mu.Lock()
			synced = append(synced, id)
			mu.Unlock()
			if id == "s2" {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"This source is a file import, so there is nothing to sync."}`)
				return
			}
			w.WriteHeader(202)
			fmt.Fprint(w, `{"status":"queued"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	var code int
	var err error
	_, stderr := capture(t, func() {
		code, err = SourcesSync(client.New(srv.URL, "grb_test"), SyncOptions{Scope: Scope{Entity: "acme"}, All: true})
	})
	if err != nil || code != output.Ok {
		t.Fatalf("code %d, err %v", code, err)
	}
	if strings.Join(synced, ",") != "s1,s4" {
		t.Errorf("synced %v, want the enabled sources that aren't file imports", synced)
	}
	if strings.Contains(stderr, "trades.csv") {
		t.Errorf("the file import shouldn't be reported as queued: %s", stderr)
	}
}
