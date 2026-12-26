package ai

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const replicateBaseURL = "https://api.replicate.com"

type replicateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReplicateExecutor() *replicateExecutor {
	return &replicateExecutor{client: http.DefaultClient, baseURL: replicateBaseURL}
}

func (e *replicateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Replicate",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			for _, key := range []string{"owner", "model", "versionId", "collectionSlug", "predictionId", "version"} {
				if _, required := replicateRequiredFields[action][key]; required {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			}

			return nil
		},
		ExtraHeaders: func(action string, input map[string]any) map[string]string {
			if action != "replicate.create_prediction" {
				return nil
			}
			headers := map[string]string{}
			if wait, ok, err := providers.ProviderOptionalNumber(input, "waitSeconds"); err == nil && ok {
				headers["Prefer"] = "wait=" + strconv.FormatFloat(wait, 'f', -1, 64)
			}
			if cancelAfter := providers.ProviderOptionalString(input, "cancelAfter"); cancelAfter != "" {
				headers["Cancel-After"] = cancelAfter
			}

			return headers
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			for from, to := range map[string]string{
				"sortBy":              "sort_by",
				"sortDirection":       "sort_direction",
				"createdAfter":        "created_after",
				"createdBefore":       "created_before",
				"webhookEventsFilter": "webhook_events_filter",
			} {
				if value, ok := input[from]; ok && value != nil {
					out[to] = value
				}
			}
			if action == "replicate.create_prediction" {
				if _, ok := out["input"]; !ok {
					out["input"] = map[string]any{}
				}
			}

			return out, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Replicate response must be an object.")
			}
			if field, wrapped := replicateObjectField[action]; wrapped {
				return map[string]any{field: record}, nil
			}
			if field, page := replicatePageField[action]; page {
				results, ok := record["results"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Replicate %s response must include an array results field.", field)
				}
				out := map[string]any{field: results, "next": nil, "previous": nil}
				if next, ok := record["next"].(string); ok {
					out["next"] = next
				}
				if previous, ok := record["previous"].(string); ok {
					out["previous"] = previous
				}

				return out, nil
			}

			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"replicate.get_account":         {Path: "/v1/account"},
			"replicate.list_models":         {Path: "/v1/models", Query: []string{"sort_by", "sort_direction"}},
			"replicate.get_model":           {Path: "/v1/models/{owner}/{model}", PathParams: map[string]string{"owner": "owner", "model": "model"}},
			"replicate.list_model_versions": {Path: "/v1/models/{owner}/{model}/versions", PathParams: map[string]string{"owner": "owner", "model": "model"}},
			"replicate.get_model_version":   {Path: "/v1/models/{owner}/{model}/versions/{versionId}", PathParams: map[string]string{"owner": "owner", "model": "model", "versionId": "versionId"}},
			"replicate.list_collections":    {Path: "/v1/collections"},
			"replicate.get_collection":      {Path: "/v1/collections/{collectionSlug}", PathParams: map[string]string{"collectionSlug": "collectionSlug"}},
			"replicate.create_prediction":   {Method: http.MethodPost, Path: "/v1/predictions", Required: []string{"version"}, Body: []string{"version", "input", "webhook", "webhook_events_filter"}},
			"replicate.get_prediction":      {Path: "/v1/predictions/{predictionId}", PathParams: map[string]string{"predictionId": "predictionId"}},
			"replicate.list_predictions":    {Path: "/v1/predictions", Query: []string{"created_after", "created_before", "source"}},
			"replicate.cancel_prediction":   {Method: http.MethodPost, Path: "/v1/predictions/{predictionId}/cancel", PathParams: map[string]string{"predictionId": "predictionId"}, Defaults: map[string]any{}},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

var replicateRequiredFields = map[string]map[string]bool{
	"replicate.get_model":           {"owner": true, "model": true},
	"replicate.list_model_versions": {"owner": true, "model": true},
	"replicate.get_model_version":   {"owner": true, "model": true, "versionId": true},
	"replicate.get_collection":      {"collectionSlug": true},
	"replicate.get_prediction":      {"predictionId": true},
	"replicate.cancel_prediction":   {"predictionId": true},
	"replicate.create_prediction":   {"version": true},
}

var replicateObjectField = map[string]string{
	"replicate.get_account":       "account",
	"replicate.get_model":         "model",
	"replicate.get_model_version": "version",
	"replicate.get_collection":    "collection",
	"replicate.create_prediction": "prediction",
	"replicate.get_prediction":    "prediction",
	"replicate.cancel_prediction": "prediction",
}

var replicatePageField = map[string]string{
	"replicate.list_models":         "models",
	"replicate.list_model_versions": "versions",
	"replicate.list_collections":    "collections",
	"replicate.list_predictions":    "predictions",
}
