package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type workableExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewWorkableExecutor() *workableExecutor {
	return &workableExecutor{client: http.DefaultClient}
}

var workableRoutes = map[string]providers.RESTRoute{
	"workable.list_jobs": {
		Method: http.MethodGet, Path: "/jobs",
		Query: []string{"state", "limit", "since_id", "max_id", "created_after", "updated_after"},
	},
	"workable.get_job": {
		Method: http.MethodGet, Path: "/jobs/{shortcode}",
		Required:               []string{"shortcode"},
		PathParams:             map[string]string{"shortcode": "shortcode"},
		NotFoundAsInvalidInput: true,
	},
	"workable.list_candidates": {
		Method: http.MethodGet, Path: "/candidates",
		Query: []string{"email", "shortcode", "stage", "limit", "since_id", "max_id", "created_after", "updated_after"},
	},
	"workable.get_candidate": {
		Method: http.MethodGet, Path: "/candidates/{id}",
		Required:               []string{"id"},
		PathParams:             map[string]string{"id": "id"},
		NotFoundAsInvalidInput: true,
	},
}

func (e *workableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		Subdomain string `json:"subdomain"`
	}
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label: "Workable",
		Auth:  providers.APIKeyHeader("Authorization", "Bearer "),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Workable", providers.APIKeyHeader("Authorization", "Bearer "))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			credential.Subdomain = ""
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Workable Connection credential must be JSON with an apiKey.")
			}
			subdomain, err := workableSubdomain(credential.Subdomain)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			baseURL := "https://" + subdomain + ".workable.com/spi/v3"
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Routes: workableRoutes,
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "workable.list_jobs" {
				return nil
			}
			fields, ok, err := providers.ProviderOptionalStrings(input, "include_fields")
			if err != nil || !ok {
				return nil
			}
			return map[string]string{"include_fields": strings.Join(fields, ",")}
		},
		Message: func(payload any, _ int) string {
			return providers.ProviderErrorMessage(payload)
		},
		Transform: workableTransform,
	}, req)
}

func workableSubdomain(value string) (string, error) {
	host := strings.TrimSpace(value)
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimSuffix(host, ".workable.com")
	if slash := strings.Index(host, "/"); slash >= 0 {
		host = host[:slash]
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, ". /") || len(host) > 63 {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Workable Connection needs a valid subdomain.")
	}
	return strings.ToLower(host), nil
}

func workableTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Workable returned an invalid payload.")
	}
	switch action {
	case "workable.list_jobs", "workable.list_candidates":
		key := "jobs"
		if action == "workable.list_candidates" {
			key = "candidates"
		}
		items, ok := object[key].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Workable response is missing %s.", key)
		}
		return map[string]any{key: items, "paging": providers.ProviderNullableObject(object["paging"])}, nil
	case "workable.get_job", "workable.get_candidate":
		key := "job"
		if action == "workable.get_candidate" {
			key = "candidate"
			if candidate, ok := object["candidate"].(map[string]any); ok {
				object = candidate
			}
		}
		return map[string]any{key: object}, nil
	}
	return object, nil
}
