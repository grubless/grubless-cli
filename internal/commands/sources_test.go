package commands

import (
	"errors"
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

// One source the server refuses doesn't leave the rest unsynced: the run
// queues the others, names the one that failed, and exits non-zero.
func TestSyncAllContinuesPastAFailure(t *testing.T) {
	var synced []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/entities":
			fmt.Fprintf(w, `[{"id":%q,"name":"Acme Trading Pty Ltd","entityType":"company","role":"owner"}]`, entityID)
		case r.URL.Path == "/entities/"+entityID+"/sources":
			fmt.Fprint(w, `[
				{"id":"s1","label":"Kraken","sourceType":"exchange_api","syncEnabled":true},
				{"id":"s2","label":"broken","sourceType":"on_chain","syncEnabled":true},
				{"id":"s3","label":"wallet","sourceType":"on_chain","syncEnabled":true}]`)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/sync"):
			id := strings.Split(r.URL.Path, "/")[2]
			synced = append(synced, id)
			if id == "s2" {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"The wallet address is no longer valid."}`)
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
	stdout, stderr := capture(t, func() {
		code, err = SourcesSync(client.New(srv.URL, "grb_test"), SyncOptions{Scope: Scope{Entity: "acme", JSON: true}, All: true})
	})
	if err != nil || code != output.Failure {
		t.Fatalf("code %d, err %v; want exit %d with no error", code, err, output.Failure)
	}
	if strings.Join(synced, ",") != "s1,s2,s3" {
		t.Errorf("synced %v, want every source tried", synced)
	}
	if !strings.Contains(stderr, "broken: The wallet address is no longer valid.") {
		t.Errorf("the failure should name the source and the server's reason: %s", stderr)
	}
	for _, want := range []string{`"status": "queued"`, `"label": "wallet"`, `"failed"`, `"error": "The wallet address is no longer valid."`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--json should include %s:\n%s", want, stdout)
		}
	}
}

// A refused token refuses every source, so the run stops at the first.
func TestSyncAllStopsOnAuthFailure(t *testing.T) {
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/entities":
			fmt.Fprintf(w, `[{"id":%q,"name":"Acme Trading Pty Ltd","entityType":"company","role":"owner"}]`, entityID)
		case r.URL.Path == "/entities/"+entityID+"/sources":
			fmt.Fprint(w, `[{"id":"s1","label":"a","sourceType":"on_chain","syncEnabled":true},{"id":"s2","label":"b","sourceType":"on_chain","syncEnabled":true}]`)
		default:
			posts++
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":"Unauthorized"}`)
		}
	}))
	defer srv.Close()
	var err error
	capture(t, func() {
		_, err = SourcesSync(client.New(srv.URL, "grb_test"), SyncOptions{Scope: Scope{Entity: "acme"}, All: true})
	})
	var cli *output.CliError
	if !errors.As(err, &cli) || cli.ExitCode != output.AuthFailure || posts != 1 {
		t.Errorf("err %v after %d posts; want an auth failure after one", err, posts)
	}
}

func TestSourcesListShowsTypeLabel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/entities":
			fmt.Fprintf(w, `[{"id":%q,"name":"Acme Trading Pty Ltd","entityType":"company","role":"owner"}]`, entityID)
		case "/entities/" + entityID + "/sources":
			fmt.Fprint(w, `[
				{"id":"s1","label":"Phantom","adapterKey":"solana_helius","adapterLabel":"Solana wallet","syncEnabled":true,"syncStatus":"idle"},
				{"id":"s2","label":"Older","adapterKey":"kraken","syncEnabled":true,"syncStatus":"idle"}]`)
		}
	}))
	defer srv.Close()
	stdout, _ := capture(t, func() {
		_, _ = SourcesList(client.New(srv.URL, "grb_test"), Scope{Entity: "acme"})
	})
	if !strings.Contains(stdout, "TYPE") || !strings.Contains(stdout, "Solana wallet") || strings.Contains(stdout, "solana_helius") {
		t.Errorf("the type should be the API's label:\n%s", stdout)
	}
	if !strings.Contains(stdout, "kraken") {
		t.Errorf("a server without adapterLabel falls back to the key:\n%s", stdout)
	}
}

func TestHoldingsUnrealisedColumn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/entities":
			fmt.Fprintf(w, `[{"id":%q,"name":"Acme Trading Pty Ltd","entityType":"company","role":"owner"}]`, entityID)
		case "/entities/" + entityID + "/holdings":
			fmt.Fprint(w, `[
				{"assetId":"a","symbol":"SOL","quantity":"10","value":"2500","costBasis":"2000","unrealizedPL":"500"},
				{"assetId":"b","symbol":"ETH","quantity":"1","value":"3000","costBasis":"4000","unrealizedPL":"-1000"},
				{"assetId":"c","symbol":"FOO","quantity":"5","value":null,"costBasis":null,"unrealizedPL":null}]`)
		}
	}))
	defer srv.Close()
	stdout, _ := capture(t, func() {
		_, _ = Holdings(client.New(srv.URL, "grb_test"), Scope{Entity: "acme"})
	})
	for _, want := range []string{"UNREALISED", "+500.00 (+25.0%)", "-1,000.00 (-25.0%)"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("holdings should show %q:\n%s", want, stdout)
		}
	}
}
