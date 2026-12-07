package api

import (
	"bytes"
	"context"
	"net/http"
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/georgebuilds/degu/internal/db"
)

// moveTestDB opens a degu.db under root and registers cleanup.
func moveTestDB(t *testing.T, root string) *sql.DB {
	t.Helper()
	d, err := db.Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestMoveRejectsMalformedJSON(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	body := bytes.NewBufferString(`{"from":"a.jpg",`) // truncated
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move", body)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", res.StatusCode)
	}
}

func TestMoveRejectsUnknownFields(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	body := bytes.NewBufferString(`{"from":"a.jpg","to":"b.jpg","extra":1}`)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move", body)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400 (unknown field)", res.StatusCode)
	}
}

func TestMoveMissingFields(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	cases := []string{
		`{"from":"","to":"b.jpg"}`,
		`{"from":"a.jpg","to":""}`,
	}
	for _, c := range cases {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move", bytes.NewBufferString(c))
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			t.Errorf("%s: expected non-200", c)
		}
	}
}

func TestMoveFromEqualsTo(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move",
		bytes.NewBufferString(`{"from":"a.jpg","to":"a.jpg"}`))
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		t.Errorf("from==to should be rejected, got 200")
	}
}

func TestMoveNonExistentSourceIsNotFound(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move",
		bytes.NewBufferString(`{"from":"ghost.jpg","to":"there.jpg"}`))
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", res.StatusCode)
	}
}

func TestMoveTraversalIsForbidden(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move",
		bytes.NewBufferString(`{"from":"a.jpg","to":"../escape.jpg"}`))
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("status: got %d, want 403", res.StatusCode)
	}
}

func TestMoveBatchDuplicateFrom(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	body := bytes.NewBufferString(`{"moves":[
		{"from":"a.jpg","to":"x.jpg"},
		{"from":"a.jpg","to":"y.jpg"}
	]}`)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move/batch", body)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		t.Errorf("duplicate from in batch should be rejected, got 200")
	}
}

func TestMoveBatchSuccess(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.jpg"), []byte("B"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveTagState(context.Background(), d, &db.TagState{
		Tags: map[string][]string{"a.jpg": {"t1"}},
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	body := bytes.NewBufferString(`{"moves":[
		{"from":"a.jpg","to":"a2.jpg"},
		{"from":"b.jpg","to":"b2.jpg"}
	]}`)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move/batch", body)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", res.StatusCode)
	}
	for _, name := range []string{"a2.jpg", "b2.jpg"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("%s missing after batch move: %v", name, err)
		}
	}
	state, err := db.LoadTagState(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Tags["a2.jpg"]; len(got) != 1 || got[0] != "t1" {
		t.Errorf("tags didn't follow batch rename: %v", state.Tags)
	}
}

func TestMoveBatchRejectsMalformedJSON(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move/batch",
		bytes.NewBufferString(`{not json`))
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", res.StatusCode)
	}
}

