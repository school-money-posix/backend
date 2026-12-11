package avatar

type UploadRequest struct {
	ContentType string `json:"contentType" binding:"required"`
}

type UploadResponse struct {
	UploadURL string `json:"uploadUrl"`
}
