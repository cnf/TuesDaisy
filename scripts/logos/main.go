// Command logos fetches the logos listed in logos.json from their owners, to be
// built into Daisy. They are not kept in git. One that cannot be had, or has
// changed, is left out with a warning, and Daisy shows her own icon instead.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	dir   = "internal/server/static/logos"
	limit = 32 << 20
)

type logo struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`           // of what the address gives
	Member string `json:"member,omitempty"` // the file in it, if that is a zip
}

func main() {
	data, err := os.ReadFile("logos.json")
	if err != nil {
		log.Fatal(err)
	}
	var all []logo
	if err := json.Unmarshal(data, &all); err != nil {
		log.Fatal(err)
	}
	if err := errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, 0o750)); err != nil {
		log.Fatal(err)
	}
	client := &http.Client{Timeout: time.Minute}
	for _, l := range all {
		if err := fetch(client, l); err != nil {
			log.Printf("warning: no %s logo: %v", l.Name, err)
		}
	}
}

func fetch(client *http.Client, l logo) error {
	req, err := http.NewRequest(http.MethodGet, l.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "TuesDaisy build")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit))
	if err := errors.Join(err, res.Body.Close()); err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != l.SHA256 {
		return fmt.Errorf("the file at %s has changed", l.URL)
	}
	if l.Member != "" {
		if data, err = unzip(data, l.Member); err != nil {
			return err
		}
	}
	name := l.Name
	if filepath.Ext(name) == "" {
		name += ".svg"
	}
	return os.WriteFile(filepath.Join(dir, name), data, 0o600)
}

func unzip(data []byte, name string) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	f, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(f, limit))
	return out, errors.Join(err, f.Close())
}
