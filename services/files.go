package services

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"

	"app/models"
	"app/services/contract"
)

// MaxFileBytes is the ceiling for a single stored file (ADR-0008).
const MaxFileBytes = 10 << 20

// DefaultTransitRetention keeps execution input/output files for a day unless
// OWL_TRANSIT_FILE_RETENTION_HOURS overrides it.
const DefaultTransitRetention = 24 * time.Hour

var (
	ErrFileNotFound = &contract.RuntimeError{Code: "file_not_found", Status: 404}
	ErrFileInvalid  = &contract.RuntimeError{Code: "file_invalid", Status: 422}
	ErrFileTooLarge = &contract.RuntimeError{Code: "file_too_large", Status: 413}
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
	// TransitRetention is how long transit files live before the cleanup job
	// removes them.
	TransitRetention time.Duration
}

func NewFileService(store FileStore) *FileService {
	if store == nil {
		store = NewS3Store()
	}
	return &FileService{store: store, TransitRetention: DefaultTransitRetention}
}

func DefaultFileService() *FileService {
	return NewFileService(nil)
}

func (s *FileService) Upload(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
	return s.upload(ctx, token, filename, body, mimeType, models.FileStatusActive, nil)
}

// UploadTransit stores a file that execution can use as input or output. It
// lives under the workspace transit prefix and expires after TransitRetention.
func (s *FileService) UploadTransit(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
	retention := s.TransitRetention
	if retention <= 0 {
		retention = DefaultTransitRetention
	}
	expires := time.Now().Add(retention)

	return s.upload(ctx, token, filename, body, mimeType, models.FileStatusTransit, &expires)
}

func (s *FileService) upload(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType, status string, expiresAt *time.Time) (*models.FileRecord, error) {
	if token == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "A runtime token is required to upload a file.")
	}
	name := safeFilename(filename)
	if name == "" || len(body) == 0 {
		return nil, contract.Errorf(ErrFileInvalid, "A filename and non-empty file content are required.")
	}
	if len(body) > MaxFileBytes {
		return nil, contract.Errorf(ErrFileTooLarge, "Files may not exceed 10 MiB.")
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(body)
	}

	record := &models.FileRecord{
		WorkspaceID: token.WorkspaceID,
		Disk:        "s3",
		Path:        newFilePath(token.WorkspaceID, name, status),
		Filename:    name,
		Mime:        &mimeType,
		Size:        int64(len(body)),
		Status:      status,
		ExpiresAt:   expiresAt,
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
		return nil, nil, contract.Errorf(ErrFileNotFound, "File %d does not exist.", fileID)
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

// CleanupExpiredTransit removes transit files whose retention has passed,
// deleting both the stored object and its row. It works in bounded batches so
// a large backlog never loads at once.
func (s *FileService) CleanupExpiredTransit(ctx context.Context, now time.Time) (int64, error) {
	const batch = 200
	var deleted int64
	for {
		records, err := model.Query[models.FileRecord]().
			WhereEq("status", models.FileStatusTransit).
			WhereLt("expires_at", now).
			OrderBy("id").
			Limit(batch).
			Get(ctx)
		if err != nil {
			return deleted, err
		}
		for _, record := range records {
			if err := s.store.Delete(ctx, record.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return deleted, err
			}
			n, err := model.Query[models.FileRecord]().
				WhereEq("id", record.ID).
				WhereEq("status", models.FileStatusTransit).
				Delete(ctx)
			if err != nil {
				return deleted, err
			}
			deleted += n
		}
		if len(records) < batch {
			return deleted, nil
		}
	}
}

func (s *FileService) find(ctx context.Context, token *models.RuntimeToken, fileID int64) (*models.FileRecord, error) {
	if token == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "A runtime token is required.")
	}
	record, err := model.Query[models.FileRecord]().Scope(models.FileForWorkspace(token.WorkspaceID)).WhereEq("id", fileID).First(ctx)
	if isNotFound(err) {
		return nil, contract.Errorf(ErrFileNotFound, "File %d does not exist.", fileID)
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

func newFilePath(workspaceID int64, filename, status string) string {
	ext := strings.ToLower(path.Ext(filename))
	if len(ext) > 10 || ext != "" && !isExt(ext) {
		ext = ""
	}
	prefix := (&models.FileRecord{WorkspaceID: workspaceID}).StoragePrefix()
	if status == models.FileStatusTransit {
		prefix += "transit/"
	}
	return prefix + str.Random(24) + ext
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
