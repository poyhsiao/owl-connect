package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const devinBaseURL = "https://api.devin.ai"

type devinExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDevinExecutor() *devinExecutor {
	return &devinExecutor{}
}

func (e *devinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "devin.get_self", "devin.create_session", "devin.list_sessions",
		"devin.get_session", "devin.send_message", "devin.terminate_session":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Devin", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)

	switch req.ActionID {
	case "devin.get_self":
		payload, err := e.call(ctx, http.MethodGet, "/v3/self", headers, nil, secret)
		if err != nil {
			return nil, err
		}
		return devinNormalizeSelf(payload)
	case "devin.create_session":
		orgID, err := providers.ProviderInputString(req.Input, "orgId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if devinID := providers.ProviderOptionalString(req.Input, "devinId"); devinID != "" {
			query.Set("devin_id", devinID)
		}
		body := devinCompact(map[string]any{
			"prompt":                     req.Input["prompt"],
			"title":                      req.Input["title"],
			"devin_mode":                 req.Input["devinMode"],
			"repos":                      req.Input["repos"],
			"attachment_urls":            req.Input["attachmentUrls"],
			"tags":                       req.Input["tags"],
			"playbook_id":                req.Input["playbookId"],
			"child_playbook_id":          req.Input["childPlaybookId"],
			"knowledge_ids":              req.Input["knowledgeIds"],
			"secret_ids":                 req.Input["secretIds"],
			"session_links":              req.Input["sessionLinks"],
			"create_as_user_id":          req.Input["createAsUserId"],
			"max_acu_limit":              req.Input["maxAcuLimit"],
			"bypass_approval":            devinOptionalBool(req.Input, "bypassApproval"),
			"resumable":                  devinOptionalBool(req.Input, "resumable"),
			"platform":                   req.Input["platform"],
			"structured_output_required": devinOptionalBool(req.Input, "structuredOutputRequired"),
			"structured_output_schema":   req.Input["structuredOutputSchema"],
		})
		if providers.ProviderOptionalString(req.Input, "prompt") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "prompt must be a non-empty string.")
		}
		payload, err := e.call(ctx, http.MethodPost, "/v3/organizations/"+providers.JSEncode(orgID)+"/sessions", headers, body, secret, query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"session": payload, "raw": payload}, nil
	case "devin.list_sessions":
		orgID, err := providers.ProviderInputString(req.Input, "orgId")
		if err != nil {
			return nil, err
		}
		query := devinSearchParams(req.Input)
		payload, err := e.call(ctx, http.MethodGet, "/v3/organizations/"+providers.JSEncode(orgID)+"/sessions", headers, nil, secret, query)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Devin returned an invalid sessions response.")
		}
		items, ok := record["items"].([]any)
		if !ok || record["has_next_page"] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Devin returned invalid sessions data.")
		}
		return map[string]any{
			"items":       items,
			"hasNextPage": record["has_next_page"],
			"endCursor":   providers.ProviderNullableString(record["end_cursor"]),
			"total":       providers.ProviderNullableNumber(record["total"]),
			"raw":         payload,
		}, nil
	case "devin.get_session":
		path, err := devinSessionPath(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, http.MethodGet, path, headers, nil, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"session": payload, "raw": payload}, nil
	case "devin.send_message":
		path, err := devinSessionPath(req.Input)
		if err != nil {
			return nil, err
		}
		message, err := providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		body := devinCompact(map[string]any{
			"message":            message,
			"attachment_urls":    req.Input["attachmentUrls"],
			"message_as_user_id": req.Input["messageAsUserId"],
		})
		payload, err := e.call(ctx, http.MethodPost, path+"/messages", headers, body, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"session": payload, "raw": payload}, nil
	default:
		path, err := devinSessionPath(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if archive, ok, err := providers.ProviderOptionalBool(req.Input, "archive"); err != nil {
			return nil, err
		} else if ok {
			query.Set("archive", strconv.FormatBool(archive))
		}
		payload, err := e.call(ctx, http.MethodDelete, path, headers, nil, secret, query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"session": payload, "raw": payload}, nil
	}
}

func (e *devinExecutor) call(ctx context.Context, method, path string, headers map[string]string, body any, secret string, query ...url.Values) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = devinBaseURL
	}
	target := providers.ProviderURL(base, path, nil)
	if len(query) > 0 {
		target = providers.ProviderURL(base, path, query[0])
	}

	return providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	}, "Devin", secret)
}

func devinSessionPath(input map[string]any) (string, error) {
	orgID, err := providers.ProviderInputString(input, "orgId")
	if err != nil {
		return "", err
	}
	devinID, err := providers.ProviderInputString(input, "devinId")
	if err != nil {
		return "", err
	}

	return "/v3/organizations/" + providers.JSEncode(orgID) + "/sessions/" + providers.JSEncode(devinID), nil
}

func devinOptionalBool(input map[string]any, name string) any {
	value, ok, _ := providers.ProviderOptionalBool(input, name)
	if !ok {
		return nil
	}

	return value
}

func devinCompact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		result[key] = value
	}

	return result
}

func devinSearchParams(input map[string]any) url.Values {
	query := url.Values{}
	for from, to := range map[string]string{
		"first": "first", "after": "after", "devinId": "devin_id",
		"sessionIds": "session_ids", "userIds": "user_ids", "serviceUserIds": "service_user_ids",
		"repoNames": "repo_names", "tags": "tags", "origins": "origins", "category": "category",
		"createdAfter": "created_after", "createdBefore": "created_before",
		"updatedAfter": "updated_after", "updatedBefore": "updated_before",
		"playbookId": "playbook_id", "scheduleId": "schedule_id",
	} {
		switch value := input[from].(type) {
		case string:
			if value != "" {
				query.Set(to, value)
			}
		case float64:
			query.Set(to, providers.ProviderStringValue(value))
		case int:
			query.Set(to, providers.ProviderStringValue(float64(value)))
		case []any:
			for _, item := range value {
				if text, ok := item.(string); ok && text != "" {
					query.Add(to, text)
				}
			}
		}
	}
	if archive, ok, err := providers.ProviderOptionalBool(input, "isArchived"); err == nil && ok {
		query.Set("is_archived", strconv.FormatBool(archive))
	}

	return query
}

func devinNormalizeSelf(payload any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Devin returned an invalid self response.")
	}
	principalType := providers.ProviderOptionalString(record, "principal_type")
	if principalType == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Devin returned invalid principal_type.")
	}
	orgID := providers.ProviderOptionalString(record, "org_id")
	id := providers.ProviderOptionalString(record, "service_user_id")
	if id == "" {
		id = providers.ProviderOptionalString(record, "user_id")
	}
	if id == "" {
		id = providers.ProviderOptionalString(record, "devin_id")
	}
	if id == "" {
		id = providers.ProviderOptionalString(record, "api_key_id")
	}
	if id == "" && orgID != "" {
		id = principalType + ":" + orgID
	}
	if id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Devin returned an invalid principal identifier.")
	}
	name := providers.ProviderOptionalString(record, "service_user_name")
	if name == "" {
		name = providers.ProviderOptionalString(record, "user_name")
	}
	if name == "" {
		name = providers.ProviderOptionalString(record, "api_key_name")
	}

	return map[string]any{
		"principalType": principalType,
		"orgId":         providers.ProviderNullableString(orgID),
		"id":            id,
		"name":          providers.ProviderNullableString(name),
		"raw":           payload,
	}, nil
}

func NewDevinProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Devin", devinBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
