package up

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/volcengine/hiagent-go-sdk/utils"
)

func TestProductCodeOnUPActions(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ name, config, want string }{
		{"legacy", "", ""}, {"blank", "  ", ""}, {"configured", "  product-a  ", "product-a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				const header = "X-Trace-Product-Code"
				if got := r.Header.Values(header); (len(got) != 0) != (tc.want != "") || r.Header.Get(header) != tc.want {
					t.Errorf("%s product header = %v", r.URL.Query().Get("Action"), got)
				}
				if strings.Contains(r.Header.Get("Authorization"), "x-trace-product-code") != (tc.want != "") {
					t.Errorf("%s signed headers disagree with product configuration", r.URL.Query().Get("Action"))
				}
				fmt.Fprint(w, `{"Result":{}}`)
			}))
			defer s.Close()
			var client Provider = New(s.URL, "ak", "sk")
			if tc.name != "legacy" {
				client = NewClient(s.URL, "ak", "sk", Options{ProductCode: tc.config})
			}
			if _, err := client.UploadRaw(ctx, UploadRawRequest{ID: "id"}, strings.NewReader("abc")); err != nil {
				t.Fatal(err)
			}
			if err := client.Delete(ctx, DeleteRequest{ID: "id"}); err != nil {
				t.Fatal(err)
			}
			if _, err := client.DownloadKey(ctx, "path"); err != nil {
				t.Fatal(err)
			}
			b, err := client.Download(ctx, "path", "key")
			if err != nil {
				t.Fatal(err)
			}
			b.(io.Closer).Close()
		})
	}
}

func TestHashKeyLookupAndRangedDownload(t *testing.T) {
	hash := strings.Repeat("a", 64)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("Action") {
		case "DownloadKey":
			if q.Get("Sha256") != hash || q.Has("Path") {
				t.Errorf("unexpected key lookup selector %v", q)
			}
			if r.URL.Path != "/up" || r.Method != http.MethodPost {
				t.Errorf("unexpected route %s %s", r.Method, r.URL.Path)
			}
			fmt.Fprint(w, `{"Result":{"Key":"abc","Size":8,"ContentType":"text/plain"}}`)
		case "Download":
			if q.Get("Path") != trickyPath || q.Has("Sha256") || q.Has("IsAnonymous") {
				t.Errorf("unexpected download selector %v", q)
			}
			if r.URL.Path != "/down" || r.Method != http.MethodGet || q.Get("Key") != "abc" || r.Header.Get("Range") != "bytes=2-4" {
				t.Errorf("unexpected download %s %s range %q", r.Method, r.URL, r.Header.Get("Range"))
			}
			w.Header().Set("Content-Range", "bytes 2-4/8")
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "cde")
		default:
			t.Errorf("unexpected action %q", q.Get("Action"))
		}
	}))
	defer s.Close()
	c := NewClient(s.URL, "ak", "sk", Options{})
	ctx := context.Background()
	k, err := c.DownloadKeyBySHA256(ctx, hash)
	if err != nil || k != (DownloadKeyResponse{Key: "abc", Size: 8, ContentType: "text/plain"}) {
		t.Fatalf("download key = %+v, err = %v", k, err)
	}
	resp, err := c.DownloadWithOptions(ctx, DownloadRequest{Path: trickyPath, Key: k.Key, Range: "bytes=2-4"})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || string(b) != "cde" || resp.StatusCode != 206 || resp.Header.Get("Content-Range") != "bytes 2-4/8" {
		t.Fatalf("partial download = %q, %d, %v, err = %v", b, resp.StatusCode, resp.Header, err)
	}
}

func TestDownloadRequiresPathAndKey(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid download reached server")
	}))
	defer s.Close()
	c := NewClient(s.URL, "ak", "sk", Options{})
	for _, req := range []DownloadRequest{{Key: "key"}, {Path: "path", Range: "bytes=2-4"}} {
		if _, err := c.DownloadWithOptions(context.Background(), req); err == nil {
			t.Error("download accepted missing path or key")
		}
	}
}

func TestWholeDownloadRejectsPartialContent(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, "partial content")
	}))
	defer s.Close()
	b, err := New(s.URL, "ak", "sk").Download(context.Background(), "p", "k")
	var apiErr *utils.Error
	if b != nil || !errors.As(err, &apiErr) || apiErr.HTTPCode != http.StatusPartialContent {
		t.Fatalf("expected HTTP 206 error, got %v, %v", b, err)
	}
}

func TestDownloadRangeStatus(t *testing.T) {
	for _, code := range []int{200, 400, 416} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
			}))
			defer s.Close()
			client := NewClient(s.URL, "ak", "sk", Options{})
			resp, err := client.DownloadWithOptions(context.Background(), DownloadRequest{Path: "p", Key: "k", Range: "bytes=99-100"})
			if code == 200 {
				if err != nil || resp.StatusCode != 200 {
					t.Fatalf("expected full response, got %v, %v", resp, err)
				}
				resp.Body.Close()
				return
			}
			var apiErr *utils.Error
			if !errors.As(err, &apiErr) || int(apiErr.HTTPCode) != code || resp != nil {
				t.Fatalf("expected HTTP %d error, got %v", code, err)
			}
		})
	}
}

func TestLongLive(t *testing.T) {
	filename := "notes.txt"
	for _, name := range []*string{nil, &filename} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/up" || r.URL.Query().Get("Action") != "LongLive" || r.URL.Query().Get("Version") != "2022-01-01" {
				t.Errorf("unexpected route %s %s", r.Method, r.URL)
			}
			if r.Header.Get("X-Trace-Product-Code") != "test" || !strings.Contains(r.Header.Get("Authorization"), "x-trace-product-code") {
				t.Error("expected signed product header")
			}
			want := map[string]string{"Path": "path", "ID": "id"}
			if name != nil {
				want["Filename"] = filename
			}
			var got map[string]string
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("request = %v, want %v, err = %v", got, want, err)
			}
			fmt.Fprint(w, `{"Result":{"Path":"stored","Size":12,"Sha256":"hash","ShortLink":"short"}}`)
		}))
		client := NewClient(s.URL, "ak", "sk", Options{ProductCode: "test"})
		resp, err := client.LongLive(context.Background(), LongLiveRequest{Path: "path", ID: "id", Filename: name})
		s.Close()
		if err != nil || resp != (LongLiveResponse{Path: "stored", Size: 12, Sha256: "hash", ShortLink: "short"}) {
			t.Fatalf("LongLive = %+v, err = %v", resp, err)
		}
	}
}
