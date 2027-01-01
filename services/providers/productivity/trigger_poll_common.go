package productivity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const maximumPollEventsPerPage = 100

type triggerPollResponse struct {
	Data   any
	Status int
}

func triggerPollCall(
	ctx context.Context,
	client *http.Client,
	baseURL, credentials, label, method, path string,
	query url.Values,
	body any,
) (triggerPollResponse, error) {
	return triggerPollCallAuth(ctx, client, baseURL, credentials, label, false, method, path, query, body)
}

func triggerPollCallWithHeaders(
	ctx context.Context,
	client *http.Client,
	baseURL, credentials, label, method, path string,
	query url.Values,
	body any,
	extraHeaders map[string]string,
) (triggerPollResponse, error) {
	return triggerPollCallAuthHeaders(ctx, client, baseURL, credentials, label, false, method, path, query, body, extraHeaders)
}

func triggerPollCallAuth(
	ctx context.Context,
	client *http.Client,
	baseURL, credentials, label string,
	rawAPIKey bool,
	method, path string,
	query url.Values,
	body any,
) (triggerPollResponse, error) {
	return triggerPollCallAuthHeaders(ctx, client, baseURL, credentials, label, rawAPIKey, method, path, query, body, nil)
}

func triggerPollCallAuthHeaders(
	ctx context.Context,
	client *http.Client,
	baseURL, credentials, label string,
	rawAPIKey bool,
	method, path string,
	query url.Values,
	body any,
	extraHeaders map[string]string,
) (triggerPollResponse, error) {
	secret, tokenType, _, err := providers.ProviderOAuthCredential(credentials, label)
	if err != nil {
		return triggerPollResponse{}, err
	}
	authorization := tokenType + " " + secret
	if rawAPIKey {
		authorization = secret
	}
	headers := map[string]string{"accept": "application/json", "authorization": authorization}
	for key, value := range extraHeaders {
		headers[key] = value
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(baseURL, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return triggerPollResponse{}, providers.ProviderRedactAll(err, secret)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return triggerPollResponse{}, providers.ProviderRedactAll(parseErr, secret)
			}
		} else {
			data = parsed
		}
	}
	return triggerPollResponse{Data: data, Status: status}, nil
}

func triggerPollMessage(format string, args ...any) string {
	return fmt.Sprintf(format, args...)
}

func intToString(value int) string {
	return strconv.Itoa(value)
}

func triggerPollCompactString(value any) string {
	raw, ok := triggerPollCompactJSON(value)
	if !ok {
		return ""
	}
	return string(raw)
}

func triggerPollPermanent(message string) error {
	return contract.Errorf(contract.ErrInvalidInput, "%s", message)
}

func triggerPollTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func triggerPollConnection(message string) error {
	return contract.Errorf(contract.ErrTriggerConnectionError, "%s", message)
}

// triggerPollCheckpoint accepts both the /execute read input (checkpoint value)
// and the background poller's persisted checkpoint JSON (cursor string).
func triggerPollCheckpoint(input map[string]any) (any, bool) {
	if value := input["checkpoint"]; value != nil {
		if cursor, ok := value.(string); ok {
			return decodeTriggerPollCursor(cursor), true
		}
		return value, true
	}
	cursor, ok := input["cursor"].(string)
	if !ok || strings.TrimSpace(cursor) == "" {
		return nil, false
	}
	return decodeTriggerPollCursor(cursor), true
}

func decodeTriggerPollCursor(cursor string) any {
	var decoded any
	if err := json.Unmarshal([]byte(cursor), &decoded); err == nil {
		return decoded
	}
	return cursor
}

func triggerPollISO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

var triggerPollTimeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.000-0700",
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05.000Z0700",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02",
	"2006/01/02",
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
}

func triggerPollTime(value string) (time.Time, bool) {
	for _, layout := range triggerPollTimeLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func triggerPollInstant(value any) (string, bool) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", false
	}
	parsed, ok := triggerPollTime(text)
	if !ok {
		return "", false
	}
	return triggerPollISO(parsed), true
}

func triggerPollCompactJSON(value any) ([]byte, bool) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, false
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), true
}

func triggerPollDigest(value any) string {
	raw, ok := triggerPollCompactJSON(value)
	if !ok {
		raw, _ = json.Marshal(value)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func triggerPollEvent(dedupeKey string, payload map[string]any) map[string]any {
	return map[string]any{"dedupeKey": dedupeKey, "payload": payload}
}

func triggerPollOutputs(checkpoint any, events []map[string]any, filtered int, hasMore bool) map[string]any {
	items := make([]any, 0, len(events))
	for _, event := range events {
		items = append(items, event)
	}
	out := map[string]any{"checkpoint": checkpoint, "events": items, "filtered": filtered}
	if hasMore {
		out["hasMore"] = true
	}
	return out
}

func triggerPollInt(value any) (int, bool) {
	parsed, ok := providers.TriggerInt64(value)
	if !ok || parsed > int64(^uint(0)>>1) {
		return 0, false
	}
	return int(parsed), true
}

func triggerPollClampInt(value any, fallback, min, max int) int {
	parsed, ok := triggerPollInt(value)
	if !ok {
		return fallback
	}
	if parsed < min {
		return min
	}
	if parsed > max {
		return max
	}
	return parsed
}

func triggerPollStringSlice(value any) []string {
	items, _ := providers.TriggerStringList(value)
	return items
}

func triggerPollEpochMillis(value string) (time.Time, bool) {
	epoch, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	parsed := time.UnixMilli(epoch).UTC()
	if parsed.Year() < 1 || parsed.Year() > 9999 {
		return time.Time{}, false
	}
	return parsed, true
}
