package connect

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/documents"
)

// DocumentService and the name of a folder is what its requests are counted as.
const DocumentService = "files "

var folderName = regexp.MustCompile(`^[a-z0-9_-]{1,30}$`)

// FolderSettings are what the page may show of a folder.
type FolderSettings struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	User   string `json:"user"`
	For    string `json:"for"`
	Access string `json:"access,omitempty"` // "write" to save new files, "manage" or "full"
	Own    bool   `json:"own,omitempty"`    // for the assistant's own use
	Read   bool   `json:"read,omitempty"`   // she may read what is in the files
}

// Folder is a folder with its password, as it is sent here and kept in the file.
type Folder struct {
	FolderSettings
	Password string `json:"password"`
}

// ShownFolder is a folder as the page lists it.
type ShownFolder struct {
	FolderSettings
	Problem string `json:"problem,omitempty"` // why it is not in use
}

func (f Folder) build() (*documents.Folder, error) {
	if !folderName.MatchString(f.Name) {
		return nil, refuse(ErrInput, "a name is small letters, digits, - and _")
	}
	if strings.TrimSpace(f.User) == "" || f.Password == "" {
		return nil, refuse(ErrInput, "enter the user and password; the password is asked for again when the address or user changes")
	}
	out, err := documents.New(f.Name, f.URL, strings.TrimSpace(f.User), f.Password, f.For)
	if err != nil {
		return nil, refuse(ErrInput, "%v", err)
	}
	if !slices.Contains([]string{"", "read", "write", "manage", "full"}, f.Access) {
		return nil, refuse(ErrInput, "access is read, write, manage or full")
	}
	out.Own = f.Own
	out.Read = f.Read || f.Own
	out.Full = f.Own || f.Access == "full"
	out.Manage = out.Full || f.Access == "manage"
	out.Writable = out.Manage || f.Access == "write"
	return out, nil
}

// useFolders adds these to links.
func (m *Manager) useFolders(all []Folder, links *assistant.Connections) {
	bad := map[string]string{}
	for _, one := range all {
		m.Secrets.Add(one.Password)
		f, err := one.build()
		if err != nil {
			bad[one.Name] = err.Error()
			continue
		}
		if m.Count != nil {
			m.Count(assistant.Connections{Documents: []*documents.Folder{f}})
		}
		links.Documents = append(links.Documents, f)
	}
	m.badFolders = bad
}

// Documents returns the folders. Nothing in it is a secret.
func (m *Manager) Documents() []ShownFolder {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ShownFolder{}
	for _, one := range m.all.Folders {
		out = append(out, ShownFolder{FolderSettings: one.FolderSettings, Problem: m.badFolders[one.Name]})
	}
	return out
}

// SaveFolder connects a new folder, or changes the one of that name, if it can
// be listed. Without a password a change keeps the old one.
func (m *Manager) SaveFolder(ctx context.Context, in Folder, change bool) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	i, in, err := entry(all.Folders, in, change)
	if err != nil {
		return err
	}
	f, err := in.build()
	if err != nil {
		return err
	}
	if err := oneOwn(all.Folders, in); err != nil {
		return err
	}
	m.Secrets.Add(in.Password)
	if _, err := f.List(ctx, ""); err != nil {
		return refuse(ErrConnect, "%s", m.Secrets.Censor(err.Error()))
	}
	var gone assistant.Gone
	if i >= 0 && moved(all.Folders[i], in) {
		gone.Folders = []string{in.Name}
	}
	if i < 0 {
		all.Folders = append(all.Folders, in)
	} else {
		all.Folders[i] = in
	}
	return m.worked(DocumentService+in.Name, m.save(all, gone))
}

// entry finds where a folder is kept, -1 for a new one, and fills in the
// password that is kept for the same address and user.
func entry(all []Folder, in Folder, change bool) (int, Folder, error) {
	i := slices.IndexFunc(all, func(one Folder) bool { return one.Name == in.Name })
	switch {
	case change && i < 0:
		return i, in, ErrNone
	case !change && i >= 0:
		return i, in, refuse(ErrThere, "there is a folder %q already", in.Name)
	case change && in.Password == "" && in.URL == all[i].URL && in.User == all[i].User:
		in.Password = all[i].Password
	}
	return i, in, nil
}

// oneOwn reports an error if another folder is for her own use already.
func oneOwn(all []Folder, in Folder) error {
	if in.Own && slices.ContainsFunc(all, func(one Folder) bool { return one.Own && one.Name != in.Name }) {
		return refuse(ErrThere, "there is a folder for Daisy's own use already")
	}
	return nil
}

// moved reports whether what waits for a tap could now end up somewhere else, or
// may not be done at all.
func moved(was, now Folder) bool {
	return was.URL != now.URL || was.User != now.User || (was.Access != now.Access || was.Own != now.Own)
}

// RemoveFolder disconnects a folder and forgets its password.
func (m *Manager) RemoveFolder(name string) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	n := len(all.Folders)
	all.Folders = slices.DeleteFunc(all.Folders, func(one Folder) bool { return one.Name == name })
	if len(all.Folders) == n {
		return ErrNone
	}
	return m.save(all, assistant.Gone{Folders: []string{name}})
}
