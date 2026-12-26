package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const buildiumBaseURL = "https://api.buildium.com"

const buildiumRentalsPath = "/v1/rentals"

type buildiumCredential struct {
	APIKey   string `json:"apiKey"`
	ClientID string `json:"clientId"`
}

// buildiumExecutor implements the Buildium rental read actions.
type buildiumExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBuildiumExecutor() *buildiumExecutor {
	return &buildiumExecutor{client: http.DefaultClient, baseURL: buildiumBaseURL}
}

func (e *buildiumExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Buildium", providers.APIKeyHeader("x-buildium-client-secret", ""))
	if err != nil {
		return nil, err
	}
	credential, err := buildiumReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "buildium.list_properties":
		query, err := buildiumSearchParams(req.Input, []buildiumQueryField{{"orderBy", "orderby"}, {"propertyIds", "propertyids"}})
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath, query, false)
		if err != nil {
			return nil, err
		}
		return buildiumNormalizeList(payload)
	case "buildium.get_property":
		propertyID, err := buildiumPositiveInt(req.Input, "propertyId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath+"/"+strconv.Itoa(propertyID), nil, false)
		if err != nil {
			return nil, err
		}
		property, err := buildiumNormalizeResource(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"property": property}, nil
	case "buildium.list_units":
		query, err := buildiumSearchParams(req.Input, []buildiumQueryField{{"orderBy", "orderby"}, {"propertyIds", "propertyids"}, {"unitIds", "unitids"}})
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath+"/units", query, false)
		if err != nil {
			return nil, err
		}
		return buildiumNormalizeList(payload)
	case "buildium.get_unit":
		unitID, err := buildiumPositiveInt(req.Input, "unitId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath+"/units/"+strconv.Itoa(unitID), nil, false)
		if err != nil {
			return nil, err
		}
		unit, err := buildiumNormalizeResource(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"unit": unit}, nil
	case "buildium.list_owners":
		query, err := buildiumSearchParams(req.Input, []buildiumQueryField{{"orderBy", "orderby"}, {"rentalOwnerIds", "rentalownerids"}})
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath+"/owners", query, false)
		if err != nil {
			return nil, err
		}
		return buildiumNormalizeList(payload)
	case "buildium.get_owner":
		ownerID, err := buildiumPositiveInt(req.Input, "rentalOwnerId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath+"/owners/"+strconv.Itoa(ownerID), nil, false)
		if err != nil {
			return nil, err
		}
		owner, err := buildiumNormalizeResource(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"owner": owner}, nil
	case "buildium.list_property_notes":
		propertyID, err := buildiumPositiveInt(req.Input, "propertyId")
		if err != nil {
			return nil, err
		}
		query, err := buildiumSearchParams(req.Input, []buildiumQueryField{
			{"updatedDateTimeFrom", "updateddatetimefrom"},
			{"updatedDateTimeTo", "updateddatetimeto"},
			{"lastUpdatedByUserId", "lastupdatedbyuserid"},
			{"orderBy", "orderby"},
		})
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath+"/"+strconv.Itoa(propertyID)+"/notes", query, false)
		if err != nil {
			return nil, err
		}
		return buildiumNormalizeList(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads one rental property to prove the client id and secret.
func (e *buildiumExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Buildium", providers.APIKeyHeader("x-buildium-client-secret", ""))
	if err != nil {
		return "", err
	}
	credential, err := buildiumReadCredential(credentials)
	if err != nil {
		return "", err
	}
	query := url.Values{"limit": {"1"}}
	if _, err := e.request(ctx, credential, secret, auth, buildiumRentalsPath, query, true); err != nil {
		return "", err
	}

	return credential.ClientID, nil
}

func (e *buildiumExecutor) request(
	ctx context.Context,
	credential buildiumCredential,
	secret string,
	auth providers.APIKeyAuth,
	path string,
	query url.Values,
	credentialInvalid bool,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"accept":               "application/json",
			"x-buildium-client-id": credential.ClientID,
			auth.HeaderName:        auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(buildiumStatusError(status, payload, credentialInvalid), secret)
	}

	return payload, nil
}

func buildiumStatusError(status int, payload any, credentialInvalid bool) error {
	message := buildiumErrorMessage(payload)
	if message == "" {
		message = "Buildium request failed."
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		// Only QueryIdentity treats 401/403 as an invalid stored credential;
		// action calls report provider rejection as provider_error (issue #45).
		if credentialInvalid {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(status, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound ||
		status == http.StatusUnsupportedMediaType || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func buildiumErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"Message", "message", "Detail", "detail", "Error", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func buildiumNormalizeList(payload any) (map[string]any, error) {
	if items, ok := payload.([]any); ok {
		normalized, err := buildiumNormalizeResources(items)
		if err != nil {
			return nil, err
		}
		return map[string]any{"count": len(normalized), "items": normalized}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buildium returned an invalid list response.")
	}
	rawItems, _ := record["Items"].([]any)
	if rawItems == nil {
		rawItems, _ = record["items"].([]any)
	}
	items, err := buildiumNormalizeResources(rawItems)
	if err != nil {
		return nil, err
	}
	count := len(items)
	if value, ok := record["Count"].(float64); ok {
		count = int(value)
	} else if value, ok := record["count"].(float64); ok {
		count = int(value)
	}

	return map[string]any{"count": count, "items": items}, nil
}

func buildiumNormalizeResources(items []any) ([]any, error) {
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		resource, err := buildiumNormalizeResource(item)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, resource)
	}

	return normalized, nil
}

func buildiumNormalizeResource(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buildium returned an invalid resource response.")
	}

	return record, nil
}

type buildiumQueryField struct {
	input string
	query string
}

func buildiumSearchParams(input map[string]any, fields []buildiumQueryField) (url.Values, error) {
	query := url.Values{}
	for inputKey, queryKey := range map[string]string{"limit": "limit", "offset": "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, inputKey)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(queryKey, strconv.Itoa(value))
		}
	}
	for _, field := range fields {
		value, ok := input[field.input]
		if !ok || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, buildiumScalar(item))
			}
			query.Set(field.query, strings.Join(parts, ","))
			continue
		}
		query.Set(field.query, buildiumScalar(value))
	}

	return query, nil
}

func buildiumScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return fmt.Sprint(typed)
	}
}

func buildiumPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func buildiumReadCredential(credentials string) (buildiumCredential, error) {
	var credential buildiumCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return buildiumCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Buildium Connection credential must be JSON with an apiKey.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	if credential.ClientID == "" {
		return buildiumCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Buildium Connection needs a clientId.")
	}

	return credential, nil
}

type buildiumProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBuildiumProxy() *buildiumProxy {
	return &buildiumProxy{
		baseURL: buildiumBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "x-buildium-client-secret", apiKey
			},
		},
	}
}

func (p *buildiumProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := buildiumReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if req.Headers == nil {
		req.Headers = map[string][]string{}
	}
	for name := range req.Headers {
		if strings.EqualFold(strings.TrimSpace(name), "x-buildium-client-id") {
			delete(req.Headers, name)
		}
	}
	req.Headers["x-buildium-client-id"] = []string{credential.ClientID}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Buildium Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}

	return response, nil
}
