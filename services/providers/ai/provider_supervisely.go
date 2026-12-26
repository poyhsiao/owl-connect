package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const superviselyAPIBaseURL = "https://app.supervisely.com/public/api/v3"

type superviselyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSuperviselyExecutor() *superviselyExecutor {
	return &superviselyExecutor{client: http.DefaultClient, baseURL: superviselyAPIBaseURL}
}

type superviselyRoute struct {
	method string
	output string
	fields []string
}

var superviselyRoutes = map[string]superviselyRoute{
	"supervisely.get_current_user": {"users.me", "user", nil},
	"supervisely.list_teams":       {"teams.list", "items", nil},
	"supervisely.list_workspaces":  {"workspaces.list", "items", []string{"teamId"}},
	"supervisely.list_projects":    {"projects.list", "items", []string{"workspaceId"}},
	"supervisely.get_project":      {"projects.info", "project", []string{"id"}},
	"supervisely.list_datasets":    {"datasets.list", "items", []string{"projectId"}},
	"supervisely.get_dataset":      {"datasets.info", "dataset", []string{"id"}},
}

var superviselyListFields = []string{"page", "per_page", "sort", "sort_order", "filter", "pagination_mode", "after"}

func (e *superviselyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Supervisely", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	route, ok := superviselyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	body := map[string]any{}
	if route.output == "items" {
		for _, key := range superviselyListFields {
			if value := input[key]; value != nil {
				body[key] = value
			}
		}
	}
	for _, key := range route.fields {
		switch key {
		case "per_page":
			if value := input["perPage"]; value != nil {
				body["per_page"] = value
			}
		case "sort_order":
			if value := input["sortOrder"]; value != nil {
				body["sort_order"] = value
			}
		case "pagination_mode":
			if value := input["paginationMode"]; value != nil {
				body["pagination_mode"] = value
			}
		default:
			if value := input[key]; value != nil {
				body[key] = value
			}
		}
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/" + route.method,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json", "content-type": "application/json"},
		Body:    body,
	}, "Supervisely", secret, true)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Supervisely response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if route.output != "items" {
		return map[string]any{route.output: payload, "raw": payload}, nil
	}
	items, _ := payload["entities"].([]any)
	if items == nil {
		items = []any{}
	}
	return map[string]any{
		"total":      superviselyNullableInt(payload["total"]),
		"perPage":    superviselyNullableInt(payload["perPage"]),
		"pagesCount": superviselyNullableInt(payload["pagesCount"]),
		"items":      items,
		"raw":        payload,
	}, nil
}

func superviselyNullableInt(value any) any {
	if number, ok := value.(json.Number); ok {
		if parsed, err := strconv.Atoi(number.String()); err == nil {
			return parsed
		}
		return nil
	}
	if parsed, ok := providers.ProviderInteger(value); ok {
		return parsed
	}
	return nil
}
