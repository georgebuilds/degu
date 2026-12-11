package api

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/georgebuilds/degu/internal/db"
)

// openTempDB creates an empty SQLite DB in t.TempDir() with the same dir
// returned as `root`, so the legacy importer reads <root>/index.json and
// writes to <root>/degu.db.
func openTempDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	root := t.TempDir()
	d, err := db.Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return root, d
}

func TestLegacyIndexStatus_Unavailable(t *testing.T) {
	root, d := openTempDB(t)
	srv := httptest.NewServer(LegacyIndexStatusHandler(root, d))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/legacy-index/status")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got db.LegacyIndexStatus
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Available {
		t.Errorf("got Available=true; want false (no index.json)")
	}
}

func TestLegacyIndexStatus_Available(t *testing.T) {
	root, d := openTempDB(t)
	if err := os.WriteFile(filepath.Join(root, "index.json"),
		[]byte(`{"a.jpg":["t"],"b.jpg":["t"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(LegacyIndexStatusHandler(root, d))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/legacy-index/status")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got db.LegacyIndexStatus
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !got.Available || got.EntryCount != 2 {
		t.Errorf("got %+v; want Available=true EntryCount=2", got)
	}
}

func TestLegacyIndexImport_Streams(t *testing.T) {
	root, d := openTempDB(t)

	// Real file at a.jpg, fake reference to missing/b.jpg in the JSON.
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.json"),
		[]byte(`{"a.jpg":["t1","t2"],"missing/b.jpg":["t1"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(LegacyIndexImportHandler(root, d))
	defer srv.Close()

	res, err := srv.Client().Post(srv.URL+"/api/legacy-index/import", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type: got %q, want text/event-stream", ct)
	}

	var events []legacyImportEvent
	scanner := bufio.NewScanner(res.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		var ev legacyImportEvent
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			t.Fatalf("decode event %q: %v", payload, err)
		}
		events = append(events, ev)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}

	if len(events) == 0 {
		t.Fatal("no events received")
	}
	last := events[len(events)-1]
	if last.Type != "result" {
		t.Fatalf("last event type = %q, want result; events=%+v", last.Type, events)
	}
	if last.Result.Imported != 1 {
		t.Errorf("Imported = %d, want 1", last.Result.Imported)
	}
	if len(last.Result.Missing) != 1 || last.Result.Missing[0] != "missing/b.jpg" {
		t.Errorf("Missing = %v, want [missing/b.jpg]", last.Result.Missing)
	}

	// JSON should be removed.
	if _, err := os.Stat(filepath.Join(root, "index.json")); !os.IsNotExist(err) {
		t.Errorf("index.json should have been removed; stat err=%v", err)
	}
}

func TestLegacyIndexImport_RefusesPopulatedDB(t *testing.T) {
	root, d := openTempDB(t)
	if err := db.SaveTagState(context.Background(), d, &db.TagState{
		Tags:         map[string][]string{"x.jpg": {"t"}},
		VideoLoops:   map[string][]db.VideoLoop{},
		TagCreatedAt: map[string]string{},
		LastReviewed: map[string]string{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.json"),
		[]byte(`{"a.jpg":["t"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(LegacyIndexImportHandler(root, d))
	defer srv.Close()

	res, err := srv.Client().Post(srv.URL+"/api/legacy-index/import", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// The handler writes 200 then streams an error event; that's the
		// design (the connection is already upgraded to SSE before the
		// refusal kicks in).
		t.Errorf("status = %d, want 200 (errors arrive via SSE)", res.StatusCode)
	}
	scanner := bufio.NewScanner(res.Body)
	var sawError bool
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev legacyImportEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == "error" {
			sawError = true
		}
	}
	if !sawError {
		t.Errorf("expected an error event when DB is populated")
	}
}

func TestLegacyIndexImport_PreservesMetadataForUntaggedFiles(t *testing.T) {
	root, d := openTempDB(t)
	for _, name := range []string{"loop.mp4", "reviewed.jpg"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const reviewDate = "2026-01-01T00:00:00Z"
	const payload = `{"__degu":{
		"videoLoops": {
			"loop.mp4":[{"id":"intro","startSec":1,"endSec":2},{"id":"middle","startSec":2,"endSec":3}],
			"./loop.mp4":[{"id":"intro","startSec":1,"endSec":2},{"id":"outro","startSec":3,"endSec":4}],
			"missing.mp4":[{"id":"gone","startSec":1,"endSec":2}]
		},
		"lastReviewed":{"reviewed.jpg":"` + reviewDate + `","loop.mp4":"` + reviewDate + `"}
	}}`
	if err := os.WriteFile(filepath.Join(root, "index.json"), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	status, err := db.ProbeLegacyIndex(ctx, d, root)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Available || status.EntryCount != 3 {
		t.Errorf("status = %+v; want three distinct metadata paths", status)
	}
	result, err := db.ImportLegacyIndex(ctx, d, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 2 || len(result.Missing) != 1 || result.Missing[0] != "missing.mp4" {
		t.Errorf("result = %+v; want two imported paths and missing.mp4", result)
	}
	state, err := db.LoadTagState(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	loops := state.VideoLoops["loop.mp4"]
	loopIDs := make(map[string]bool)
	for _, loop := range loops {
		loopIDs[loop.ID] = true
	}
	if len(state.Tags) != 0 || len(state.VideoLoops) != 1 || len(loops) != 3 ||
		!loopIDs["intro"] || !loopIDs["middle"] || !loopIDs["outro"] {
		t.Errorf("unexpected tags or loops: %+v", state)
	}
	if state.LastReviewed["reviewed.jpg"] != reviewDate || state.LastReviewed["loop.mp4"] != reviewDate {
		t.Errorf("unexpected review dates: %v", state.LastReviewed)
	}
}

// nonFlushingResponseWriter wraps httptest.ResponseRecorder without exposing
// http.Flusher, matching Wails' AssetServer contentTypeSniffer wrapper.
type nonFlushingResponseWriter struct {
	rec *httptest.ResponseRecorder
}

func (n *nonFlushingResponseWriter) Header() http.Header         { return n.rec.Header() }
func (n *nonFlushingResponseWriter) Write(b []byte) (int, error) { return n.rec.Write(b) }
func (n *nonFlushingResponseWriter) WriteHeader(code int)        { n.rec.WriteHeader(code) }

func TestLegacyIndexImport_WorksWithoutFlusher(t *testing.T) {
	root, d := openTempDB(t)
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.json"),
		[]byte(`{"a.jpg":["t1"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	nw := &nonFlushingResponseWriter{rec: rec}
	req := httptest.NewRequest(http.MethodPost, "/api/legacy-index/import", nil)
	LegacyIndexImportHandler(root, d).ServeHTTP(nw, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"type":"result"`) || !strings.Contains(rec.Body.String(), `"imported":1`) {
		t.Fatalf("unexpected SSE body: %s", rec.Body.String())
	}
}
