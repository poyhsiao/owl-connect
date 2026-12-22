package files

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	stdmime "mime"
	"net/http"
	"os"
	"strconv"

	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/contract"
)

type multipartUpload struct {
	File *web.Upload `json:"file"`
}

type jsonUpload struct {
	Filename      string `json:"filename"`
	ContentBase64 string `json:"contentBase64"`
	Mime          string `json:"mime"`
}

// Upload handles POST /v1/files: multipart field "file" or JSON base64.
func Upload(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	if token == nil {
		return failRuntime(contract.ErrPolicyDenied)
	}

	var filename, mimeType string
	var body []byte
	var err error
	if r.IsJSON() {
		var input jsonUpload
		if err = r.JSONInto(&input); err != nil {
			return failRuntime(runtimeErr("file_invalid", 422, "Invalid JSON upload body."))
		}
		filename, mimeType = input.Filename, input.Mime
		body, err = base64.StdEncoding.DecodeString(input.ContentBase64)
	} else {
		var form multipartUpload
		form, err = r.Bind[multipartUpload]()
		if err == nil && form.File == nil {
			err = runtimeErr("file_invalid", 422, "Missing multipart field file.")
		}
		if err == nil {
			if form.File.Size > contract.MaxFileBytes {
				return failRuntime(runtimeErr("file_too_large", 413, "Files may not exceed 10 MiB."))
			}
			filename, mimeType = form.File.Name, form.File.ContentType()
			var f *os.File
			f, err = form.File.Open()
			if err == nil {
				defer f.Close()
				body, err = io.ReadAll(io.LimitReader(f, contract.MaxFileBytes+1))
			}
		}
	}
	if err != nil {
		return failRuntime(err)
	}

	record, err := services.From(r).Files.Upload(r, token, filename, body, mimeType)
	if err != nil {
		return failRuntime(err)
	}
	return web.Created(record)
}

// Download handles GET /v1/files/{fileId}, returning the stored bytes.
func Download(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	fileID, err := strconv.ParseInt(r.PathValue("fileId"), 10, 64)
	if err != nil || fileID <= 0 {
		return failRuntime(runtimeErr("file_not_found", 404, "File does not exist."))
	}
	record, body, err := services.From(r).Files.Download(r, token, fileID)
	if err != nil {
		return failRuntime(err)
	}
	contentType := "application/octet-stream"
	if record.Mime != nil && *record.Mime != "" {
		contentType = *record.Mime
	}
	resp := &web.Response{
		Status: http.StatusOK,
		Header: http.Header{
			"Content-Type":        []string{contentType},
			"Content-Disposition": []string{stdmime.FormatMediaType("attachment", map[string]string{"filename": record.Filename})},
		},
		Body: body,
	}
	return resp
}

// Delete handles DELETE /v1/files/{fileId} and returns 204.
func Delete(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	fileID, err := strconv.ParseInt(r.PathValue("fileId"), 10, 64)
	if err != nil || fileID <= 0 {
		return failRuntime(runtimeErr("file_not_found", 404, "File does not exist."))
	}
	if err := services.From(r).Files.Delete(r, token, fileID); err != nil {
		return failRuntime(err)
	}
	return web.NoContent()
}

type runtimeError struct {
	code    string
	status  int
	message string
}

func (e *runtimeError) Error() string { return e.message }

func runtimeErr(code string, status int, format string, args ...any) error {
	return &runtimeError{code: code, status: status, message: fmt.Sprintf(format, args...)}
}

func failRuntime(err error) *web.Response {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		resp := web.JSON(map[string]any{"errorCode": re.Code, "error": re.Message})
		resp.Status = re.Status
		return resp
	}
	var fe *runtimeError
	if errors.As(err, &fe) {
		resp := web.JSON(map[string]any{"errorCode": fe.code, "error": fe.message})
		resp.Status = fe.status
		return resp
	}
	resp := web.JSON(map[string]any{"errorCode": "internal_error", "error": err.Error()})
	resp.Status = http.StatusInternalServerError
	return resp
}
