package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const listinggoodAPIBaseURL = "https://listinggood.com/api"

type listinggoodExecutor struct {
	client  *http.Client
	baseURL string
}

func NewListinggoodExecutor() *listinggoodExecutor {
	return &listinggoodExecutor{client: http.DefaultClient, baseURL: listinggoodAPIBaseURL}
}

func (e *listinggoodExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "listinggood.ai_readiness_check", "listinggood.compliance_check",
		"listinggood.fill_from_sentence", "listinggood.generate_listing", "listinggood.get_task":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ListingGood", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	method := http.MethodPost
	var body map[string]any
	switch req.ActionID {
	case "listinggood.ai_readiness_check":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		path = "/free-check"
		body = map[string]any{"text": text, "lang": listinggoodDefaultString(req.Input, "lang", "en")}
		if value, ok := req.Input["marketplace"]; ok {
			body["marketplace"] = value
		} else {
			body["marketplace"] = "US"
		}
	case "listinggood.compliance_check":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		path = "/compliance-check"
		body = listinggoodCopyInput(req.Input, "text", "category")
		body["text"] = text
		body["lang"] = listinggoodDefaultString(req.Input, "lang", "en")
	case "listinggood.fill_from_sentence":
		sentence, err := providers.ProviderInputString(req.Input, "sentence")
		if err != nil {
			return nil, err
		}
		path = "/fill-from-sentence"
		body = map[string]any{"sentence": sentence, "lang": listinggoodDefaultString(req.Input, "lang", "en")}
	case "listinggood.generate_listing":
		if _, err := providers.ProviderInputString(req.Input, "cn_name"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "sku"); err != nil {
			return nil, err
		}
		if _, ok := req.Input["marketplaces"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "marketplaces must be an array.")
		}
		path = "/generate"
		body = listinggoodCopyInput(req.Input,
			"brand", "category", "category_code", "cn_name", "colors", "diff", "gender", "keywords",
			"lang", "marketplaces", "material_lining", "material_main", "note", "occasion", "price",
			"season", "selling_points", "sizes", "sku")
	case "listinggood.get_task":
		taskID, err := providers.ProviderInputString(req.Input, "task_id")
		if err != nil {
			return nil, err
		}
		path = "/task/" + providers.JSEncode(taskID)
		method = http.MethodGet
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONObject(raw, "ListingGood response")
	if parseErr != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "ListingGood returned an invalid JSON response."), secret)
	}
	if status < 200 || status >= 300 {
		message := listinggoodErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	switch req.ActionID {
	case "listinggood.generate_listing":
		if providers.ProviderOptionalString(payload, "task_id") == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ListingGood did not return a task_id.")
		}
		return payload, nil
	case "listinggood.get_task":
		state := providers.ProviderOptionalString(payload, "status")
		if state == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ListingGood task is missing status.")
		}
		switch state {
		case "done":
			state = "succeeded"
		case "error":
			state = "failed"
		default:
			state = "pending"
		}
		return map[string]any{"status": state, "task": payload}, nil
	default:
		return map[string]any{"result": payload}, nil
	}
}

func listinggoodCopyInput(input map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok {
			out[key] = value
		}
	}
	return out
}

func listinggoodDefaultString(input map[string]any, key, fallback string) string {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		return value
	}
	return fallback
}

func listinggoodErrorMessage(payload map[string]any, status int) string {
	for _, key := range []string{"error_en", "error", "message"} {
		if value := providers.ProviderOptionalString(payload, key); value != "" {
			return value
		}
	}
	return ""
}
