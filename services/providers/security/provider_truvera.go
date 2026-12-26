package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	truveraTestnetBaseURL    = "https://api-testnet.truvera.io"
	truveraProductionBaseURL = "https://api.truvera.io"
)

type truveraCredential struct {
	APIKey     string `json:"apiKey"`
	APIBaseURL string `json:"apiBaseUrl"`
}

type truveraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTruveraExecutor() *truveraExecutor {
	return &truveraExecutor{client: http.DefaultClient, baseURL: truveraTestnetBaseURL}
}

func (e *truveraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Truvera",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json"},
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Truvera", providers.APIKeyHeader("Authorization", "Bearer "))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			var credential truveraCredential
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Truvera Connection credential must be JSON with an apiKey.")
			}
			baseURL, err := truveraResolveBaseURL(credential.APIBaseURL)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			if e.baseURL != truveraTestnetBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
			return "Truvera request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests || status == http.StatusPaymentRequired {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "truvera.get_did", "truvera.delete_did":
				if _, err := providers.ProviderInputString(input, "did"); err != nil {
					return err
				}
			case "truvera.get_credential_schema", "truvera.delete_credential_schema":
				if _, err := providers.ProviderInputString(input, "schemaId"); err != nil {
					return err
				}
			case "truvera.get_job":
				if _, err := providers.ProviderInputString(input, "jobId"); err != nil {
					return err
				}
			case "truvera.create_credential_schema":
				if _, _, err := providers.ProviderObject(input, "schema"); err != nil {
					return err
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action == "truvera.create_credential_schema" {
				schema, _, err := providers.ProviderObject(input, "schema")
				if err != nil {
					return nil, err
				}
				return schema, nil
			}
			return input, nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "truvera.list_dids":
				truveraQueryInt(query, input, "offset")
				truveraQueryInt(query, input, "limit")
				if value := providers.ProviderOptionalString(input, "type"); value != "" {
					query["type"] = value
				}
			case "truvera.list_credential_schemas":
				truveraQueryInt(query, input, "offset")
				truveraQueryInt(query, input, "limit")
				if value, ok := input["includeEcosystems"].(bool); ok {
					query["includeEcosystems"] = strconv.FormatBool(value)
				}
			case "truvera.delete_did":
				if value, ok := input["fromBlockchain"].(bool); ok {
					query["fromBlockchain"] = strconv.FormatBool(value)
				}
			}
			return query
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "truvera.get_profile":
				record, err := truveraObject(payload, "Truvera profile")
				if err != nil {
					return nil, err
				}
				name, _ := record["name"].(string)
				image, _ := record["image"].(string)
				return map[string]any{"profile": map[string]any{"name": name, "image": image}}, nil
			case "truvera.list_dids", "truvera.list_credential_schemas":
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Truvera list response must be an array.")
				}
				key := "dids"
				if action == "truvera.list_credential_schemas" {
					key = "schemas"
				}
				return map[string]any{key: items}, nil
			case "truvera.get_did":
				record, err := truveraObject(payload, "Truvera DID document")
				if err != nil {
					return nil, err
				}
				return map[string]any{"didDocument": record}, nil
			case "truvera.get_credential_schema":
				record, err := truveraObject(payload, "Truvera schema summary")
				if err != nil {
					return nil, err
				}
				return map[string]any{"schema": truveraSchemaSummary(record)}, nil
			case "truvera.create_did", "truvera.delete_did", "truvera.create_credential_schema", "truvera.delete_credential_schema":
				return truveraJobStarted(payload)
			case "truvera.get_job":
				return truveraJob(payload)
			default:
				return payload, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"truvera.get_profile":              {Path: "/data/profile"},
			"truvera.list_dids":                {Path: "/dids"},
			"truvera.get_did":                  {Path: "/dids/{did}", PathParams: map[string]string{"did": "did"}},
			"truvera.create_did":               {Method: http.MethodPost, Path: "/dids", Body: []string{"type", "did", "controller", "keyType", "didcommServiceUrl", "includeDidcommService"}},
			"truvera.delete_did":               {Method: http.MethodDelete, Path: "/dids/{did}", PathParams: map[string]string{"did": "did"}},
			"truvera.list_credential_schemas":  {Path: "/schemas"},
			"truvera.get_credential_schema":    {Path: "/schemas/{schemaId}", PathParams: map[string]string{"schemaId": "schemaId"}},
			"truvera.create_credential_schema": {Method: http.MethodPost, Path: "/schemas", ForwardInput: true},
			"truvera.delete_credential_schema": {Method: http.MethodDelete, Path: "/schemas/{schemaId}", PathParams: map[string]string{"schemaId": "schemaId"}},
			"truvera.get_job":                  {Path: "/jobs/{jobId}", PathParams: map[string]string{"jobId": "jobId"}},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func truveraResolveBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return truveraTestnetBaseURL, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiBaseUrl must be a valid https URL.")
	}
	origin := parsed.Scheme + "://" + parsed.Host
	if origin != truveraTestnetBaseURL && origin != truveraProductionBaseURL {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiBaseUrl must be https://api-testnet.truvera.io or https://api.truvera.io.")
	}
	return origin, nil
}

func truveraQueryInt(query map[string]string, input map[string]any, key string) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err == nil && ok {
		query[key] = strconv.Itoa(value)
	}
}

func truveraObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}
	return record, nil
}

func truveraSchemaSummary(record map[string]any) map[string]any {
	schema, _ := record["schema"].(map[string]any)
	isOwner := any(nil)
	if value, ok := record["isOwner"].(bool); ok {
		isOwner = value
	}
	return map[string]any{
		"id": record["id"], "schema": schema, "uri": record["uri"],
		"created": record["created"], "isOwner": isOwner,
		"ownerName": record["ownerName"], "ownerLogo": record["ownerLogo"],
	}
}

func truveraJobStarted(payload any) (any, error) {
	record, err := truveraObject(payload, "Truvera job start result")
	if err != nil {
		return nil, err
	}
	id, ok := record["id"].(string)
	if !ok || strings.TrimSpace(id) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Truvera response missing job result id.")
	}
	data, _ := record["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	return map[string]any{"jobId": id, "data": data}, nil
}

func truveraJob(payload any) (any, error) {
	record, err := truveraObject(payload, "Truvera job")
	if err != nil {
		return nil, err
	}
	id, _ := record["id"].(string)
	status, _ := record["status"].(string)
	if strings.TrimSpace(id) == "" || strings.TrimSpace(status) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Truvera job response missing id or status.")
	}
	result, _ := record["result"].(map[string]any)
	if result == nil {
		result = map[string]any{}
	}
	return map[string]any{"jobId": id, "status": status, "result": result}, nil
}
