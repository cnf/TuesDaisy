// Package vault keeps one small file encrypted, with age. The key is a file too,
// which has to be kept somewhere else.
package vault

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"filippo.io/age"
)

// ErrLocked means that there is a file, but no key that opens it.
var ErrLocked = errors.New("locked")

// File is the encrypted file. It is not safe for concurrent use.
type File struct {
	Path string // in the data folder
	Key  string // the key file, never in that folder
	Data string // the whole data folder, if Path is deeper in it

	opened bool          // it was read, or there was none
	to     age.Recipient // who it is encrypted to, once known
}

// Load returns what is in the file, or nil if there is none.
func (f *File) Load() ([]byte, error) {
	f.opened, f.to = false, nil
	if err := f.checkKey(); err != nil {
		return nil, err
	}
	sealed, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		f.opened = true
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	key, to, err := f.readKey()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: the key file %s is missing", ErrLocked, f.Key)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrLocked, err)
	}
	plain, err := age.Decrypt(bytes.NewReader(sealed), key)
	if err != nil {
		return nil, fmt.Errorf("%w: the key file %s does not open it, or it is damaged", ErrLocked, f.Key)
	}
	data, err := io.ReadAll(plain)
	if err != nil {
		return nil, fmt.Errorf("%w: it is damaged", ErrLocked)
	}
	f.opened, f.to = true, to
	return data, nil
}

// Save replaces what is in the file. The first time it makes a key, if there is
// none. It refuses if Load could not read what is there.
func (f *File) Save(data []byte) error {
	if !f.opened {
		return fmt.Errorf("%w: what is there would be lost", ErrLocked)
	}
	if f.to == nil {
		_, to, err := f.readKey()
		if errors.Is(err, fs.ErrNotExist) {
			to, err = f.makeKey()
		}
		if err != nil {
			return err
		}
		f.to = to
	}
	var sealed bytes.Buffer
	w, err := age.Encrypt(&sealed, f.to)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return replace(f.Path, sealed.Bytes())
}

// SetAside renames a file that cannot be opened, so that a new one can be made.
func (f *File) SetAside(now time.Time) error {
	if err := f.checkKey(); err != nil {
		return err
	}
	if err := os.Rename(f.Path, f.Path+".old-"+now.UTC().Format("20060102T150405.000")); err != nil {
		return err
	}
	f.opened, f.to = true, nil
	return nil
}

func (f *File) checkKey() error {
	if f.Key == "" {
		return errors.New("there is no place for the key file; set TUESDAISY_KEY_FILE")
	}
	inside, err := filepath.Rel(real(cmp.Or(f.Data, filepath.Dir(f.Path))), real(f.Key))
	if err == nil && filepath.IsLocal(inside) {
		return errors.New("the key file must be outside the data folder; change TUESDAISY_KEY_FILE")
	}
	return nil
}

// real is where a path leads, also if the end of it does not exist yet.
func real(path string) string {
	path, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if found, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(found, rest)
		}
		if dir == filepath.Dir(dir) {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// readKey never repeats what is in the file.
func (f *File) readKey() (age.Identity, age.Recipient, error) {
	text, err := os.ReadFile(f.Key)
	if err != nil {
		return nil, nil, err
	}
	keys, err := age.ParseIdentities(bytes.NewReader(text))
	if err == nil && len(keys) == 1 {
		switch key := keys[0].(type) {
		case *age.HybridIdentity:
			return key, key.Recipient(), nil
		case *age.X25519Identity:
			return key, key.Recipient(), nil
		}
	}
	return nil, nil, fmt.Errorf("%s is not a key file with one key", f.Key)
}

func (f *File) makeKey() (age.Recipient, error) {
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(f.Key), 0o700); err != nil {
		return nil, err
	}
	// Never over another key.
	file, err := os.OpenFile(f.Key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = file.WriteString("# Opens Tuesdaisy's connections. Keep it out of the backups that hold her data.\n" + key.String() + "\n")
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return nil, errors.Join(err, os.Remove(f.Key))
	}
	return key.Recipient(), syncDir(filepath.Dir(f.Key))
}

// replace writes a new file and puts it in the place of the old one, so that
// there is always a whole one. Only the owner can read it.
func replace(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".new-*")
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
