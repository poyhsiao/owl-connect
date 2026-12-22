package providers

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"app/models"
)

// ProviderStringValue renders a decoded JSON scalar as a string. Providers use
// it when joining or forwarding loosely typed upstream values.
func ProviderStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

// JSEncode matches encodeURIComponent for URL query values, including the
// characters Go's QueryEscape encodes differently (space and !'()*).
func JSEncode(value string) string {
	var b strings.Builder
	for i := range value {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.ContainsRune("-_.~!'()*", rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}

	return b.String()
}

// TransitUploader stores a generated artifact in transit file storage. The
// root assembles it from the files service so provider executors never reach
// the service locator.
type TransitUploader func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
