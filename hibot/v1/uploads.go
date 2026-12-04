package v1

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"path/filepath"
	"strings"

	"github.com/volcengine/hiagent-go-sdk/hibot/internal/request"
	"github.com/volcengine/hiagent-go-sdk/hibot/internal/version"
)

const (
	// upPath is where the TOP gateway mounts the default UP service; the root
	// path does not accept UP Actions.
	upPath = "/up"
	// uploadFilePath is the hibot-server route for UploadFile.
	uploadFilePath = "/v1/files/upload"

	uploadFileFormField        = "file"
	uploadFileContentTypeField = "contentType"
)

type UploadsService struct{ client *Client }

// UploadFile uploads a file through hibot-server and returns its FileID.
// Pass the FileID as V1MessageFile.FileID to attach the file to a chat.
//
// The body is buffered in memory because the request signature covers it.
func (s *UploadsService) UploadFile(ctx context.Context, params V1UploadFileParams, body io.Reader) (*V1UploadFile, error) {
	filename := strings.TrimSpace(params.Filename)
	if filename == "" {
		return nil, errors.New("hibot: upload filename is required")
	}
	if body == nil {
		return nil, errors.New("hibot: upload body is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	form, contentType, err := buildUploadFileForm(filepath.Base(filename), params.ContentType, contextReader{ctx, body})
	if err != nil {
		return nil, err
	}
	var result V1UploadFile
	if err := s.client.requester.DoRawAction(ctx, request.Action{
		Service:         s.client.services.Server,
		Version:         version.Server,
		Action:          "UploadFile",
		Path:            uploadFilePath,
		WorkspaceHeader: true,
	}, form.Bytes(), contentType, nil, &result); err != nil {
		return nil, err
	}
	if result.FileID == "" {
		return nil, errors.New("hibot: upload file response missing FileID")
	}
	return &result, nil
}

// buildUploadFileForm encodes body as the multipart form hibot-server expects:
// the file under "file" and an optional "contentType" field.
func buildUploadFileForm(filename, contentType string, body io.Reader) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile(uploadFileFormField, filename)
	if err != nil {
		return nil, "", fmt.Errorf("hibot: create upload form: %w", err)
	}
	if _, err := io.Copy(part, body); err != nil {
		return nil, "", fmt.Errorf("hibot: read upload body: %w", err)
	}
	if contentType = strings.TrimSpace(contentType); contentType != "" {
		if err := writer.WriteField(uploadFileContentTypeField, contentType); err != nil {
			return nil, "", fmt.Errorf("hibot: write upload content type: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("hibot: close upload form: %w", err)
	}
	return &buf, writer.FormDataContentType(), nil
}

// UploadBlob uploads raw bytes directly to the UP service. It stays the
// documented way to upload Skill and Resource blobs until UploadFile has been
// verified through the TOP gateway. UploadFile's FileID is the same UP BlobID.
func (s *UploadsService) UploadBlob(ctx context.Context, params V1UploadBlobParams, body io.Reader) (*V1UploadBlob, error) {
	if params.Filename == "" {
		return nil, errors.New("hibot: upload filename is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var data []byte
	if body != nil {
		var err error
		if data, err = io.ReadAll(contextReader{ctx, body}); err != nil {
			return nil, fmt.Errorf("hibot: read upload body: %w", err)
		}
	}
	// Only the default "up" service gets the /up prefix. A custom UpService
	// keeps the endpoint path as configured (e.g. an Endpoint already ending
	// in /up), as it always has.
	path := ""
	if s.client.services.UP == version.UPService {
		path = upPath
	}
	var result V1UploadBlob
	if err := s.client.requester.DoRawAction(ctx, request.Action{
		Service: s.client.services.UP,
		Version: version.UP,
		Action:  "UploadBlob",
		Path:    path,
	}, data, params.ContentType, map[string]string{
		"Filename": params.Filename,
	}, &result); err != nil {
		return nil, err
	}
	if result.BlobID == "" {
		return nil, errors.New("hibot: upload blob response missing BlobID")
	}
	return &result, nil
}

// contextReader stops reading once ctx is done, so a cancelled upload does not
// keep draining a large reader into memory.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
