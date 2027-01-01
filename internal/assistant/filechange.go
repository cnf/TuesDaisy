package assistant

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/documents"
	"tuesdaisy/internal/store"
)

// freely reports whether files in a folder may be changed without a tap: the
// user gave it full access, and nothing read from mail or the web, and no check
// of her own, is behind it. File names alone do not count as that.
func (t *turn) freely(f *documents.Folder) bool {
	return f.Full && !t.unattended && !t.foreign
}

// fileChange proposes a change to files, or makes it in a folder with full access.
func (a *Assistant) fileChange(t *turn, f *documents.Folder, plan alteration) (string, error) {
	if !t.freely(f) {
		return a.propose(t, plan)
	}
	return a.makeDirect(t, plan, "the folder '"+f.Name+"'", func(id string) error {
		if plan.change.Move != nil {
			return a.approveMove(id, *plan.change.Move)
		}
		return a.approveFile(id, *plan.change.File)
	})
}

// changeFile moves, renames or deletes a file.
func (a *Assistant) changeFile(ctx context.Context, t *turn, in input) (string, error) {
	f := a.folder(in.Folder)
	if f == nil || !f.Manage {
		return "", fmt.Errorf("files cannot be moved or deleted in %q", in.Folder)
	}
	if t.sorts++; t.sorts > maxSorts {
		return "", fmt.Errorf("at most %d changes per message", maxSorts)
	}
	now, err := f.Stat(ctx, in.Path)
	if err != nil {
		return "", err
	}
	move := store.FileMove{Folder: f.Name, From: now.Path, Size: now.Size, Modified: now.Modified}
	var text string
	switch in.Action {
	case "delete":
		move.Delete = true
		text = fmt.Sprintf("Delete a file in your folder '%s'\n%s goes to %s/", f.Name, calendar.Plain(now.Path), documents.Trash)
	case "move":
		dir, name := path.Split(now.Path)
		if in.To != "" {
			dir = in.To
			if dir == "/" {
				dir = ""
			}
		}
		if in.Title != "" {
			name = in.Title
		}
		if move.To, err = documents.Place(dir, name); err != nil {
			return "", err
		}
		if move.To == move.From {
			return "", errors.New("give another folder in to, or another name in title")
		}
		text = fmt.Sprintf("Move a file in your folder '%s'\n%s to %s", f.Name, calendar.Plain(move.From), calendar.Plain(move.To))
	default:
		return "", errors.New("action is move or delete")
	}
	return a.fileChange(t, f, alteration{change: store.Change{Move: &move}, text: text})
}

// approveMove carries out a move or delete.
func (a *Assistant) approveMove(id string, move store.FileMove) error {
	f := a.folder(move.Folder)
	if f == nil {
		return fmt.Errorf("%w: the folder is not connected", ErrNotReached)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeFiles)
	defer cancel()
	now, err := f.Stat(ctx, move.From)
	if err == nil && (now.Size != move.Size || !now.Modified.Equal(move.Modified)) {
		return errors.Join(ErrOutdated, a.Store.Outdate(id, a.Now()))
	}
	switch {
	case err != nil:
	case move.Delete:
		_, err = f.Remove(ctx, move.From, a.Now())
	default:
		err = f.Move(ctx, move.From, move.To)
	}
	if errors.Is(err, documents.ErrThere) {
		return errors.Join(fmt.Errorf("%w: %w", ErrOutdated, err), a.Store.Outdate(id, a.Now()))
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	_, err = a.Store.Approve(id, store.Change{}, a.Now())
	return err
}

// replace moves the file that is about to be replaced to the trash.
func (a *Assistant) replace(ctx context.Context, f *documents.Folder, at string) error {
	dir, _ := path.Split(at)
	all, err := f.List(ctx, dir)
	if err != nil {
		return err
	}
	for _, e := range all {
		if !e.Folder && strings.EqualFold(e.Path, at) {
			_, err = f.Remove(ctx, e.Path, a.Now())
			return err
		}
	}
	return nil
}
