package assistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tuesdaisy/internal/documents"
)

const (
	// MaxUpload is the size of a file that can be given in the chat.
	MaxUpload   = documents.MaxFile
	uploadsLast = 24 * time.Hour // in internal storage
	uploadMark  = "upload:"
)

var uploadID = regexp.MustCompile(`^upload:[0-9a-f]{12}$`)

// ErrUpload is returned for a file that cannot be taken.
var ErrUpload = errors.New("not possible")

// ownFolder is the folder that is for the assistant's own use, or nil.
func (a *Assistant) ownFolder() *documents.Folder {
	for _, f := range a.Connected().Documents {
		if f.Own {
			return f
		}
	}
	return nil
}

// Upload holds a file that the user gave, in the assistant's own folder if
// there is one, else in internal storage for a day. It returns its id.
func (a *Assistant) Upload(ctx context.Context, name string, data []byte) (string, error) {
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	key := hex.EncodeToString(random[:])
	held, err := documents.Place("", key+"-"+path.Base(strings.ReplaceAll(name, "\\", "/")))
	if err != nil || len(data) > MaxUpload {
		return "", fmt.Errorf("%w: the name will not do, or the file is over %d MB", ErrUpload, MaxUpload>>20)
	}
	if own := a.ownFolder(); own != nil {
		return uploadMark + key, own.Put(ctx, held, data)
	}
	if err := os.MkdirAll(a.Uploads, 0o700); err != nil {
		return "", err
	}
	return uploadMark + key, os.WriteFile(filepath.Join(a.Uploads, held), data, 0o600)
}

// uploaded is a file that was given in the chat.
type uploaded struct {
	name string
	size int64
	data func(context.Context) ([]byte, error)
}

// upload finds a file by its id.
func (a *Assistant) upload(ctx context.Context, id string) (uploaded, error) {
	gone := errors.New("that file is not there any more; ask the user to add it again")
	if !uploadID.MatchString(id) {
		return uploaded{}, gone
	}
	prefix := strings.TrimPrefix(id, uploadMark) + "-"
	local, err := os.ReadDir(a.Uploads)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return uploaded{}, err
	}
	for _, e := range local {
		if name, ok := strings.CutPrefix(e.Name(), prefix); ok {
			info, err := e.Info()
			if err != nil {
				return uploaded{}, err
			}
			at := filepath.Join(a.Uploads, e.Name())
			return uploaded{name, info.Size(), func(context.Context) ([]byte, error) { return os.ReadFile(at) }}, nil
		}
	}
	own := a.ownFolder()
	if own == nil {
		return uploaded{}, gone
	}
	all, err := own.List(ctx, "")
	if err != nil {
		return uploaded{}, err
	}
	for _, e := range all {
		if name, ok := strings.CutPrefix(e.Path, prefix); ok {
			return uploaded{name, e.Size, func(ctx context.Context) ([]byte, error) { return own.Get(ctx, e.Path) }}, nil
		}
	}
	return uploaded{}, gone
}

// sweepUploads removes what has been in internal storage for a day.
func (a *Assistant) sweepUploads() {
	all, err := os.ReadDir(a.Uploads)
	if err != nil {
		return // none yet
	}
	for _, e := range all {
		if info, err := e.Info(); err == nil && a.Now().Sub(info.ModTime()) > uploadsLast {
			if err := os.Remove(filepath.Join(a.Uploads, e.Name())); err != nil {
				log.Printf("uploads: %v", err)
			}
		}
	}
}
