package hibot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUploadFileSendsMultipartToHibotServer(t *testing.T) {
	t.Parallel()

	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/files/upload" {
			t.Errorf("path = %q, want /v1/files/upload", r.URL.Path)
		}
		if got := r.URL.Query().Get("Action"); got != "UploadFile" {
			t.Errorf("Action = %q, want UploadFile", got)
		}
		if got := r.URL.Query().Get("Version"); got != defaultServerVersion {
			t.Errorf("Version = %q, want %s", got, defaultServerVersion)
		}
		if got := r.Header.Get("X-Top-Service"); got != defaultServerService {
			t.Errorf("X-Top-Service = %q, want %s", got, defaultServerService)
		}
		if got := r.Header.Get("X-Top-Workspace-Id"); got != "workspace-ops-prod" {
			t.Errorf("X-Top-Workspace-Id = %q, want workspace-ops-prod", got)
		}
		if got := r.Header.Get("Authorization"); got == "" {
			t.Errorf("Authorization header is empty, want a signed request")
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("form file: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer file.Close()
		data, _ := io.ReadAll(file)
		if header.Filename != "report.pdf" || string(data) != "pdf bytes" {
			t.Errorf("file = %q (%q), want report.pdf (pdf bytes)", header.Filename, data)
		}
		if got := r.FormValue("contentType"); got != "application/pdf" {
			t.Errorf("contentType = %q, want application/pdf", got)
		}
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-1"},"Result":{"FileID":"file-1","Name":"report.pdf","ContentType":"application/pdf","SizeBytes":9}}`)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)

	// Act
	file, err := client.V1.Uploads.UploadFile(context.Background(), V1UploadFileParams{
		Filename:    "dir/report.pdf",
		ContentType: "application/pdf",
	}, strings.NewReader("pdf bytes"))

	// Assert
	if err != nil {
		t.Fatalf("upload file: %v", err)
	}
	want := V1UploadFile{FileID: "file-1", Name: "report.pdf", ContentType: "application/pdf", SizeBytes: 9}
	if *file != want {
		t.Fatalf("file = %#v, want %#v", *file, want)
	}
}

func TestUploadFileOmitsContentTypeFieldWhenEmpty(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		if _, ok := r.MultipartForm.Value["contentType"]; ok {
			t.Errorf("contentType field present, want omitted")
		}
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-1"},"Result":{"FileID":"file-1"}}`)
	}))
	defer server.Close()

	file, err := newTestClient(t, server.URL).V1.Uploads.UploadFile(context.Background(), V1UploadFileParams{
		Filename: "notes.txt",
	}, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("upload file: %v", err)
	}
	if file.FileID != "file-1" {
		t.Fatalf("FileID = %q, want file-1", file.FileID)
	}
}

func TestUploadFileRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, "http://127.0.0.1:1")
	cases := []struct {
		name   string
		params V1UploadFileParams
		body   io.Reader
	}{
		{name: "missing filename", params: V1UploadFileParams{}, body: strings.NewReader("x")},
		{name: "blank filename", params: V1UploadFileParams{Filename: "  "}, body: strings.NewReader("x")},
		{name: "nil body", params: V1UploadFileParams{Filename: "a.txt"}, body: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := client.V1.Uploads.UploadFile(context.Background(), tc.params, tc.body); err == nil {
				t.Fatalf("UploadFile error = nil, want validation error")
			}
		})
	}
}

func TestUploadFileFailsWhenResponseMissingFileID(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-1"},"Result":{}}`)
	}))
	defer server.Close()

	_, err := newTestClient(t, server.URL).V1.Uploads.UploadFile(context.Background(), V1UploadFileParams{
		Filename: "a.txt",
	}, strings.NewReader("x"))
	if err == nil || !strings.Contains(err.Error(), "FileID") {
		t.Fatalf("err = %v, want missing FileID error", err)
	}
}

func TestUploadFileReturnsAPIError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-1","Error":{"Code":"InvalidParameter","Message":"file is required"}}}`)
	}))
	defer server.Close()

	_, err := newTestClient(t, server.URL).V1.Uploads.UploadFile(context.Background(), V1UploadFileParams{
		Filename: "a.txt",
	}, strings.NewReader("x"))
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "InvalidParameter" {
		t.Fatalf("err = %v, want APIError InvalidParameter", err)
	}
}

func TestUploadBlobUsesUpSubPathForCustomServiceName(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up" {
			t.Errorf("path = %q, want /up", r.URL.Path)
		}
		if got := r.Header.Get("X-Top-Service"); got != "private-up" {
			t.Errorf("X-Top-Service = %q, want private-up", got)
		}
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-1"},"Result":{"BlobID":"blob-1"}}`)
	}))
	defer server.Close()
	client, err := NewClient(Config{
		Endpoint:    server.URL,
		AccessKey:   "ak",
		SecretKey:   "sk",
		WorkspaceID: "workspace-ops-prod",
		UpService:   "private-up",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	if _, err := client.V1.Uploads.UploadBlob(context.Background(), V1UploadBlobParams{Filename: "a.zip"}, strings.NewReader("x")); err != nil {
		t.Fatalf("upload blob: %v", err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("disk gone") }

func TestUploadFileWrapsBodyReadError(t *testing.T) {
	t.Parallel()

	_, err := newTestClient(t, "http://127.0.0.1:1").V1.Uploads.UploadFile(context.Background(), V1UploadFileParams{
		Filename: "a.txt",
	}, failingReader{})
	if err == nil || !strings.Contains(err.Error(), "disk gone") {
		t.Fatalf("err = %v, want wrapped read error", err)
	}
}
