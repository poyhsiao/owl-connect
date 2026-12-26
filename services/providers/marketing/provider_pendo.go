package marketing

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

const pendoDefaultBaseURL = "https://app.pendo.io"

var pendoRegionBases = map[string]string{
	"us":        "https://app.pendo.io",
	"eu":        "https://app.eu.pendo.io",
	"us1":       "https://us1.app.pendo.io",
	"japan":     "https://app.jpn.pendo.io",
	"australia": "https://app.au.pendo.io",
}

type pendoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPendoExecutor() *pendoExecutor {
	return &pendoExecutor{client: http.DefaultClient, baseURL: pendoDefaultBaseURL}
}

type pendoCredential struct {
	APIKey   string `json:"apiKey"`
	Region   string `json:"region"`
	Metadata struct {
		APIKey     string `json:"apiKey"`
		APIBaseURL string `json:"apiBaseUrl"`
		Region     string `json:"region"`
	} `json:"metadata"`
}

func (e *pendoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential pendoCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pendo Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(credential.Metadata.APIKey)
	}
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pendo Connection credential needs an apiKey.")
	}
	baseURL := e.baseURL
	if metadataBase := strings.TrimSpace(credential.Metadata.APIBaseURL); metadataBase != "" {
		if _, known := pendoRegionBases[metadataBase]; known {
			baseURL = metadataBase
		}
	}
	region := strings.TrimSpace(credential.Region)
	if region == "" {
		region = strings.TrimSpace(credential.Metadata.Region)
	}
	if region != "" {
		resolved, ok := pendoRegionBases[strings.ToLower(region)]
		if !ok {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Pendo region must be one of us, eu, us1, japan, or australia.")
		}
		if strings.TrimSpace(credential.Metadata.APIBaseURL) == "" {
			baseURL = resolved
		}
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "pendo.identify":
		path = "/api/v1/token/verify"
	case "pendo.list_pages", "pendo.list_features":
		if req.ActionID == "pendo.list_pages" {
			path = "/api/v1/page"
		} else {
			path = "/api/v1/feature"
		}
		if appID := providers.ProviderOptionalString(input, "appId"); appID != "" {
			query.Set("appId", appID)
		}
		if expand, ok, err := providers.ProviderOptionalBool(input, "expandAllApps"); err != nil {
			return nil, err
		} else if ok && expand {
			query.Set("expand", "*")
		}
	case "pendo.get_pages", "pendo.get_features":
		if req.ActionID == "pendo.get_pages" {
			path = "/api/v1/page"
		} else {
			path = "/api/v1/feature"
		}
		ids, err := providers.ProviderInputStrings(input, "ids")
		if err != nil {
			return nil, err
		}
		query.Set("id", strings.Join(ids, ","))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-pendo-integration-key": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pendoErrorMessage(payload, status), apiKey)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	switch req.ActionID {
	case "pendo.identify":
		record, _ := payload.(map[string]any)
		canWrite := pendoFirstBool(record, "canWrite", "can_write", "write", "writeAccess")
		return map[string]any{"valid": true, "canWrite": canWrite, "raw": payload}, nil
	case "pendo.list_pages", "pendo.get_pages":
		return map[string]any{"pages": pendoArrayPayload(payload)}, nil
	default:
		return map[string]any{"features": pendoArrayPayload(payload)}, nil
	}
}

func pendoArrayPayload(payload any) []any {
	if list, ok := payload.([]any); ok {
		return list
	}
	return []any{}
}

func pendoFirstBool(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if flag, ok := record[key].(bool); ok {
			return flag
		}
	}
	return nil
}

func pendoErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Pendo request failed with HTTP " + strconv.Itoa(status) + "."
}
