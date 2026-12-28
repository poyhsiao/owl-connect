package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tursoBaseURL = "https://api.turso.tech"

type tursoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTursoExecutor() *tursoExecutor {
	return &tursoExecutor{client: http.DefaultClient, baseURL: tursoBaseURL}
}

func (e *tursoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Turso",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"message", "error", "detail", "title"} {
					if text, ok := record[key].(string); ok && text != "" {
						return text
					}
				}
				if nested, ok := record["error"].(map[string]any); ok {
					for _, key := range []string{"message", "detail"} {
						if text, ok := nested[key].(string); ok && text != "" {
							return text
						}
					}
				}
			}
			return "Turso request failed with " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound ||
				status == http.StatusConflict || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "turso.get_organization", "turso.list_groups", "turso.get_group", "turso.create_group",
				"turso.list_databases", "turso.get_database", "turso.create_database", "turso.delete_database":
				if _, err := providers.ProviderInputString(input, "organizationSlug"); err != nil {
					return err
				}
			}
			switch action {
			case "turso.get_group", "turso.create_group", "turso.get_database", "turso.create_database", "turso.delete_database":
				if _, err := providers.ProviderInputString(input, "name"); err != nil {
					return err
				}
			}
			if action == "turso.create_group" {
				if _, err := providers.ProviderInputString(input, "location"); err != nil {
					return err
				}
			}
			if action == "turso.create_database" {
				if _, err := providers.ProviderInputString(input, "group"); err != nil {
					return err
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			if action != "turso.create_group" || input["extensions"] == nil {
				return out, nil
			}
			if input["extensions"] == "all" {
				return out, nil
			}
			items, ok := input["extensions"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "extensions must be 'all' or an array.")
			}
			extensions := make([]string, 0, len(items))
			for _, item := range items {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "extensions must contain non-empty strings.")
				}
				extensions = append(extensions, text)
			}
			out["extensions"] = extensions
			return out, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "turso.list_organizations", "turso.list_locations", "turso.list_groups", "turso.list_databases":
				key := tursoListKey(action)
				items, err := tursoList(payload, tursoListSources(action))
				if err != nil {
					return nil, err
				}
				return map[string]any{key: items}, nil
			case "turso.delete_database":
				return map[string]any{"deleted": true}, nil
			default:
				key := tursoSingularKey(action)
				object, err := tursoSingle(payload, tursoSingleSources(action))
				if err != nil {
					return nil, err
				}
				return map[string]any{key: object}, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"turso.list_organizations": {Path: "/v1/organizations"},
			"turso.get_organization":   {Path: "/v1/organizations/{organizationSlug}", PathParams: map[string]string{"organizationSlug": "organizationSlug"}},
			"turso.list_locations":     {Path: "/v1/locations"},
			"turso.list_groups":        {Path: "/v1/organizations/{organizationSlug}/groups", PathParams: map[string]string{"organizationSlug": "organizationSlug"}},
			"turso.get_group": {
				Path:       "/v1/organizations/{organizationSlug}/groups/{name}",
				PathParams: map[string]string{"organizationSlug": "organizationSlug", "name": "name"},
			},
			"turso.create_group": {
				Method: http.MethodPost, Path: "/v1/organizations/{organizationSlug}/groups",
				PathParams: map[string]string{"organizationSlug": "organizationSlug"},
				Body:       []string{"name", "location", "extensions"},
			},
			"turso.list_databases": {Path: "/v1/organizations/{organizationSlug}/databases", PathParams: map[string]string{"organizationSlug": "organizationSlug"}},
			"turso.get_database": {
				Path:       "/v1/organizations/{organizationSlug}/databases/{name}",
				PathParams: map[string]string{"organizationSlug": "organizationSlug", "name": "name"},
			},
			"turso.create_database": {
				Method: http.MethodPost, Path: "/v1/organizations/{organizationSlug}/databases",
				PathParams: map[string]string{"organizationSlug": "organizationSlug"},
				Body:       []string{"name", "group"},
			},
			"turso.delete_database": {
				Method: http.MethodDelete, Path: "/v1/organizations/{organizationSlug}/databases/{name}",
				PathParams: map[string]string{"organizationSlug": "organizationSlug", "name": "name"},
			},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tursoListKey(action string) string {
	switch action {
	case "turso.list_organizations":
		return "organizations"
	case "turso.list_locations":
		return "locations"
	case "turso.list_groups":
		return "groups"
	default:
		return "databases"
	}
}

func tursoSingularKey(action string) string {
	switch action {
	case "turso.get_organization":
		return "organization"
	case "turso.get_group", "turso.create_group":
		return "group"
	default:
		return "database"
	}
}

func tursoListSources(action string) []string {
	switch action {
	case "turso.list_organizations":
		return []string{"organizations"}
	case "turso.list_locations":
		return []string{"locations", "regions"}
	case "turso.list_groups":
		return []string{"groups"}
	default:
		return []string{"databases"}
	}
}

func tursoSingleSources(action string) []string {
	switch action {
	case "turso.get_organization":
		return []string{"organization"}
	case "turso.get_group", "turso.create_group":
		return []string{"group"}
	default:
		return []string{"database"}
	}
}

func tursoList(payload any, keys []string) ([]any, error) {
	var items []any
	if array, ok := payload.([]any); ok {
		items = array
	} else if record, ok := payload.(map[string]any); ok {
		for _, key := range append(append([]string{}, keys...), "data") {
			if array, ok := record[key].([]any); ok {
				items = array
				break
			}
		}
	}
	if items == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Turso list response is missing items.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, tursoNormalizeResource(record))
	}
	return out, nil
}

func tursoSingle(payload any, keys []string) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Turso returned an invalid resource response.")
	}
	for _, key := range append(append([]string{}, keys...), "data") {
		if child, ok := record[key].(map[string]any); ok {
			return tursoNormalizeResource(child), nil
		}
	}
	return tursoNormalizeResource(record), nil
}

func tursoNormalizeResource(raw map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"slug", "name", "type", "location", "uuid", "group", "hostname", "code"} {
		if value, ok := raw[key].(string); ok && value != "" {
			out[key] = value
		}
	}
	out["raw"] = raw
	return out
}
