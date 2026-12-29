package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// transaction is .packdex/transaction.json: every change of one apply, written
// after all new content is staged and before anything in the game folder moves.
type transaction struct {
	Version  int             `json:"version"`
	ID       string          `json:"id"` // names the backup folder
	Ops      []txOp          `json:"ops"`
	State    string          `json:"state"` // the state.json to write
	Warnings []model.Warning `json:"warnings,omitempty"`
}

// txOp removes one file, writes one staged file, or both.
type txOp struct {
	Remove    string `json:"remove,omitempty"` // game path to move away
	RemoveSHA string `json:"remove_sha512,omitempty"`
	Backup    bool   `json:"backup,omitempty"` // keep the removed file after commit
	Write     string `json:"write,omitempty"`  // game path to fill
	WriteSHA  string `json:"write_sha512,omitempty"`
}

const transactionVersion = 1

// errStopped marks a simulated kill: nothing may be cleaned up after it.
var errStopped = errors.New("stopped by test hook")

// applier paths are slash paths below root, the game folder. os.Root keeps
// every move inside it even if a link appears while it runs.
type applier struct {
	game string
	root *os.Root
	tx   transaction
	// committed is set once state.json is written: from then on the change
	// is complete and only needs cleaning up.
	committed bool
	hook      func(step string) error
}

func (a *applier) step(format string, args ...any) error {
	if a.hook == nil {
		return nil
	}
	if err := a.hook(fmt.Sprintf(format, args...)); err != nil {
		return errors.Join(errStopped, err)
	}
	return nil
}

func (a *applier) meta(parts ...string) string {
	return filepath.Join(append([]string{a.game, metaDir}, parts...)...)
}

func (a *applier) staged(i int) string {
	return path.Join(metaDir, stagingName, "new", strconv.Itoa(i))
}
func (a *applier) trashed(i int) string {
	return path.Join(metaDir, stagingName, "old", strconv.Itoa(i))
}

// keptAt is where the file removed by op i goes.
func (a *applier) keptAt(i int) string {
	if a.tx.Ops[i].Backup {
		return path.Join(metaDir, backupName, a.tx.ID, a.tx.Ops[i].Remove)
	}
	return a.trashed(i)
}

// gamePath validates a path of the pack before it is used below root.
func (a *applier) gamePath(rel string) (string, error) {
	if err := checkPath(rel); err != nil {
		return "", err
	}
	if _, err := model.SafeJoin(a.game, rel); err != nil {
		return "", err
	}
	return rel, nil
}

// rescue moves a file packdex did not expect into the backup folder, never
// over an earlier backup.
func (a *applier) rescue(src, rel string) error {
	base := path.Join(metaDir, backupName, a.tx.ID, rel)
	dst := base
	for i := 1; existsIn(a.root, dst); i++ {
		dst = base + "." + strconv.Itoa(i)
	}
	if err := move(a.root, src, dst); err != nil {
		return ioFail(err, "cannot back up %s", rel)
	}
	a.tx.Warnings = append(a.tx.Warnings, model.Warning{
		Code: WarnBackedUp, Entries: nil,
		Message: rel + " changed while installing; that version is in " + dst,
	})
	return nil
}

// run finishes a written transaction. Every step checks what is already done,
// so it can be repeated after any interruption.
func (a *applier) run(ctx context.Context) error {
	for i, op := range a.tx.Ops {
		if err := ctx.Err(); err != nil {
			return err
		}
		if op.Remove == "" || existsIn(a.root, a.keptAt(i)) {
			continue
		}
		src, err := a.gamePath(op.Remove)
		if err != nil {
			return err
		}
		if !existsIn(a.root, src) {
			continue
		}
		// A later write may already have filled the same path.
		if op.Write == op.Remove && !existsIn(a.root, a.staged(i)) {
			continue
		}
		if err := move(a.root, src, a.keptAt(i)); err != nil {
			return ioFail(err, "cannot move %s", op.Remove)
		}
		if err := a.step("removed %d", i); err != nil {
			return err
		}
	}
	// Emptied folders go first, so a file can take a folder's place.
	a.prune()
	if err := a.step("pruned"); err != nil {
		return err
	}
	for i, op := range a.tx.Ops {
		if err := ctx.Err(); err != nil {
			return err
		}
		if op.Write == "" || !existsIn(a.root, a.staged(i)) {
			continue
		}
		if err := a.write(i, op); err != nil {
			return err
		}
		if err := a.step("wrote %d", i); err != nil {
			return err
		}
	}
	return a.commit()
}

func (a *applier) write(i int, op txOp) error {
	dst, err := a.gamePath(op.Write)
	if err != nil {
		return err
	}
	if existsIn(a.root, dst) {
		sum, err := hashIn(a.root, dst)
		if err != nil {
			return ioFail(err, "cannot replace %s", op.Write)
		}
		if sum == op.WriteSHA {
			return a.root.Remove(a.staged(i))
		}
		if err := a.rescue(dst, op.Write); err != nil {
			return err
		}
	}
	if err := move(a.root, a.staged(i), dst); err != nil {
		return ioFail(err, "cannot write %s", op.Write)
	}
	syncDir(filepath.Join(a.game, filepath.FromSlash(path.Dir(dst))))
	return nil
}

