package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const raiselyAPIBaseURL = "https://api.raisely.com/v3"

type raiselyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRaiselyExecutor() *raiselyExecutor {
	return &raiselyExecutor{client: http.DefaultClient, baseURL: raiselyAPIBaseURL}
}

type raiselyRoute struct {
	method    string
	path      string
	pathParam string
	query     map[string]string
	required  []string
	listKey   string
	singleKey string
	webhook   bool
}

var raiselyRoutes = map[string]raiselyRoute{
	"raisely.list_campaigns": {
		path: "/campaigns", listKey: "campaigns",
		query: map[string]string{"private": "private", "query": "q", "limit": "limit", "offset": "offset", "sort": "sort", "order": "order", "path": "path", "mode": "mode", "status": "status", "pruneConfig": "pruneConfig", "includeTags": "includeTags"},
	},
	"raisely.get_campaign": {
		path: "/campaigns/", pathParam: "campaign", singleKey: "campaign",
		query: map[string]string{"private": "private", "pruneConfig": "pruneConfig", "includeTags": "includeTags"},
	},
	"raisely.list_profiles": {
		path: "/profiles", listKey: "profiles", required: []string{"campaign"},
		query: map[string]string{"campaign": "campaign", "private": "private", "query": "q", "limit": "limit", "offset": "offset", "sort": "sort", "order": "order", "rank": "rank", "rankDonors": "rankDonors", "rankActivityTotal": "rankActivityTotal", "rankActivityTime": "rankActivityTime"},
	},
	"raisely.get_profile": {
		path: "/profiles/", pathParam: "profilePath", singleKey: "profile",
		query: map[string]string{"campaign": "campaign", "private": "private"},
	},
	"raisely.list_webhooks": {
		path: "/webhooks", listKey: "webhooks", required: []string{"campaign"},
		query: map[string]string{"campaign": "campaign", "private": "private", "query": "q", "limit": "limit", "offset": "offset", "sort": "sort", "order": "order"},
	},
	"raisely.create_webhook": {
		method: http.MethodPost, path: "/webhooks", singleKey: "webhook", webhook: true,
	},
	"raisely.update_webhook": {
		method: http.MethodPatch, path: "/webhooks/", pathParam: "webhookId", singleKey: "webhook", webhook: true,
		query: map[string]string{"private": "private"},
	},
	"raisely.delete_webhook": {
		method: http.MethodDelete, path: "/webhooks/", pathParam: "webhookId", singleKey: "webhook",
	},
}

func (e *raiselyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := raiselyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Raisely", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathParam != "" {
		value, err := providers.ProviderInputString(input, route.pathParam)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(value)
	}
	query := url.Values{}
	for inputKey, queryKey := range route.query {
		if value, ok := input[inputKey]; ok {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	call := providers.ProviderCall{Method: route.method, URL: target, Headers: map[string]string{"Authorization": auth.HeaderValue}}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.webhook {
		fields := []string{"events", "secret", "url"}
		if req.ActionID == "raisely.create_webhook" {
			fields = append([]string{"campaignUuid"}, fields...)
		} else {
			mutable := false
			for _, key := range []string{"events", "secret", "url"} {
				if _, ok := input[key]; ok {
					mutable = true
				}
			}
			if !mutable {
				return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of events, secret, or url is required.")
			}
		}
		data := map[string]any{}
		for _, key := range fields {
			if value, ok := input[key]; ok {
				data[key] = value
			}
		}
		call.Body = map[string]any{"data": data}
		call.Headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(raiselyStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Raisely returned an invalid payload.")
	}
	if route.listKey != "" {
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raisely %s response is missing data.", route.listKey)
		}
		pagination, ok := record["pagination"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raisely %s response is missing pagination.", route.listKey)
		}
		return map[string]any{route.listKey: items, "pagination": pagination}, nil
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Raisely %s response is missing data.", route.singleKey)
	}

	return map[string]any{route.singleKey: data}, nil
}

func raiselyStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				message = text
				break
			}
		}
		if message == "" {
			if nested, ok := record["error"].(map[string]any); ok {
				message, _ = nested["message"].(string)
			}
		}
	}
	if message == "" {
		message = "Raisely request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
