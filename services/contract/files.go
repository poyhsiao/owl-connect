package contract

// MaxFileBytes is the ceiling for a single stored file (ADR-0008). It is
// shared by the file store and the mail attachment downloader.
const MaxFileBytes = 10 << 20

// File errors are shared by the file store, the mail attachment path and the
// HTTP file handlers.
var (
	ErrFileNotFound = &RuntimeError{Code: "file_not_found", Status: 404}
	ErrFileInvalid  = &RuntimeError{Code: "file_invalid", Status: 422}
	ErrFileTooLarge = &RuntimeError{Code: "file_too_large", Status: 413}
)
