package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

var downloadTool = tool("file_download", "Download a file, such as a PDF, from a web address that the user wrote or a search gave. It is held for you: you get an id for file_save or mail_draft. You cannot read it.",
	`"url":{"type":"string"},"title":{"type":"string","description":"file name; omit to keep that of the site"}`, `"url"`)

func (a *Assistant) download(ctx context.Context, t *turn, in input) (string, error) {
	if t.unattended {
		return "", errors.New("files are only downloaded when the user asks in the chat")
	}
	key := address(in.URL)
	if key == "" {
		return "", fmt.Errorf("not a web address: %q", in.URL)
	}
	if ok, err := a.mayOpen(key); err != nil {
		return "", err
	} else if !ok {
		return "", errors.New("only addresses the user wrote or search results can be downloaded; ask the user for the link")
	}
	if t.fetched++; t.fetched > maxFetches {
		return "", fmt.Errorf("at most %d pages and files per message", maxFetches)
	}
	raw := in.URL
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	file, failed := a.Web.Download(ctx, raw, MaxUpload)
	record := store.Fetch{ID: store.NewID("u"), MessageID: t.current, URL: raw, Title: file.Name, At: a.Now().UTC().Truncate(time.Millisecond)}
	if failed != nil {
		record.Error = failed.Error()
	}
	if _, err := a.Store.PutFetch(record); err != nil {
		return "", err
	}
	if failed != nil {
		return "", failed
	}
	if in.Title != "" {
		file.Name = in.Title
	}
	id, err := a.Upload(ctx, file.Name, file.Data)
	if err != nil {
		return "", err
	}
	// The name can be the site's choice.
	t.readWeb, t.foreign, t.web = true, true, append(t.web, key)
	if t.downloaded == nil {
		t.downloaded = map[string]string{}
	}
	t.downloaded[id] = raw
	return fromWeb(fmt.Sprintf("Downloaded %s (%d kB), held as %s", calendar.Plain(file.Name), (len(file.Data)+1023)/1024, id)), nil
}