func TestRenameNoOverwriteRefusesExisting(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "from.jpg")
	to := filepath.Join(root, "to.jpg")
	if err := os.WriteFile(from, []byte("F"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("T"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := renameNoOverwrite(from, to); err == nil {
		t.Errorf("expected error renaming over existing dest")
	}
	// Originals untouched.
	if b, _ := os.ReadFile(to); string(b) != "T" {
		t.Errorf("dest was clobbered: %q", b)
	}
}

func TestRenameNoOverwriteSucceeds(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "from.jpg")
	to := filepath.Join(root, "to.jpg")
	if err := os.WriteFile(from, []byte("F"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := renameNoOverwrite(from, to); err != nil {
		t.Fatalf("renameNoOverwrite: %v", err)
	}
	if b, _ := os.ReadFile(to); string(b) != "F" {
		t.Errorf("dest contents: got %q, want F", b)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Errorf("source should be gone")
	}
}

func TestMoveDBBeginTxFailureIsServerError(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	d.Close() // closed handle: BeginTx will fail.

	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move",
		bytes.NewBufferString(`{"from":"a.jpg","to":"a2.jpg"}`))
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError {
		t.Errorf("status: got %d, want 500 (closed DB)", res.StatusCode)
	}
	// The rename must not have happened since the tx couldn't begin.
	if _, err := os.Stat(filepath.Join(root, "a.jpg")); err != nil {
		t.Errorf("source should be intact when tx fails to begin: %v", err)
	}
}

func TestItoa(t *testing.T) {
	cases := map[int]string{
		0: "0", 1: "1", 9: "9", 10: "10", 255: "255",
		-1: "-1", -42: "-42",
	}
	for in, want := range cases {
		if got := itoa(in); got != want {
			t.Errorf("itoa(%d): got %q, want %q", in, got, want)
		}
	}
}

func TestMoveRejectsReservedHiddenAndNonMediaPaths(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	for _, name := range []string{"a.jpg", ".env", "index.json", "note.txt", "config.json"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	cases := []struct {
		name string
		body string
	}{
		{"move degu.db", `{"from":"degu.db","to":"stolen.jpg"}`},
		{"move into degu.db", `{"from":"a.jpg","to":"degu.db"}`},
		{"move index.json", `{"from":"index.json","to":"a2.jpg"}`},
		{"move into index.json", `{"from":"a.jpg","to":"index.json"}`},
		{"move .env", `{"from":".env","to":"env.jpg"}`},
		{"move into .env", `{"from":"a.jpg","to":".env"}`},
		{"move non-media txt", `{"from":"note.txt","to":"note2.txt"}`},
		{"move non-media json", `{"from":"config.json","to":"config2.json"}`},
		{"rename media to non-media", `{"from":"a.jpg","to":"a.json"}`},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move", bytes.NewBufferString(tc.body))
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", tc.name, res.StatusCode)
		}
	}
}

func TestMoveUpdatesFaceRegionsForFilesAndFolders(t *testing.T) {
	root := t.TempDir()
	d := moveTestDB(t, root)
	ctx := context.Background()

	if err := os.WriteFile(filepath.Join(root, "solo.jpg"), []byte("S"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Include a non-ASCII directory name to verify rune-safe SQLite substr.
	if err := os.MkdirAll(filepath.Join(root, "café_trip"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "café_trip", "group.jpg"), []byte("G"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "caféxtrip"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "caféxtrip", "other.jpg"), []byte("O"), 0o644); err != nil {
		t.Fatal(err)
	}

	person, err := db.CreatePerson(ctx, d, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateFaceRegion(ctx, d, db.FaceRegion{
		RelPath:  "solo.jpg",
		PersonID: &person.ID,
		Source:   "manual",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateFaceRegion(ctx, d, db.FaceRegion{
		RelPath:  "café_trip/group.jpg",
		PersonID: &person.ID,
		Source:   "manual",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateFaceRegion(ctx, d, db.FaceRegion{
		RelPath:  "caféxtrip/other.jpg",
		PersonID: &person.ID,
		Source:   "manual",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveTagState(ctx, d, &db.TagState{
		Tags: map[string][]string{
			"café_trip/group.jpg": {"vacation"},
			"caféxtrip/other.jpg": {"untouched"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(MoveHandler(root, d))
	defer srv.Close()

	// 1. Single file rename updates face_region.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/move",
		bytes.NewBufferString(`{"from":"solo.jpg","to":"solo-renamed.jpg"}`))
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("file move status: got %d, want 200", res.StatusCode)
	}
	oldFaces, err := db.ListFaceRegions(ctx, d, "solo.jpg")
	if err != nil || len(oldFaces) != 0 {
		t.Errorf("old face regions should be empty: %v (err=%v)", oldFaces, err)
	}
	newFaces, err := db.ListFaceRegions(ctx, d, "solo-renamed.jpg")
	if err != nil || len(newFaces) != 1 {
		t.Errorf("new face regions: got %v (err=%v), want 1", newFaces, err)
	}

	// 2. Folder rename updates tags and face_region for nested files without touching siblings.
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/move",
		bytes.NewBufferString(`{"from":"café_trip","to":"summer"}`))
	res, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("folder move status: got %d, want 200", res.StatusCode)
	}
	movedFaces, err := db.ListFaceRegions(ctx, d, "summer/group.jpg")
	if err != nil || len(movedFaces) != 1 {
		t.Errorf("moved folder face regions: got %v (err=%v), want 1", movedFaces, err)
	}
	siblingFaces, err := db.ListFaceRegions(ctx, d, "caféxtrip/other.jpg")
	if err != nil || len(siblingFaces) != 1 {
		t.Errorf("sibling folder face regions should be untouched: got %v (err=%v)", siblingFaces, err)
	}
	state, err := db.LoadTagState(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Tags["summer/group.jpg"]; len(got) != 1 || got[0] != "vacation" {
		t.Errorf("folder move tags: got %v", state.Tags)
	}
	if got := state.Tags["caféxtrip/other.jpg"]; len(got) != 1 || got[0] != "untouched" {
		t.Errorf("sibling folder tags altered: got %v", state.Tags)
	}
}

func TestIsDirSelfMoveCaseInsensitive(t *testing.T) {
	from := filepath.Join("root", "Photos")
	caseOnly := filepath.Join("root", "photos")
	intoSameCase := filepath.Join("root", "Photos", "sub")
	intoDiffCase := filepath.Join("root", "photos", "sub")
	sibling := filepath.Join("root", "Photos2", "sub")

	if isDirSelfMove(from, caseOnly, true) {
		t.Error("case-only directory rename Photos -> photos must not be rejected as self-move")
	}
	if !isDirSelfMove(from, intoSameCase, false) {
		t.Error("expected same-case self-move to be detected")
	}
	if isDirSelfMove(from, intoDiffCase, false) {
		t.Error("case-sensitive check should treat Photos vs photos as distinct")
	}
	if !isDirSelfMove(from, intoDiffCase, true) {
		t.Error("case-insensitive check should reject Photos -> photos/sub")
	}
	if isDirSelfMove(from, sibling, true) {
		t.Error("sibling prefix Photos2 should not be treated as self-move")
	}
}

func TestRenameCaseOnlyTwoStep(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "IMG_001.JPG")
	to := filepath.Join(dir, "img_001.jpg")
	if err := os.WriteFile(from, []byte("jpeg-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := renameCaseOnly(from, to); err != nil {
		t.Fatalf("renameCaseOnly: %v", err)
	}
	got, err := os.ReadFile(to)
	if err != nil {
		t.Fatalf("read renamed target: %v", err)
	}
	if string(got) != "jpeg-bytes" {
		t.Errorf("content mismatch: got %q", got)
	}
}
