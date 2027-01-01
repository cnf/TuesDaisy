package model

import (
	"encoding/base64"
	"strings"
)

// File is a picture or document to show the model. Secrets in it are not taken
// out, as they are from text.
type File struct {
	Name, Kind string // Kind is the media type
	Data       []byte
}

// part is the file as the chat completions API takes it.
func (f File) part() map[string]any {
	data := "data:" + f.Kind + ";base64," + base64.StdEncoding.EncodeToString(f.Data)
	if strings.HasPrefix(f.Kind, "image/") {
		return map[string]any{"type": "image_url", "image_url": map[string]string{"url": data}}
	}
	return map[string]any{"type": "file", "file": map[string]string{"filename": f.Name, "file_data": data}}
}
