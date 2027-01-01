package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"

	"tuesdaisy/internal/store"
)

const (
	maxFiles    = 10       // in a draft
	maxFileSize = 15 << 20 // of all together, as sent
	maxFileName = 120      // characters
	// MaxAttached is about what fits in a draft, of all files together.
	MaxAttached = maxFileSize * 3 / 4
	plainBytes  = "application/octet-stream"
)

var (
	errSize  = fmt.Errorf("the files are too big; together they can be about %d MB", maxFileSize*3/4>>20)
	fileKind = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]*/[a-z0-9][a-z0-9.+-]*$`)
)

// attachments finds the files in a message, in a fixed order.
func attachments(body imap.BodyStructure) (out []part) {
	body.Walk(func(path []int, b imap.BodyStructure) bool {
		if one, ok := b.(*imap.BodyStructureSinglePart); ok && (one.Filename() != "" || attached(one)) {
			out = append(out, part{slices.Clone(path), one})
		}
		return true
	})
	return out
}

// FileID names an attachment of a message, counting from 0 as in Attachments.
func FileID(message string, i int) string { return message + "#" + strconv.Itoa(i+1) }

// Files looks up attachments by their IDs, without opening them. It also returns
// the message that each is from.
func (a *Account) Files(ctx context.Context, ids []string) (out []store.MailFile, from []Message, err error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	if len(ids) > maxFiles {
		return nil, nil, fmt.Errorf("at most %d files", maxFiles)
	}
	err = a.visit(ctx, func(c *imapclient.Client) error {
		var total int64
		for _, id := range ids {
			file, m, err := a.file(c, id)
			if err != nil {
				return err
			}
			if total += int64(file.Size); total > maxFileSize {
				return errSize
			}
			out, from = append(out, file), append(from, m)
		}
		return nil
	})
	return out, from, err
}

func (a *Account) file(c *imapclient.Client, id string) (out store.MailFile, from Message, err error) {
	message, number, _ := strings.Cut(id, "#")
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 {
		return out, from, errors.New("that is not the id of an attachment; mail_read shows them")
	}
	if AccountOf(message) != a.Name {
		return out, from, errors.New("files can only come from the account that the draft is in")
	}
	folder, validity, uid, err := a.place(message)
	if err != nil {
		return out, from, err
	}
	box, err := open(c, folder, true)
	if err != nil {
		return out, from, err
	}
	got, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil {
		return out, from, err
	}
	if box.UIDValidity != validity || len(got) != 1 || got[0].UID != uid || got[0].Envelope == nil || got[0].BodyStructure == nil {
		return out, from, ErrGone
	}
	parts := attachments(got[0].BodyStructure)
	if n > len(parts) {
		return out, from, errors.New("that mail has no such attachment")
	}
	one := parts[n-1]
	return store.MailFile{Folder: folder, Validity: validity, UID: uint32(uid), Path: one.path, Name: fileName(one.is), Kind: kindOf(one.is),
		Encoding: one.is.Encoding, Size: one.is.Size}, a.message(folder, validity, got[0]), nil
}

// fileName is the name of an attachment, without what could mislead: the sender
// chose it.
func fileName(is *imap.BodyStructureSinglePart) string {
	name := strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) || strings.ContainsRune(`/\`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(is.Filename()))
	if name == "" {
		return "attachment"
	}
	if runes := []rune(name); len(runes) > maxFileName {
		name = string(runes[len(runes)-maxFileName:]) // the end tells what it is
	}
	return name
}

// kindOf is the type of an attachment. Text in another encoding than UTF-8 goes
// as plain bytes, as do messages, which may not be encoded.
func kindOf(is *imap.BodyStructureSinglePart) string {
	kind := strings.ToLower(is.MediaType())
	if !fileKind.MatchString(kind) || strings.HasPrefix(kind, "message/") || strings.HasPrefix(kind, "multipart/") {
		return plainBytes
	}
	if !strings.HasPrefix(kind, "text/") {
		return kind
	}
	for name, value := range is.Params {
		if strings.EqualFold(name, "charset") && !strings.EqualFold(value, "utf-8") && !strings.EqualFold(value, "us-ascii") {
			return plainBytes
		}
	}
	return kind
}

// Bytes is about how big a file is once decoded.
func Bytes(f store.MailFile) int64 {
	if strings.EqualFold(f.Encoding, "base64") {
		return int64(f.Size) * 57 / 78 // a line of 76 and its end hold 57
	}
	return int64(f.Size)
}

// load opens the files of a draft.
func (a *Account) load(c *imapclient.Client, files []store.MailFile) (out [][]byte, err error) {
	left := maxFileSize
	for _, f := range files {
		if f.Data != nil {
			if left -= len(f.Data) * 4 / 3; left < 0 {
				return nil, errSize
			}
			out = append(out, f.Data)
			continue
		}
		if !slices.Contains(a.Folders, f.Folder) {
			return nil, fmt.Errorf("%w: %q is no longer among those that may be opened", ErrFolder, f.Folder)
		}
		box, err := open(c, f.Folder, true)
		if err != nil {
			return nil, err
		}
		if box.UIDValidity != f.Validity {
			return nil, ErrGone
		}
		section := &imap.FetchItemBodySection{Part: f.Path, Peek: true, Partial: &imap.SectionPartial{Size: int64(left) + 1}}
		got, err := c.Fetch(imap.UIDSetNum(imap.UID(f.UID)), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		if err != nil {
			return nil, err
		}
		if len(got) != 1 || len(got[0].BodySection) != 1 {
			return nil, ErrGone
		}
		raw := got[0].BodySection[0].Bytes
		if left -= len(raw); left < 0 {
			return nil, errSize
		}
		data, err := unpack(raw, f.Encoding)
		if err != nil {
			return nil, fmt.Errorf("the file %q is damaged", f.Name)
		}
		out = append(out, data)
	}
	return out, nil
}

func unpack(raw []byte, encoding string) ([]byte, error) {
	var h message.Header
	h.Set("Content-Transfer-Encoding", encoding)
	e, err := message.New(h, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(e.Body)
}

// Content downloads attachments that Files found.
func (a *Account) Content(ctx context.Context, files []store.MailFile) (out [][]byte, err error) {
	err = a.visit(ctx, func(c *imapclient.Client) error {
		out, err = a.load(c, files)
		return err
	})
	return out, err
}

// Fits reports an error if these are too many or too big for one draft.
func Fits(files []store.MailFile) error {
	if len(files) > maxFiles {
		return fmt.Errorf("at most %d files", maxFiles)
	}
	var total int64
	for _, f := range files {
		total += Bytes(f)
	}
	if total > MaxAttached {
		return errSize
	}
	return nil
}
