package comms

import (
	"context"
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
	extraHeaders map[string]string,
) (triggerPollResponse, error) {
	secret, tokenType, _, err := providers.ProviderOAuthCredential(credentials, label)
	if err != nil {
		return triggerPollResponse{}, err
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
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
	raw, status, fetchErr := providers.DoProviderCall(ctx, client, call)
	if fetchErr != nil {
		return triggerPollResponse{}, providers.ProviderRedactAll(fetchErr, secret)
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

func triggerPollPermanent(message string) error {
	return contract.Errorf(contract.ErrInvalidInput, "%s", message)
}

func triggerPollTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func triggerPollConnection(message string) error {
	return contract.Errorf(contract.ErrTriggerConnectionError, "%s", message)
}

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

func triggerPollClampInt(value any, fallback, min, max int) int {
	parsed, ok := providers.TriggerInt64(value)
	if !ok {
		return fallback
	}
	if parsed < int64(min) {
		return min
	}
	if parsed > int64(max) {
		return max
	}
	return int(parsed)
}

func triggerPollMessage(format string, args ...any) string {
	return fmt.Sprintf(format, args...)
}

func triggerPollStringValue(value any) string {
	text, _ := value.(string)
	return text
}

func triggerPollIntString(value int) string {
	return strconv.Itoa(value)
}
