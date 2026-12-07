package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

type MoveRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type MoveBatchRequest struct {
	Moves []MoveRequest `json:"moves"`
}

var (
	errMoveForbidden  = errors.New("api: move path not allowed")
	errMoveBadRequest = errors.New("api: invalid move request")
)

// MoveHandler renames files or folders inside root and updates the
// corresponding rows in degu.db (file_tag, last_reviewed, video_loop,
// face_region) in a single transaction so metadata follows the rename
// atomically.
//
// Accepts both /api/move (single rename) and /api/move/batch (multi-rename
// in one request) — the batch path is what NormalizeFilenames reaches for.
func MoveHandler(root string, d *sql.DB) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/move", func(w http.ResponseWriter, r *http.Request) {
		var req MoveRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "decode: "+err.Error())
			return
		}
		if err := applyMoves(r.Context(), root, d, []MoveRequest{req}); err != nil {
			writeMoveError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("POST /api/move/batch", func(w http.ResponseWriter, r *http.Request) {
		var req MoveBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "decode: "+err.Error())
			return
		}
		if err := applyMoves(r.Context(), root, d, req.Moves); err != nil {
			writeMoveError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"count":` + itoa(len(req.Moves)) + `}`))
	})

	return mux
}

func writeMoveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnsafePath), errors.Is(err, errMoveForbidden):
		writeJSONError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errMoveBadRequest):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, fs.ErrNotExist):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, fs.ErrExist):
		writeJSONError(w, http.StatusConflict, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func hasHiddenSegment(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func applyMoves(ctx context.Context, root string, d *sql.DB, moves []MoveRequest) error {
	type resolved struct {
		fromAbs, toAbs, fromRel, toRel string
		isDir                          bool
	}
	rootClean := filepath.Clean(root)
	plans := make([]resolved, 0, len(moves))
	seenFrom := make(map[string]struct{}, len(moves))
	for _, m := range moves {
		if m.From == "" || m.To == "" {
			return fmt.Errorf("%w: from and to required", errMoveBadRequest)
		}
		fromAbs, err := SafeJoin(root, m.From)
		if err != nil {
			return err
		}
		toAbs, err := SafeJoin(root, m.To)
		if err != nil {
			return err
		}
		if fromAbs == rootClean || toAbs == rootClean {
			return fmt.Errorf("%w: cannot move root", errMoveForbidden)
		}
		fromRel, err := RelFromAbs(root, fromAbs)
		if err != nil {
			return err
		}
		toRel, err := RelFromAbs(root, toAbs)
		if err != nil {
			return err
		}
		if fromRel == toRel {
			return fmt.Errorf("%w: from == to: %s", errMoveBadRequest, fromRel)
		}
		if _, dup := seenFrom[fromRel]; dup {
			return fmt.Errorf("%w: duplicate from in batch: %s", errMoveBadRequest, fromRel)
		}
		seenFrom[fromRel] = struct{}{}

		fromBase := strings.ToLower(filepath.Base(fromAbs))
		toBase := strings.ToLower(filepath.Base(toAbs))
		if isReservedFilename(fromBase) || isReservedFilename(toBase) {
			return fmt.Errorf("%w: reserved filename", errMoveForbidden)
		}
		if hasHiddenSegment(fromRel) || hasHiddenSegment(toRel) {
			return fmt.Errorf("%w: hidden path", errMoveForbidden)
		}

		isDir := false
		info, statErr := os.Lstat(fromAbs)
		if statErr == nil && info.IsDir() {
			isDir = true
			if isDirSelfMove(fromAbs, toAbs, runtime.GOOS == "windows") {
				return fmt.Errorf("%w: cannot move directory into itself", errMoveBadRequest)
			}
		} else if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
			return statErr
		} else {
			if !isServableExt(strings.ToLower(filepath.Ext(fromAbs))) || !isServableExt(strings.ToLower(filepath.Ext(toAbs))) {
				return fmt.Errorf("%w: unsupported extension", errMoveForbidden)
			}
		}

		plans = append(plans, resolved{
			fromAbs: fromAbs,
			toAbs:   toAbs,
			fromRel: fromRel,
			toRel:   toRel,
			isDir:   isDir,
		})
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	relPathTables := []string{"file_tag", "last_reviewed", "video_loop", "face_region"}
	exactStmts := make([]*sql.Stmt, len(relPathTables))
	prefixStmts := make([]*sql.Stmt, len(relPathTables))
	for i, table := range relPathTables {
		st, err := tx.PrepareContext(ctx, "UPDATE "+table+" SET rel_path = ? WHERE rel_path = ?")
		if err != nil {
			return err
		}
		defer st.Close()
		exactStmts[i] = st

		pst, err := tx.PrepareContext(ctx, "UPDATE "+table+" SET rel_path = ? || substr(rel_path, ?) WHERE rel_path >= ? AND rel_path < ?")
		if err != nil {
			return err
		}
		defer pst.Close()
		prefixStmts[i] = pst
	}

	updateRelPath := func(oldRel, newRel string, isDir bool) error {
		for _, st := range exactStmts {
			if _, err := st.ExecContext(ctx, newRel, oldRel); err != nil {
				return err
			}
		}
		if isDir {
			oldPrefix := strings.TrimSuffix(oldRel, "/") + "/"
			newPrefix := strings.TrimSuffix(newRel, "/") + "/"
			// SQLite substr() is 1-based and counts Unicode characters (runes).
			cutIdx := utf8.RuneCountInString(oldPrefix) + 1
			upper := oldPrefix[:len(oldPrefix)-1] + "0"
			for _, pst := range prefixStmts {
				if _, err := pst.ExecContext(ctx, newPrefix, cutIdx, oldPrefix, upper); err != nil {
					return err
				}
			}
		}
		return nil
	}

	type renamed struct {
		from, to, fromRel, toRel string
		isDir                    bool
	}
	var done []renamed
	// rollbackRenames reverts the renames in `done` in reverse order. Returns
	// the indices into `done` whose revert *failed* (i.e. files still on disk
	// at their toAbs), plus a joined error for those failures.
	rollbackRenames := func() ([]int, error) {
		var failed []int
		var errs []error
		for i := len(done) - 1; i >= 0; i-- {
			r := done[i]
			var err error
			if filepath.Dir(r.to) == filepath.Dir(r.from) && strings.EqualFold(filepath.Base(r.to), filepath.Base(r.from)) {
				err = renameCaseOnly(r.to, r.from)
			} else {
				err = os.Rename(r.to, r.from)
			}
			if err != nil {
				log.Printf("api: move: compensating rename %q -> %q failed: %v", r.to, r.from, err)
				errs = append(errs, fmt.Errorf("compensating rename %q -> %q: %w", r.to, r.from, err))
				failed = append(failed, i)
			}
		}
		return failed, errors.Join(errs...)
	}
	// wrapRollback is called on any in-flight failure. When the filesystem
	// fully reverts, the deferred tx.Rollback restores the DB to its original
	// state. When it doesn't (some files stayed at their new path), we update
	// the DB so its rows match on-disk truth — for indices that *did* revert,
	// undo their pending UPDATE; the rest already point at toRel inside the
	// open transaction. Then commit, so the SPA's next scan agrees with disk.
	wrapRollback := func(orig error) error {
		failedIdx, rerr := rollbackRenames()
		if rerr == nil {
			return orig
		}
		failed := make(map[int]struct{}, len(failedIdx))
		for _, i := range failedIdx {
			failed[i] = struct{}{}
		}
		var fixupErrs []error
		for i, r := range done {
			if _, stayedRenamed := failed[i]; stayedRenamed {
				continue
			}
			if err := updateRelPath(r.toRel, r.fromRel, r.isDir); err != nil {
				fixupErrs = append(fixupErrs, err)
			}
		}
		var note string
		if len(fixupErrs) == 0 {
			if cerr := tx.Commit(); cerr != nil {
				fixupErrs = append(fixupErrs, fmt.Errorf("partial-state commit: %w", cerr))
				note = "DB rolled back; rows reference original paths but some files remain renamed"
			} else {
				note = "DB committed to match on-disk state"
			}
		} else {
			note = "DB rolled back; rows reference original paths but some files remain renamed"
		}
		log.Printf("api: move: rollback partial (%d rename(s) could not be reverted) — %s", len(failedIdx), note)
		return errors.Join(orig,
			fmt.Errorf("rollback partial: %d rename(s) could not be reverted (%s): %w", len(failedIdx), note, rerr),
			errors.Join(fixupErrs...))
	}

	for _, p := range plans {
		if err := renameNoOverwrite(p.fromAbs, p.toAbs); err != nil {
			return wrapRollback(err)
		}
		done = append(done, renamed{
			from:    p.fromAbs,
			to:      p.toAbs,
			fromRel: p.fromRel,
			toRel:   p.toRel,
			isDir:   p.isDir,
		})
		if err := updateRelPath(p.fromRel, p.toRel, p.isDir); err != nil {
			return wrapRollback(err)
		}
	}

	if err := tx.Commit(); err != nil {
		return wrapRollback(err)
	}
	return nil
}

// renameNoOverwrite renames from -> to and refuses to clobber an existing
// destination. There is a tiny TOCTOU window between the lstat and rename;
// the goal here is to close the much larger window where os.Rename silently
// overwrites on Unix.
//
// Case-only renames on case-insensitive filesystems (macOS APFS, Windows NTFS,
// exFAT, SMB) resolve os.Lstat(to) to the source file itself; those are
// performed via a two-step temporary sibling rename so the casing update sticks.
func renameNoOverwrite(from, to string) error {
	fromInfo, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if toInfo, err := os.Lstat(to); err == nil {
		if !os.SameFile(fromInfo, toInfo) ||
			filepath.Dir(from) != filepath.Dir(to) ||
			!strings.EqualFold(filepath.Base(from), filepath.Base(to)) {
			return fmt.Errorf("%w: %s", fs.ErrExist, to)
		}
		return renameCaseOnly(from, to)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}

func renameCaseOnly(from, to string) error {
	dir := filepath.Dir(from)
	var tmp string
	for i := 0; i < 16; i++ {
		var buf [8]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return err
		}
		candidate := filepath.Join(dir, ".degu-case-"+hex.EncodeToString(buf[:]))
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			tmp = candidate
			break
		}
	}
	if tmp == "" {
		return fmt.Errorf("could not allocate temporary name for case-only rename")
	}
	if err := os.Rename(from, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		_ = os.Rename(tmp, from)
		return err
	}
	return nil
}

func isDirSelfMove(fromAbs, toAbs string, caseInsensitive bool) bool {
	sep := string(filepath.Separator)
	fromPrefix := fromAbs
	if !strings.HasSuffix(fromPrefix, sep) {
		fromPrefix += sep
	}
	if caseInsensitive {
		return strings.HasPrefix(strings.ToLower(toAbs), strings.ToLower(fromPrefix))
	}
	return strings.HasPrefix(toAbs, fromPrefix)
}

// itoa: small int → string without pulling strconv on the hot path.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
