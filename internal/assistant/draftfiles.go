package assistant

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"path"
	"slices"
	"strings"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/store"
)

// folderFile starts the id of a file in a connected folder: file:NAME/PATH.
const folderFile = "file:"

// draftFiles looks up the files for a draft: attachments of mails first, then
// those in folders and those added to the chat. from is of the attachments only.
func (a *Assistant) draftFiles(ctx context.Context, box *mail.Account, ids []string) (files []store.MailFile, from []mail.Message, err error) {
	var attached, kept []string
	for _, id := range ids {
		if strings.HasPrefix(id, folderFile) || strings.HasPrefix(id, uploadMark) {
			kept = append(kept, id)
		} else {
			attached = append(attached, id)
		}
	}
	if files, from, err = box.Files(ctx, attached); err != nil {
		return nil, nil, err
	}
	for _, id := range kept {
		file, err := a.keptFile(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, file)
	}
	return files, from, mail.Fits(files)
}

// keptFile describes a file that is not in the mail, without reading it.
func (a *Assistant) keptFile(ctx context.Context, id string) (store.MailFile, error) {
	var out store.MailFile
	var name string
	var size int64
	if strings.HasPrefix(id, uploadMark) {
		file, err := a.upload(ctx, id)
		if err != nil {
			return out, err
		}
		out.Upload, name, size = id, file.name, file.size
	} else {
		in, at, _ := strings.Cut(strings.TrimPrefix(id, folderFile), "/")
		f := a.folder(in)
		if f == nil {
			return out, fmt.Errorf("there is no folder %q", in)
		}
		entry, err := f.Stat(ctx, at)
		if err != nil {
			return out, err
		}
		out.Stored, out.At, out.Modified = in, entry.Path, entry.Modified
		name, size = path.Base(entry.Path), entry.Size
	}
	if size > mail.MaxAttached {
		return out, fmt.Errorf("%s is too big to attach", name)
	}
	out.Name, out.Size = name, uint32(size)
	// Text could be in any character set, so it goes as plain bytes.
	out.Kind, _, _ = strings.Cut(mime.TypeByExtension(strings.ToLower(path.Ext(name))), ";")
	if out.Kind == "" || strings.HasPrefix(out.Kind, "text/") {
		out.Kind = "application/octet-stream"
	}
	return out, nil
}

// readKept reads the files of a draft that are not in the mail.
func (a *Assistant) readKept(ctx context.Context, files []store.MailFile) error {
	for i, file := range files {
		var err error
		switch {
		case file.Upload != "":
			var held uploaded
			if held, err = a.upload(ctx, file.Upload); err == nil {
				files[i].Data, err = held.data(ctx)
			}
		case file.Stored != "":
			files[i].Data, err = a.readStored(ctx, file)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *Assistant) readStored(ctx context.Context, file store.MailFile) ([]byte, error) {
	f := a.folder(file.Stored)
	if f == nil {
		return nil, errors.New("the folder is not connected")
	}
	entry, err := f.Stat(ctx, file.At)
	if err != nil {
		return nil, err
	}
	// Not another file than the user saw when they agreed.
	if entry.Size != int64(file.Size) || !entry.Modified.Equal(file.Modified) {
		return nil, mail.ErrGone
	}
	data, err := f.Get(ctx, file.At)
	if err == nil && len(data) != int(file.Size) {
		err = errors.New("the file did not arrive whole")
	}
	return data, err
}

// readDraft fills in a copy of a draft with the files that are not in the mail.
func (a *Assistant) readDraft(ctx context.Context, m *store.MailChange) error {
	if m.Draft == nil {
		return nil
	}
	draft := *m.Draft
	draft.Files = slices.Clone(draft.Files)
	m.Draft = &draft
	return a.readKept(ctx, draft.Files)
}
