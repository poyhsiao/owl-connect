package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sanityAPIVersion = "v2025-02-19"

type sanityExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSanityExecutor() *sanityExecutor {
	return &sanityExecutor{client: http.DefaultClient, baseURL: "https://%s.api.sanity.io/" + sanityAPIVersion}
}

type sanityCredential struct {
	APIKey   string         `json:"apiKey"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

func (e *sanityExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Sanity", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential sanityCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sanity Connection credential must be JSON with an apiKey.")
	}
	projectID := providers.ProviderStringOrEmpty(credential.Values["projectId"])
	if projectID == "" {
		projectID = providers.ProviderStringOrEmpty(credential.Metadata["projectId"])
	}
	projectID, err = sanityProjectID(projectID)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "sanity.query_documents", "sanity.get_documents", "sanity.mutate_documents":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	dataset, err := providers.ProviderInputString(input, "dataset")
	if err != nil {
		return nil, err
	}
	encodedDataset := providers.JSEncode(dataset)
	query := url.Values{}
	var method, path string
	var body map[string]any
	switch req.ActionID {
	case "sanity.query_documents":
		method = http.MethodPost
		path = "/data/query/" + encodedDataset
		for _, key := range []string{"perspective", "tag"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		for _, key := range []string{"resultSourceMap", "returnQuery"} {
			if value, ok, err := providers.OptionalBool(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, sanityBoolString(value))
			}
		}
		statement, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"query": statement}
		if params, ok, err := providers.ProviderObject(input, "params"); err != nil {
			return nil, err
		} else if ok {
			body["params"] = params
		}
	case "sanity.get_documents":
		ids, ok, err := providers.ProviderStringList(input, "documentIds")
		if err != nil || !ok || len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "documentIds must be a non-empty array of strings.")
		}
		encoded := make([]string, 0, len(ids))
		for _, id := range ids {
			encoded = append(encoded, providers.JSEncode(id))
		}
		path = "/data/doc/" + encodedDataset + "/" + strings.Join(encoded, ",")
		if value, ok, err := providers.OptionalBool(input, "includeAllVersions"); err != nil {
			return nil, err
		} else if ok {
			query.Set("includeAllVersions", sanityBoolString(value))
		}
	case "sanity.mutate_documents":
		mutations, ok := input["mutations"].([]any)
		if !ok || len(mutations) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "mutations must be a non-empty array.")
		}
		method = http.MethodPost
		path = "/data/mutate/" + encodedDataset
		for _, key := range []string{"transactionId", "visibility", "tag"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		for _, key := range []string{"returnIds", "returnDocuments", "autoGenerateArrayKeys", "skipCrossDatasetReferencesValidation", "dryRun"} {
			if value, ok, err := providers.OptionalBool(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, sanityBoolString(value))
			}
		}
		body = map[string]any{"mutations": mutations}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.Replace(e.baseURL, "%s", projectID, 1) + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "content-type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(sanityUpstreamError(raw, status, secret), secret)
	}
	return providers.ProviderJSONValue(raw)
}

func sanityProjectID(value string) (string, error) {
	projectID := strings.ToLower(strings.TrimSpace(value))
	if projectID == "" || projectID[0] == '-' || projectID[len(projectID)-1] == '-' {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Sanity Connection credential needs a valid projectId.")
	}
	for _, r := range projectID {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Sanity projectId must contain letters, numbers, or hyphens.")
		}
	}
	return projectID, nil
}

func sanityUpstreamError(raw []byte, status int, secret string) error {
	message := ""
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if object, ok := payload.(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(object["message"])
			if message == "" {
				message = providers.ProviderStringOrEmpty(object["error"])
			}
			if nested, ok := object["error"].(map[string]any); ok && message == "" {
				message = providers.ProviderStringOrEmpty(nested["description"])
				if message == "" {
					message = providers.ProviderStringOrEmpty(nested["message"])
				}
			}
		}
	}
	if message == "" {
		message = "Sanity request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func sanityBoolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
