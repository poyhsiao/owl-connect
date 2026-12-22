package devtools

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

// osvExecutor implements the OSV vulnerability database actions.
type osvExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOSVExecutor() *osvExecutor {
	return &osvExecutor{client: http.DefaultClient, baseURL: "https://api.osv.dev"}
}

func (e *osvExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "osv.query_vulnerabilities":
		return e.query(ctx, req.Input)
	case "osv.get_vulnerability":
		return e.get(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *osvExecutor) query(ctx context.Context, input map[string]any) (any, error) {
	ecosystem, err := providers.ProviderInputString(input, "ecosystem")
	if err != nil {
		return nil, err
	}
	name, err := providers.ProviderInputString(input, "package")
	if err != nil {
		return nil, err
	}

	body := map[string]any{"package": map[string]any{"ecosystem": ecosystem, "name": name}}
	if version := providers.ProviderOptionalString(input, "version"); version != "" {
		body["version"] = version
	}
	if token := providers.ProviderOptionalString(input, "pageToken"); token != "" {
		body["page_token"] = token
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + "/v1/query",
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	if err := osvStatusError(raw, status); err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONObject(raw, "OSV query response")
	if err != nil {
		return nil, err
	}

	vulnerabilities := []any{}
	if value, exists := payload["vulns"]; exists {
		list, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OSV query vulnerabilities must be an array of objects.")
		}
		for _, item := range list {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "OSV query vulnerabilities must be an array of objects.")
			}
		}
		vulnerabilities = list
	}

	out := map[string]any{"vulnerabilities": vulnerabilities}
	if token, _ := payload["next_page_token"].(string); token != "" {
		out["nextPageToken"] = token
	}

	return out, nil
}

func (e *osvExecutor) get(ctx context.Context, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/v1/vulns/" + url.PathEscape(id),
	})
	if err != nil {
		return nil, err
	}
	if err := osvStatusError(raw, status); err != nil {
		return nil, err
	}

	return providers.ProviderJSONObject(raw, "OSV vulnerability response")
}

func osvStatusError(raw []byte, status int) error {
	if status >= 200 && status < 300 {
		return nil
	}

	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		switch payload := value.(type) {
		case string:
			message = payload
		case map[string]any:
			for _, field := range []string{"message", "error"} {
				if text, _ := payload[field].(string); text != "" {
					message = text
					break
				}
			}
		}
	}
	if message == "" {
		message = "OSV request failed with status " + http.StatusText(status)
	}
	return providers.ProviderStatusError(status, message)
}
