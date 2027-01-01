package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

// Trash is the folder, in the connected one, that deleted and replaced files go
// to. Nothing here empties it.
const Trash = "Trash"

// Stat returns the file at a path.
func (f *Folder) Stat(ctx context.Context, at string) (Entry, error) {
	dir, name := path.Split(at)
	at, err := Place(dir, name)
	if err != nil {
		return Entry{}, err
	}
	all, err := f.List(ctx, dir)
	if err != nil {
		return Entry{}, err
	}
	i := slices.IndexFunc(all, func(e Entry) bool { return e.Path == at })
	if i < 0 || all[i].Folder {
		return Entry{}, errors.New("there is no such file")
	}
	return all[i], nil
}

// Move renames a file or puts it in another folder that is there. It never
// overwrites.
func (f *Folder) Move(ctx context.Context, from, to string) error {
	if !f.Manage {
		return errors.New("the user does not let files be moved or removed in that folder")
	}
	if _, err := f.Stat(ctx, from); err != nil {
		return err
	}
	dir, name := path.Split(to)
	to, err := Place(dir, name)
	if err != nil {
		return err
	}
	all, err := f.List(ctx, dir)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(all, func(e Entry) bool { return strings.EqualFold(e.Path, to) }) {
		return ErrThere
	}
	source, target := *f.root, *f.root
	source.Path += strings.TrimPrefix(path.Clean("/"+from), "/")
	target.Path += to
	return f.send(ctx, "MOVE", source, map[string]string{"Destination": target.String(), "Overwrite": "F"})
}

// Remove moves a file to the trash folder, and says where it is now.
func (f *Folder) Remove(ctx context.Context, at string, now time.Time) (string, error) {
	all, err := f.List(ctx, "")
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(all, func(e Entry) bool { return e.Folder && e.Path == Trash }) {
		to := *f.root
		to.Path += Trash + "/"
		if err := f.send(ctx, "MKCOL", to, nil); err != nil {
			return "", err
		}
	}
	to := path.Join(Trash, now.Format("20060102-150405")+" "+path.Base(at))
	return to, f.Move(ctx, at, to)
}

// send does a request that has only a status for an answer.
func (f *Folder) send(ctx context.Context, method string, to url.URL, header map[string]string) (err error) {
	req, err := http.NewRequestWithContext(ctx, method, to.String(), nil)
	if err != nil {
		return errors.New("that file name makes no sense")
	}
	req.SetBasicAuth(f.user, f.password)
	for name, value := range header {
		req.Header.Set(name, value)
	}
	res, err := f.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	switch res.StatusCode {
	case http.StatusCreated, http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusPreconditionFailed:
		return ErrThere
	case http.StatusForbidden, http.StatusUnauthorized:
		return errors.New("the server does not allow that")
	}
	return fmt.Errorf("the server answered %s", res.Status)
}
