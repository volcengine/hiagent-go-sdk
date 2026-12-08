package up

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Values with characters that break a naively concatenated query string:
// '&' splits parameters, '+' decodes to a space, '#' starts a fragment.
const (
	trickyFilename = "Q3 report & notes #1+中文.txt"
	trickyID       = "id/with space&x=1"
	trickyPath     = "full/a&b/c d+e.txt"
	trickyKey      = "ab+cd/ef==&g"
)

// captureServer records the query of the last request and replies with body.
func captureServer(t *testing.T, body string) (*httptest.Server, func() (string, url.Values)) {
	t.Helper()
	var (
		gotPath  string
		gotQuery url.Values
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return server, func() (string, url.Values) { return gotPath, gotQuery }
}

func assertQuery(t *testing.T, got url.Values, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got.Get(k) != v {
			t.Errorf("query %s = %q, want %q (full query: %v)", k, got.Get(k), v, got)
		}
	}
}

func TestUploadRawEscapesQueryValues(t *testing.T) {
	t.Parallel()

	server, captured := captureServer(t, `{"ResponseMetadata":{},"Result":{"Path":"p","Size":3,"Sha256":"h"}}`)
	filename := trickyFilename

	resp, err := New(server.URL, "ak", "sk").UploadRaw(context.Background(), UploadRawRequest{
		ID:       trickyID,
		Expire:   "3h",
		Filename: &filename,
	}, strings.NewReader("abc"))

	if err != nil {
		t.Fatalf("UploadRaw: %v", err)
	}
	if resp.Path != "p" {
		t.Fatalf("Path = %q, want p", resp.Path)
	}
	path, query := captured()
	if path != "/up" {
		t.Errorf("path = %q, want /up", path)
	}
	assertQuery(t, query, map[string]string{
		"Action":   "UploadRaw",
		"Version":  "2022-01-01",
		"Id":       trickyID,
		"Expire":   "3h",
		"Filename": trickyFilename,
	})
}

func TestUploadRawOmitsOptionalQueryValues(t *testing.T) {
	t.Parallel()

	server, captured := captureServer(t, `{"ResponseMetadata":{},"Result":{"Path":"p"}}`)

	if _, err := New(server.URL, "ak", "sk").UploadRaw(context.Background(), UploadRawRequest{ID: "id-1"}, strings.NewReader("abc")); err != nil {
		t.Fatalf("UploadRaw: %v", err)
	}
	_, query := captured()
	for _, k := range []string{"Expire", "Filename"} {
		if _, ok := query[k]; ok {
			t.Errorf("query %s present, want omitted (full query: %v)", k, query)
		}
	}
}

func TestDownloadEscapesQueryValues(t *testing.T) {
	t.Parallel()

	server, captured := captureServer(t, "file bytes")

	body, err := New(server.URL, "ak", "sk").Download(context.Background(), trickyPath, trickyKey)

	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	data, _ := io.ReadAll(body)
	if string(data) != "file bytes" {
		t.Fatalf("body = %q, want file bytes", data)
	}
	path, query := captured()
	if path != "/down" {
		t.Errorf("path = %q, want /down", path)
	}
	assertQuery(t, query, map[string]string{
		"Action":  "Download",
		"Version": "2022-01-01",
		"Path":    trickyPath,
		"Key":     trickyKey,
	})
}

func TestDownloadKeyEscapesQueryValues(t *testing.T) {
	t.Parallel()

	server, captured := captureServer(t, `{"ResponseMetadata":{},"Result":{"Key":"k","Size":3}}`)

	resp, err := New(server.URL, "ak", "sk").DownloadKey(context.Background(), trickyPath)

	if err != nil {
		t.Fatalf("DownloadKey: %v", err)
	}
	if resp.Key != "k" {
		t.Fatalf("Key = %q, want k", resp.Key)
	}
	_, query := captured()
	assertQuery(t, query, map[string]string{
		"Action":  "DownloadKey",
		"Version": "2022-01-01",
		"Path":    trickyPath,
	})
}

func TestDeleteRoutesToUp(t *testing.T) {
	t.Parallel()

	server, captured := captureServer(t, `{"ResponseMetadata":{},"Result":{}}`)

	if err := New(server.URL, "ak", "sk").Delete(context.Background(), DeleteRequest{ID: trickyID}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	path, query := captured()
	if path != "/up" {
		t.Errorf("path = %q, want /up", path)
	}
	assertQuery(t, query, map[string]string{"Action": "Delete", "Version": "2022-01-01"})
}

func TestNon200ResponsesReturnErrors(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"Error":{"Code":"AccessDenied","Message":"denied"}}}`)
	}))
	t.Cleanup(server.Close)
	client := New(server.URL, "ak", "sk")
	ctx := context.Background()

	cases := []struct {
		name string
		call func() error
	}{
		{"UploadRaw", func() error {
			_, err := client.UploadRaw(ctx, UploadRawRequest{ID: "id"}, strings.NewReader("x"))
			return err
		}},
		{"Delete", func() error { return client.Delete(ctx, DeleteRequest{ID: "id"}) }},
		{"Download", func() error {
			_, err := client.Download(ctx, "p", "k")
			return err
		}},
		{"DownloadKey", func() error {
			_, err := client.DownloadKey(ctx, "p")
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil {
				t.Fatalf("%s error = nil, want error for HTTP 403", tc.name)
			}
		})
	}
}
