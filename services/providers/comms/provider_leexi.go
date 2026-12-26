package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const leexiAPIBaseURL = "https://public-api.leexi.ai/v1"

// leexiExecutor implements the Leexi user, team, call and call-note actions.
type leexiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLeexiExecutor() *leexiExecutor {
	return &leexiExecutor{client: http.DefaultClient, baseURL: leexiAPIBaseURL}
}

func (e *leexiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Leexi")
	if err != nil {
		return nil, err
	}
	var credential struct {
		KeyID string `json:"keyId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Leexi Connection credential must be JSON with keyId.")
	}
	keyID := strings.TrimSpace(credential.KeyID)
	if keyID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Leexi Connection credential needs keyId.")
	}
	auth, err := providers.ResolveAPIKey(credentialJSON(keyID), "Leexi", providers.APIKeyBasic(":"+secret))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "leexi.list_users":
		path = "/users"
		leexiPagination(query, req.Input)
	case "leexi.list_teams":
		path = "/teams"
		leexiPagination(query, req.Input)
	case "leexi.list_calls":
		path = "/calls"
		leexiPagination(query, req.Input)
		leexiQuery(query, req.Input, []string{"order", "dateFilter", "from", "to", "source", "withSimpleTranscript"})
		for from, to := range map[string]string{
			"sourceIds": "source_id", "ownerUuids": "owner_uuid",
			"participatingUserUuids": "participating_user_uuid",
			"customerPhoneNumbers":   "customer_phone_number", "customerEmailAddresses": "customer_email_address",
		} {
			for _, value := range leexiStringList(req.Input[from]) {
				query.Add(to, value)
			}
		}
	case "leexi.get_call":
		uuid, uuidErr := providers.ProviderInputString(req.Input, "uuid")
		if uuidErr != nil {
			err = uuidErr
		}
		path = "/calls/" + url.PathEscape(uuid)
	case "leexi.list_call_notes":
		path = "/call_notes"
		leexiPagination(query, req.Input)
		uuid, uuidErr := providers.ProviderInputString(req.Input, "callUuid")
		if uuidErr != nil {
			err = uuidErr
		} else {
			query.Set("call_uuid", uuid)
		}
		if prompt := providers.ProviderOptionalString(req.Input, "promptUuid"); prompt != "" {
			query.Set("prompt_uuid", prompt)
		}
	case "leexi.get_call_note":
		uuid, uuidErr := providers.ProviderInputString(req.Input, "uuid")
		if uuidErr != nil {
			err = uuidErr
		}
		path = "/call_notes/" + url.PathEscape(uuid)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), keyID)
	}
	if status < 200 || status >= 300 {
		err = providers.ProviderUpstreamError(raw, status, secret, "Leexi")
		return nil, providers.ProviderRedactError(err, keyID)
	}
	payload, err := providers.ProviderJSONObject(raw, "Leexi")
	if err != nil {
		return nil, err
	}
	data := payload["data"]

	switch req.ActionID {
	case "leexi.get_call":
		return map[string]any{"call": data}, nil
	case "leexi.get_call_note":
		return map[string]any{"callNote": data}, nil
	default:
		key := map[string]string{
			"leexi.list_users": "users", "leexi.list_teams": "teams",
			"leexi.list_calls": "calls", "leexi.list_call_notes": "callNotes",
		}[req.ActionID]
		items, _ := data.([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{key: items, "pagination": payload["pagination"]}, nil
	}
}

func credentialJSON(secret string) string {
	encoded, _ := json.Marshal(map[string]string{"apiKey": secret})

	return string(encoded)
}

func leexiPagination(query url.Values, input map[string]any) {
	for _, field := range []string{"page", "items"} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok && value > 0 {
			query.Set(field, strconv.Itoa(value))
		}
	}
}

func leexiQueryKey(field string, rename map[string]string) string {
	if mapped, ok := rename[field]; ok {
		return mapped
	}

	return field
}

func leexiStringList(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}

	return out
}

func leexiQuery(query url.Values, input map[string]any, fields []string) {
	rename := map[string]string{
		"dateFilter": "date_filter", "withSimpleTranscript": "with_simple_transcript",
	}
	for _, field := range fields {
		switch typed := input[field].(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				query.Set(leexiQueryKey(field, rename), trimmed)
			}
		case bool:
			query.Set(leexiQueryKey(field, rename), fmt.Sprint(typed))
		}
	}
}
