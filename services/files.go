package services

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"

	"app/models"
)

// MaxFileBytes is the ceiling for a single stored file (ADR-0008).
const MaxFileBytes = 10 << 20

var (
	ErrFileNotFound = &RuntimeError{Code: "file_not_found", Status: 404}
	ErrFileInvalid  = &RuntimeError{Code: "file_invalid", Status: 422}
	ErrFileTooLarge = &RuntimeError{Code: "file_too_large", Status: 413}
)

// FileStore holds file content; keys always begin with a workspace prefix.
type FileStore interface {
	Put(ctx context.Context, key string, body []byte, mime string) error
	Get(ctx context.Context, key string) ([]byte, string, error)
	Delete(ctx context.Context, key string) error
}

// S3Store writes to the framework s3 disk configured by AWS_* env vars.
type S3Store struct {
	disk *storage.Disk
}

func NewS3Store() *S3Store {
	return &S3Store{disk: storage.Use("s3")}
}

func (s *S3Store) Put(ctx context.Context, key string, body []byte, _ string) error {
	return s.disk.Put(ctx, key, body)
}

func (s *S3Store) Get(ctx context.Context, key string) ([]byte, string, error) {
	body, err := s.disk.GetWithLimit(ctx, key, MaxFileBytes)
	if err != nil {
		return nil, "", err
	}
	mimeType, _ := s.disk.MimeType(ctx, key)
	return body, mimeType, nil
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	return s.disk.Delete(ctx, key)
}

// FileService persists file metadata and keeps every object inside its
// workspace prefix. Cross-workspace IDs are reported as missing.
type FileService struct {
	store FileStore
}

func NewFileService(store FileStore) *FileService {
	if store == nil {
		store = NewS3Store()
	}
	return &FileService{store: store}
}

func DefaultFileService() *FileService {
	return NewFileService(nil)
}

func (s *FileService) Upload(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
	if token == nil {
		return nil, runtimeErr(ErrPolicyDenied, "A runtime token is required to upload a file.")
	}
	name := safeFilename(filename)
	if name == "" || len(body) == 0 {
		return nil, runtimeErr(ErrFileInvalid, "A filename and non-empty file content are required.")
	}
	if len(body) > MaxFileBytes {
		return nil, runtimeErr(ErrFileTooLarge, "Files may not exceed 10 MiB.")
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(body)
	}

	record := &models.FileRecord{
		WorkspaceID: token.WorkspaceID,
		Disk:        "s3",
		Path:        newFilePath(token.WorkspaceID, name),
		Filename:    name,
		Mime:        &mimeType,
		Size:        int64(len(body)),
		Status:      "active",
	}
	if err := s.store.Put(ctx, record.Path, body, mimeType); err != nil {
		return nil, err
	}
	if err := model.Create(ctx, record); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *FileService) Download(ctx context.Context, token *models.RuntimeToken, fileID int64) (*models.FileRecord, []byte, error) {
	record, err := s.find(ctx, token, fileID)
	if err != nil {
		return nil, nil, err
	}
	body, mimeType, err := s.store.Get(ctx, record.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, runtimeErr(ErrFileNotFound, "File %d does not exist.", fileID)
	}
	if err != nil {
		return nil, nil, err
	}
	if record.Mime == nil && mimeType != "" {
		record.Mime = &mimeType
	}
	return record, body, nil
}

func (s *FileService) Delete(ctx context.Context, token *models.RuntimeToken, fileID int64) error {
	record, err := s.find(ctx, token, fileID)
	if err != nil {
		return err
	}
	if err := s.store.Delete(ctx, record.Path); err != nil {
		return err
	}
	_, err = model.Query[models.FileRecord]().Scope(models.FileForWorkspace(token.WorkspaceID)).WhereEq("id", fileID).Delete(ctx)
	return err
}

func (s *FileService) find(ctx context.Context, token *models.RuntimeToken, fileID int64) (*models.FileRecord, error) {
	if token == nil {
		return nil, runtimeErr(ErrPolicyDenied, "A runtime token is required.")
	}
	record, err := model.Query[models.FileRecord]().Scope(models.FileForWorkspace(token.WorkspaceID)).WhereEq("id", fileID).First(ctx)
	if isNotFound(err) {
		return nil, runtimeErr(ErrFileNotFound, "File %d does not exist.", fileID)
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func safeFilename(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if name == "." || name == ".." || len(name) > 255 {
		return ""
	}
	if strings.ContainsAny(name, "\x00\r\n") {
		return ""
	}
	return name
}

func newFilePath(workspaceID int64, filename string) string {
	ext := strings.ToLower(path.Ext(filename))
	if len(ext) > 10 || ext != "" && !isExt(ext) {
		ext = ""
	}
	return (&models.FileRecord{WorkspaceID: workspaceID}).StoragePrefix() + str.Random(24) + ext
}

func isExt(ext string) bool {
	for _, c := range ext[1:] {
		if c < 'a' || c > 'z' {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return len(ext) > 1
}
