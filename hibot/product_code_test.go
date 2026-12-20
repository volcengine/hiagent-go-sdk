package hibot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProductCodeIsTrimmedAndSentBeforeTOPSigning(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get(ProductCodeHeader); got != "product-a" {
			t.Fatalf("%s = %q, want product-a", ProductCodeHeader, got)
		}
		authorization := r.Header.Get("Authorization")
		if !strings.Contains(authorization, "x-trace-product-code") {
			t.Fatalf("Authorization SignedHeaders does not include product code: %q", authorization)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if _, exists := body["ProductCode"]; exists {
			t.Fatalf("product code must not be injected into body: %#v", body)
		}
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-product"},"Result":{"Items":[{"ID":"model-1"}]}}`)
	}))
	defer server.Close()

	client, err := NewClient(Config{
		Endpoint:    server.URL,
		AccessKey:   "ak",
		SecretKey:   "sk",
		WorkspaceID: "workspace-1",
		ProductCode: "  product-a  ",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if _, err := client.V1.Models.Get(context.Background(), V1ModelGetParams{ID: "model-1"}); err != nil {
		t.Fatalf("get model: %v", err)
	}
}

func TestProductCodeBlankValueIsOmitted(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get(ProductCodeHeader); got != "" {
			t.Fatalf("%s = %q, want omitted", ProductCodeHeader, got)
		}
		_, _ = fmt.Fprint(w, `{"ResponseMetadata":{"RequestId":"req-no-product"},"Result":{"Items":[{"ID":"model-1"}]}}`)
	}))
	defer server.Close()

	client, err := NewClient(Config{
		Endpoint:    server.URL,
		AccessKey:   "ak",
		SecretKey:   "sk",
		WorkspaceID: "workspace-1",
		ProductCode: "   ",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if _, err := client.V1.Models.Get(context.Background(), V1ModelGetParams{ID: "model-1"}); err != nil {
		t.Fatalf("get model: %v", err)
	}
}

func TestProductCodeControlCharacterIsRejected(t *testing.T) {
	t.Parallel()

	_, err := NewClient(Config{
		Endpoint:    "http://localhost",
		AccessKey:   "ak",
		SecretKey:   "sk",
		WorkspaceID: "workspace-1",
		ProductCode: "product\ncode",
	})
	if err == nil || !strings.Contains(err.Error(), "product code") {
		t.Fatalf("error = %v, want product code validation error", err)
	}
}
