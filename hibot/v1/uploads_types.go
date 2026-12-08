package v1

// V1UploadFile is the result of UploadsService.UploadFile.
type V1UploadFile struct {
	// FileID is the UP BlobID. Pass it as V1MessageFile.FileID in Chat.
	FileID      string `json:"FileID"`
	Name        string `json:"Name,omitempty"`
	ContentType string `json:"ContentType,omitempty"`
	SizeBytes   int64  `json:"SizeBytes,omitempty"`
}

type V1UploadFileParams struct {
	// Filename is required; only its base name is sent.
	Filename string `json:"-"`
	// ContentType is optional. The server does not infer it: it only echoes
	// the value back in V1UploadFile.ContentType, so set it when Chat needs it.
	ContentType string `json:"-"`
}

type V1UploadBlob struct {
	BlobID string `json:"BlobID"`
}

type V1UploadBlobParams struct {
	Filename    string `json:"-"`
	ContentType string `json:"-"`
}
