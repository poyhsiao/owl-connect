package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const asinDataAPIBaseURL = "https://api.asindataapi.com"

// asinDataAPIExecutor implements the ASIN Data API collection and destination
// actions.
type asinDataAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAsinDataAPIExecutor() *asinDataAPIExecutor {
	return &asinDataAPIExecutor{client: http.DefaultClient, baseURL: asinDataAPIBaseURL}
}

var asinDataAPIUpdateDestinationFields = []string{
	"name",
	"enabled",
	"oss_region_id",
	"gcs_access_key",
	"gcs_secret_key",
	"oss_access_key",
	"oss_secret_key",
	"s3_bucket_name",
	"s3_path_prefix",
	"gcs_bucket_name",
	"gcs_path_prefix",
	"oss_bucket_name",
	"oss_path_prefix",
	"s3_access_key_id",
	"azure_account_key",
	"azure_path_prefix",
	"azure_account_name",
	"azure_container_name",
	"s3_secret_access_key",
}

func (e *asinDataAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ASIN Data API", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "asin_data_api.clear_collection_requests":
		return e.clearCollectionRequests(ctx, req.Input, auth, secret)
	case "asin_data_api.delete_destination":
		destinationID, err := providers.ProviderInputString(req.Input, "destination_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodDelete, "/destinations/"+url.PathEscape(destinationID), nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return asinDataAPIWrap(payload), nil
	case "asin_data_api.get_collection":
		collectionID, err := providers.ProviderInputString(req.Input, "collection_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodGet, "/collections/"+url.PathEscape(collectionID), nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return asinDataAPIWrap(payload), nil
	case "asin_data_api.list_collection_requests":
		collectionID, err := providers.ProviderInputString(req.Input, "collection_id")
		if err != nil {
			return nil, err
		}
		page := 1
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			page = value
		}
		path := "/collections/" + url.PathEscape(collectionID) + "/requests/" + url.PathEscape(strconv.Itoa(page))
		payload, err := e.request(ctx, http.MethodGet, path, nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return asinDataAPIWrap(payload), nil
	case "asin_data_api.list_destinations":
		params := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			params.Set("page", strconv.Itoa(page))
		}
		asinDataAPISetOptional(params, req.Input, "sort_by", "sort_by")
		asinDataAPISetOptional(params, req.Input, "search_term", "search_term")
		asinDataAPISetOptional(params, req.Input, "sort_direction", "sort_direction")
		payload, err := e.request(ctx, http.MethodGet, "/destinations", params, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return asinDataAPIWrap(payload), nil
	case "asin_data_api.update_destination":
		destinationID, err := providers.ProviderInputString(req.Input, "destination_id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, field := range asinDataAPIUpdateDestinationFields {
			if value, ok := req.Input[field]; ok && value != nil {
				body[field] = value
			}
		}
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one destination field is required")
		}
		payload, err := e.request(ctx, http.MethodPut, "/destinations/"+url.PathEscape(destinationID), nil, body, auth, secret)
		if err != nil {
			return nil, err
		}
		return asinDataAPIWrap(payload), nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *asinDataAPIExecutor) clearCollectionRequests(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	collectionID, err := providers.ProviderInputString(input, "collection_id")
	if err != nil {
		return nil, err
	}
	rawIDs, ok := input["request_ids"].([]any)
	if !ok || len(rawIDs) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "request_ids must be a non-empty array.")
	}
	requestIDs := make([]string, 0, len(rawIDs))
	for index, rawID := range rawIDs {
		requestID, ok := rawID.(string)
		if !ok || strings.TrimSpace(requestID) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "request_ids[%d] must be a non-empty string.", index)
		}
		requestIDs = append(requestIDs, requestID)
	}

	deletedRequests := make([]any, 0, len(requestIDs))
	failedRequestIDs := make([]string, 0)
	for _, requestID := range requestIDs {
		path := "/collections/" + url.PathEscape(collectionID) + "/" + url.PathEscape(requestID)
		payload, err := e.request(ctx, http.MethodDelete, path, nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		deletedRequests = append(deletedRequests, map[string]any{
			"request_id": requestID,
			"response":   payload,
		})
		if !asinDataAPIPayloadSuccessful(payload) {
			failedRequestIDs = append(failedRequestIDs, requestID)
		}
	}

	result := map[string]any{
		"data": map[string]any{
			"collection_id":    collectionID,
			"deleted_count":    len(deletedRequests) - len(failedRequestIDs),
			"deleted_requests": deletedRequests,
		},
		"successful": len(failedRequestIDs) == 0,
	}
	if len(failedRequestIDs) > 0 {
		result["error"] = "Failed to delete request IDs: " + strings.Join(failedRequestIDs, ", ")
	}

	return result, nil
}

func (e *asinDataAPIExecutor) request(ctx context.Context, method, path string, params url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (map[string]any, error) {
	if params == nil {
		params = url.Values{}
	}
	params.Set(auth.QueryName, auth.QueryValue)

	headers := map[string]string{}
	var callBody any
	if body != nil {
		headers["content-type"] = "application/json"
		callBody = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path + "?" + params.Encode(),
		Body:    callBody,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := asinDataAPIPayload(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(asinDataAPIMessage(payload), secret)
		if message == "" {
			message = "ASIN Data API request failed with status " + strconv.Itoa(status)
		}
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests &&
			status != http.StatusUnauthorized && status != http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return asinDataAPINormalize(payload), nil
}

func asinDataAPISetOptional(params url.Values, input map[string]any, field, param string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		params.Set(param, value)
	}
}

func asinDataAPIPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func asinDataAPINormalize(payload any) map[string]any {
	if record, ok := payload.(map[string]any); ok {
		return record
	}
	if text, ok := payload.(string); ok {
		return map[string]any{"message": text}
	}

	return map[string]any{}
}

func asinDataAPIWrap(payload map[string]any) map[string]any {
	successful := asinDataAPIPayloadSuccessful(payload)
	result := map[string]any{
		"data":       payload,
		"successful": successful,
	}
	if !successful {
		result["error"] = asinDataAPIMessage(payload)
	}

	return result
}

func asinDataAPIPayloadSuccessful(payload map[string]any) bool {
	requestInfo, _ := payload["request_info"].(map[string]any)
	success, present := requestInfo["success"]
	return !present || success != false
}

func asinDataAPIMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if requestInfo, ok := record["request_info"].(map[string]any); ok {
		if text, ok := requestInfo["message"].(string); ok && text != "" {
			return text
		}
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}