// commit writes the state, then discards the replaced files.
func (a *applier) commit() error {
	if err := writeAtomic(a.meta(stateName), []byte(a.tx.State), fileMode); err != nil {
		return ioFail(err, "cannot write state.json")
	}
	a.committed = true
	if err := a.step("state"); err != nil {
		return err
	}
	// Anything moved away that is not what packdex expected there is the
	// user's, and is kept.
	for i, op := range a.tx.Ops {
		if op.Remove == "" || !existsIn(a.root, a.keptAt(i)) {
			continue
		}
		sum, err := hashIn(a.root, a.keptAt(i))
		if err != nil {
			return ioFail(err, "cannot verify %s", op.Remove)
		}
		if sum != op.RemoveSHA {
			if err := a.rescue(a.keptAt(i), op.Remove); err != nil {
				return err
			}
		}
	}
	a.prune()
	if err := a.step("verified"); err != nil {
		return err
	}
	if err := os.Remove(a.meta(transactionName)); err != nil {
		return ioFail(err, "cannot remove transaction.json")
	}
	syncDir(a.meta())
	if err := a.step("committed"); err != nil {
		return err
	}
	if err := os.RemoveAll(a.meta(stagingName)); err != nil {
		return ioFail(err, "cannot remove the staging folder")
	}
	return nil
}

// prune removes the folders this transaction emptied. os.Remove refuses any
// folder that still holds something.
func (a *applier) prune() {
	for _, op := range a.tx.Ops {
		if op.Remove != "" {
			a.pruneAbove(op.Remove)
		}
	}
}

func (a *applier) pruneAbove(rel string) {
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		full, err := a.gamePath(dir)
		if err != nil {
			return
		}
		info, err := a.root.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() || a.root.Remove(full) != nil {
			return
		}
	}
}

// undo puts the game folder back after a failed run, so a server that holds a
// file open is left as it was. The transaction is removed only when everything
// is back; otherwise the next run finishes it.
func (a *applier) undo() error {
	for i, op := range slices.Backward(a.tx.Ops) {
		if op.Write == "" || existsIn(a.root, a.staged(i)) {
			continue
		}
		dst, err := a.gamePath(op.Write)
		if err != nil {
			return err
		}
		if sum, err := hashIn(a.root, dst); err != nil || sum != op.WriteSHA {
			continue
		}
		if err := move(a.root, dst, a.staged(i)); err != nil {
			return err
		}
		a.pruneAbove(op.Write)
	}
	for i, op := range slices.Backward(a.tx.Ops) {
		if op.Remove == "" || !existsIn(a.root, a.keptAt(i)) {
			continue
		}
		dst, err := a.gamePath(op.Remove)
		if err != nil {
			return err
		}
		if err := move(a.root, a.keptAt(i), dst); err != nil {
			return err
		}
	}
	return os.Remove(a.meta(transactionName))
}

// apply runs a new or found transaction. On a real failure it undoes it.
func (a *applier) apply(ctx context.Context) error {
	err := a.run(ctx)
	if err == nil || errors.Is(err, errStopped) || a.committed || !exists(a.meta(transactionName)) {
		return err
	}
	if undoErr := a.undo(); undoErr != nil {
		return errors.Join(err, ioFail(undoErr, "cannot undo; the next install finishes the change"))
	}
	return err
}

// recoverTransaction finishes an interrupted apply. It reports the warnings of
// that apply and whether there was one.
func recoverTransaction(ctx context.Context, game string, hook func(string) error) ([]model.Warning, bool, error) {
	root, err := os.OpenRoot(game)
	if err != nil {
		return nil, false, ioFail(err, "cannot open %s", game)
	}
	defer func() { _ = root.Close() }()
	a := &applier{game: game, root: root, tx: transaction{}, committed: false, hook: hook}
	data, err := os.ReadFile(a.meta(transactionName))
	if errors.Is(err, fs.ErrNotExist) {
		// Without a transaction nothing was moved, or all of it was committed.
		if err := os.RemoveAll(a.meta(stagingName)); err != nil {
			return nil, false, ioFail(err, "cannot remove the staging folder")
		}
		return nil, false, nil
	}
	if err != nil {
		return nil, false, ioFail(err, "cannot read transaction.json")
	}
	bad := func(cause error) error {
		return fail(model.CodeStateInvalid, "Upgrade packdex, or restore files from .packdex/staging/old by hand", cause,
			"cannot understand %s", a.meta(transactionName))
	}
	if err := json.Unmarshal(data, &a.tx); err != nil {
		return nil, false, bad(err)
	}
	if a.tx.Version != transactionVersion || a.tx.ID == "" || strings.ContainsAny(a.tx.ID, `/\.`) {
		return nil, false, bad(nil)
	}
	if _, err := ParseState([]byte(a.tx.State)); err != nil {
		return nil, false, bad(err)
	}
	for _, op := range a.tx.Ops {
		for _, rel := range []string{op.Remove, op.Write} {
			if rel != "" && checkPath(rel) != nil {
				return nil, false, bad(nil)
			}
		}
	}
	if err := a.run(ctx); err != nil {
		return nil, false, err
	}
	return a.tx.Warnings, true, nil
}
