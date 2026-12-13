package avatar

type UploadRequest struct {
	ContentType string `json:"contentType" binding:"required,oneof=image/jpeg image/png"`
	Size        int64  `json:"size" binding:"required,min=1,max=1048576"`
}

type UploadResponse struct {
	UploadURL string `json:"uploadUrl"`
}
