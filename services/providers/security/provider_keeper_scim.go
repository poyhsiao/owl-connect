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

const keeperScimDefaultBaseURL = "https://keepersecurity.com/api/rest/scim/v2"

var keeperScimRegions = map[string]string{
	"us":  "https://keepersecurity.com/api/rest/scim/v2",
	"eu":  "https://keepersecurity.eu/api/rest/scim/v2",
	"au":  "https://keepersecurity.com.au/api/rest/scim/v2",
	"jp":  "https://keepersecurity.jp/api/rest/scim/v2",
	"ca":  "https://keepersecurity.ca/api/rest/scim/v2",
	"gov": "https://govcloud.keepersecurity.us/api/rest/scim/v2",
}

type keeperScimCredential struct {
	APIKey   string         `json:"apiKey"`
	NodeID   string         `json:"nodeId"`
	Region   string         `json:"region"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

// keeperScimExecutor implements the Keeper SCIM v2 directory read actions.
type keeperScimExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKeeperScimExecutor() *keeperScimExecutor {
	return &keeperScimExecutor{client: http.DefaultClient, baseURL: keeperScimDefaultBaseURL}
}

func (e *keeperScimExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := keeperScimParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	regionBase, err := keeperScimRegionBase(credential.Region, e.baseURL)
	if err != nil {
		return nil, err
	}
	nodeBase := strings.TrimRight(regionBase, "/") + "/" + providers.JSEncode(credential.NodeID)

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "keeper_scim.get_service_provider_config":
		path = "/ServiceProviderConfig"
	case "keeper_scim.list_users":
		path = "/Users"
		if err := keeperScimPagination(req.Input, query); err != nil {
			return nil, err
		}
		if filter := providers.ProviderOptionalString(req.Input, "filter"); filter != "" {
			query.Set("filter", filter)
		}
	case "keeper_scim.get_user":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if err := keeperScimSafeSegment(id); err != nil {
			return nil, err
		}
		path = "/Users/" + providers.JSEncode(id)
	case "keeper_scim.list_groups":
		path = "/Groups"
		if err := keeperScimPagination(req.Input, query); err != nil {
			return nil, err
		}
		keeperScimExcludedAttributes(req.Input, query)
	case "keeper_scim.get_group":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if err := keeperScimSafeSegment(id); err != nil {
			return nil, err
		}
		path = "/Groups/" + providers.JSEncode(id)
		keeperScimExcludedAttributes(req.Input, query)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := nodeBase + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + credential.APIKey, "Accept": "application/scim+json, application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, keeperScimStatusError(raw, status, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keeper SCIM response was not an object.")
	}

	switch req.ActionID {
	case "keeper_scim.get_service_provider_config":
		return map[string]any{"config": object}, nil
	case "keeper_scim.get_user":
		return map[string]any{"user": object}, nil
	case "keeper_scim.get_group":
		return map[string]any{"group": object}, nil
	}

	key := "users"
	if req.ActionID == "keeper_scim.list_groups" {
		key = "groups"
	}
	resources, _ := object["Resources"].([]any)
	if resources == nil {
		resources = []any{}
	}
	items := make([]any, 0, len(resources))
	for _, item := range resources {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keeper SCIM list item was not an object.")
		}
		items = append(items, record)
	}
	totalResults := float64(len(items))
	if value, ok := object["totalResults"].(float64); ok {
		totalResults = value
	}
	startIndex := float64(1)
	if value, ok := object["startIndex"].(float64); ok {
		startIndex = value
	}
	itemsPerPage := float64(len(items))
	if value, ok := object["itemsPerPage"].(float64); ok {
		itemsPerPage = value
	}
	schemas := []any{}
	if value, ok := object["schemas"].([]any); ok {
		schemas = value
	}

	return map[string]any{
		key:            items,
		"totalResults": totalResults,
		"startIndex":   startIndex,
		"itemsPerPage": itemsPerPage,
		"schemas":      schemas,
		"raw":          object,
	}, nil
}

func keeperScimParseCredential(credentials string) (keeperScimCredential, error) {
	var credential keeperScimCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Keeper SCIM Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Keeper SCIM Connection credential needs an apiKey.")
	}
	if credential.NodeID == "" {
		credential.NodeID = keeperScimNestedString(credential.Values, "nodeId")
	}
	if credential.NodeID == "" {
		credential.NodeID = keeperScimNestedString(credential.Metadata, "nodeId")
	}
	if strings.TrimSpace(credential.NodeID) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Keeper SCIM Connection needs a nodeId.")
	}
	if credential.Region == "" {
		credential.Region = keeperScimNestedString(credential.Values, "region")
	}
	if credential.Region == "" {
		credential.Region = keeperScimNestedString(credential.Metadata, "region")
	}

	return credential, nil
}

func keeperScimSafeSegment(id string) error {
	if id == "." || id == ".." {
		return contract.Errorf(contract.ErrInvalidInput, "id must not be a dot path segment.")
	}

	return nil
}

func keeperScimNestedString(record map[string]any, key string) string {
	value, _ := record[key].(string)
	return strings.TrimSpace(value)
}

func keeperScimRegionBase(region, defaultBase string) (string, error) {
	// A non-default baseURL is a test override; keep it regardless of region.
	if defaultBase != keeperScimDefaultBaseURL {
		return defaultBase, nil
	}
	if strings.TrimSpace(region) == "" {
		return defaultBase, nil
	}
	base, ok := keeperScimRegions[strings.ToLower(strings.TrimSpace(region))]
	if !ok {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Unsupported Keeper SCIM data center: %s.", region)
	}

	return base, nil
}

func keeperScimPagination(input map[string]any, query url.Values) error {
	if startIndex, ok, err := providers.ProviderOptionalInt(input, "startIndex"); err != nil {
		return err
	} else if ok {
		if startIndex < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "startIndex must be at least 1.")
		}
		query.Set("startIndex", strconv.Itoa(startIndex))
	}
	if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
		return err
	} else if ok {
		if count < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "count must be at least 1.")
		}
		query.Set("count", strconv.Itoa(count))
	}

	return nil
}

func keeperScimExcludedAttributes(input map[string]any, query url.Values) {
	items, _ := input["excludedAttributes"].([]any)
	if items == nil {
		return
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			values = append(values, text)
		}
	}
	if len(values) > 0 {
		query.Set("excludedAttributes", strings.Join(values, ","))
	}
}

func keeperScimStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range []string{"detail", "error_description", "error", "message"} {
				if text, _ := object[field].(string); text != "" {
					message = text
					break
				}
			}
		} else if text, ok := value.(string); ok {
			message = text
		}
	}
	if message == "" {
		message = "Keeper SCIM request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
