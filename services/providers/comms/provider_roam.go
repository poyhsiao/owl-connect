package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const roamAPIBaseURL = "https://api.ro.am/v1"

type roamExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRoamExecutor() *roamExecutor {
	return &roamExecutor{client: http.DefaultClient, baseURL: roamAPIBaseURL}
}

var roamActions = map[string]bool{
	"roam.list_groups":     true,
	"roam.send_message":    true,
	"roam.list_recordings": true,
	"roam.list_magicasts":  true,
	"roam.get_magicast":    true,
}

func (e *roamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !roamActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Roam HQ", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, method := roamPath(req.ActionID)
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "roam.send_message":
		groupID, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"recipients": []string{groupID}, "text": text}
		if markdown, ok, err := providers.ProviderOptionalBool(input, "markdown"); err != nil {
			return nil, err
		} else if ok {
			payload["markdown"] = markdown
		}
		if sender, ok, err := providers.ProviderOptionalObject(input, "sender"); err != nil {
			return nil, err
		} else if ok {
			payload["sender"] = sender
		}
		body = payload
	case "roam.get_magicast":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		query.Set("id", id)
	default:
		for key, value := range input {
			switch typed := value.(type) {
			case string:
				if strings.TrimSpace(typed) != "" {
					query.Set(key, strings.TrimSpace(typed))
				}
			case int:
				query.Set(key, strconv.Itoa(typed))
			case float64:
				query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
			}
		}
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "content-type": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Roam HQ"), secret)
	}
	switch req.ActionID {
	case "roam.list_groups":
		return map[string]any{"groups": roamObjectArray(payload), "raw": payload}, nil
	case "roam.send_message":
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		chatID, _ := record["chatId"].(string)
		statusText, _ := record["status"].(string)
		return map[string]any{"chatId": chatID, "status": statusText, "raw": record}, nil
	case "roam.list_recordings":
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		return map[string]any{"recordings": roamObjectArray(record["recordings"]), "nextCursor": roamNullableString(record["nextCursor"]), "raw": record}, nil
	case "roam.list_magicasts":
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		return map[string]any{"magicasts": roamObjectArray(record["magicasts"]), "nextCursor": roamNullableString(record["nextCursor"]), "raw": record}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Roam HQ returned an invalid payload.")
		}
		return map[string]any{"magicast": record, "raw": record}, nil
	}
}

func roamPath(action string) (string, string) {
	switch action {
	case "roam.list_groups":
		return "/groups.list", http.MethodGet
	case "roam.send_message":
		return "/chat.sendMessage", http.MethodPost
	case "roam.list_recordings":
		return "/recording.list", http.MethodGet
	case "roam.list_magicasts":
		return "/magicast.list", http.MethodGet
	default:
		return "/magicast.info", http.MethodGet
	}
}

func roamNullableString(value any) any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}
	return text
}

func roamObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			record = map[string]any{}
		}
		out = append(out, record)
	}
	return out
}
