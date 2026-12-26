package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	talentlmsAPIVersion = "2025-07-01"
	talentlmsAPIPrefix  = "/api/v2"
)

type talentlmsExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewTalentlmsExecutor() *talentlmsExecutor {
	return &talentlmsExecutor{client: http.DefaultClient}
}

type talentlmsRoute struct {
	method   string
	path     string
	idKey    string
	listKey  string
	itemKey  string
	userBody bool
}

var talentlmsRoutes = map[string]talentlmsRoute{
	"talentlms.health_check":    {path: "/health", itemKey: "raw"},
	"talentlms.list_users":      {path: "/users", listKey: "users"},
	"talentlms.get_user":        {path: "/users/{id}", idKey: "userId", itemKey: "user"},
	"talentlms.create_user":     {method: http.MethodPost, path: "/users", itemKey: "user", userBody: true},
	"talentlms.update_user":     {method: http.MethodPatch, path: "/users/{id}", idKey: "userId", itemKey: "user", userBody: true},
	"talentlms.delete_user":     {method: http.MethodDelete, path: "/users/{id}", idKey: "userId", itemKey: "deleted"},
	"talentlms.list_courses":    {path: "/courses", listKey: "courses"},
	"talentlms.get_course":      {path: "/courses/{id}", idKey: "courseId", itemKey: "course"},
	"talentlms.list_groups":     {path: "/groups", listKey: "groups"},
	"talentlms.get_group":       {path: "/groups/{id}", idKey: "groupId", itemKey: "group"},
	"talentlms.list_branches":   {path: "/branches", listKey: "branches"},
	"talentlms.get_branch":      {path: "/branches/{id}", idKey: "branchId", itemKey: "branch"},
	"talentlms.list_categories": {path: "/categories", listKey: "categories"},
	"talentlms.get_category":    {path: "/categories/{id}", idKey: "categoryId", itemKey: "category"},
}

func (e *talentlmsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := talentlmsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "TalentLMS",
		Auth:    providers.APIKeyHeader("X-Api-Key", ""),
		Headers: map[string]string{"accept": "application/json", "x-api-version": talentlmsAPIVersion},
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "TalentLMS", providers.APIKeyHeader("X-Api-Key", ""))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			if e.overrideBaseURL {
				return e.baseURL, auth, secret, nil
			}
			var credential struct {
				Domain string `json:"domain"`
			}
			_ = json.Unmarshal([]byte(credentials), &credential)
			domain, err := talentlmsDomain(credential.Domain)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			return "https://" + domain + talentlmsAPIPrefix, auth, secret, nil
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "TalentLMS request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			if route.idKey != "" {
				if _, err := providers.ProviderInputString(input, route.idKey); err != nil {
					return err
				}
			}
			if action == "talentlms.create_user" {
				for _, key := range []string{"email", "firstName", "lastName", "login", "password"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			}
			return nil
		},
		ExtraQuery: func(_ string, input map[string]any) map[string]string {
			if route.listKey == "" {
				return nil
			}
			query := map[string]string{}
			for inputKey, queryKey := range map[string]string{"pageNumber": "page[number]", "pageSize": "page[size]"} {
				if value, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
					query[queryKey] = providers.ProviderStringValue(value)
				}
			}
			return query
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			if !route.userBody {
				return input, nil
			}
			body := map[string]any{}
			if raw, ok := input["rawFields"].(map[string]any); ok {
				for key, value := range raw {
					body[key] = value
				}
			}
			if route.idKey != "" && input[route.idKey] != nil {
				body[route.idKey] = input[route.idKey]
			}
			firstName := providers.ProviderOptionalString(input, "firstName")
			lastName := providers.ProviderOptionalString(input, "lastName")
			for key, value := range map[string]any{
				"email": input["email"], "surname": input["lastName"], "login": input["login"],
				"password": input["password"], "user_type": input["userType"],
				"timezone": input["timezone"], "language": input["language"], "status": input["status"],
			} {
				if value != nil {
					body[key] = value
				}
			}
			name := strings.TrimSpace(firstName + " " + lastName)
			if name != "" {
				body["name"] = name
			}
			return body, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			raw := talentlmsObject(payload)
			if action == "talentlms.health_check" {
				return map[string]any{"healthy": true, "raw": raw}, nil
			}
			if action == "talentlms.delete_user" {
				return map[string]any{"deleted": true, "raw": raw}, nil
			}
			if route.listKey != "" {
				items := talentlmsExtractList(payload, route.listKey)
				links := map[string]any{}
				if record, ok := payload.(map[string]any); ok {
					if found, ok := record["links"].(map[string]any); ok {
						links = found
					} else {
						for _, key := range []string{"self", "first", "last", "prev", "next"} {
							if value, exists := record[key]; exists && value != nil {
								links[key] = value
							}
						}
					}
				}
				return map[string]any{route.listKey: items, "links": links, "raw": raw}, nil
			}
			entity := talentlmsExtractEntity(payload, route.itemKey)
			return map[string]any{route.itemKey: entity, "raw": raw}, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range talentlmsRoutes {
		route := providers.RESTRoute{Method: r.method, Path: r.path}
		if r.idKey != "" {
			route.PathParams = map[string]string{"id": r.idKey}
		}
		if r.userBody {
			route.ForwardInput = true
		}
		spec.Routes[id] = route
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func talentlmsDomain(value string) (string, error) {
	domain := strings.TrimSpace(strings.ToLower(value))
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	domain = strings.Split(domain, "/")[0]
	if domain == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The TalentLMS Connection credential needs a domain.")
	}
	if !strings.HasSuffix(domain, ".talentlms.com") {
		domain += ".talentlms.com"
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 3 || labels[len(labels)-2] != "talentlms" || labels[len(labels)-1] != "com" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "domain must be a TalentLMS subdomain.")
	}
	return domain, nil
}

func talentlmsObject(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return record
}

func talentlmsExtractList(payload any, resource string) []any {
	if items, ok := payload.([]any); ok {
		return talentlmsObjects(items)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{"data", resource} {
		if items, ok := record[key].([]any); ok {
			return talentlmsObjects(items)
		}
	}
	return []any{}
}

func talentlmsObjects(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			out = append(out, item)
		}
	}
	return out
}

func talentlmsExtractEntity(payload any, key string) any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	if data, ok := record["data"].(map[string]any); ok {
		return data
	}
	if wrapped, ok := record[key].(map[string]any); ok {
		return wrapped
	}
	return record
}
