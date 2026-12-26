package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const panjivaBaseURL = "https://api.panjiva.com/latest"

type panjivaCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type panjivaAction struct {
	Path   string
	Method string
	Wrap   string
}

var panjivaActions = map[string]panjivaAction{
	"panjiva.search_shipments":         {Path: "/shipments/search", Method: http.MethodPost},
	"panjiva.get_shipment_refinements": {Path: "/shipments/refinements", Method: http.MethodPost},
	"panjiva.get_shipment_time_series": {Path: "/shipments/time-series", Method: http.MethodPost},
	"panjiva.rollup_shipments":         {Path: "/shipments/rollup", Method: http.MethodPost},
	"panjiva.search_companies":         {Path: "/companies/search", Method: http.MethodPost},
	"panjiva.lookup_companies":         {Path: "/companies/lookup", Method: http.MethodPost},
	"panjiva.rollup_companies":         {Path: "/companies/rollup", Method: http.MethodPost},
	"panjiva.get_company_network":      {Path: "/companies/network", Method: http.MethodPost, Wrap: "network"},
	"panjiva.search_hs_codes":          {Path: "/hs-codes/search", Method: http.MethodPost},
	"panjiva.parse_hs_codes":           {Path: "/hs-codes/parse", Method: http.MethodPost},
	"panjiva.parse_many_hs_codes":      {Path: "/hs-codes/parse-many", Method: http.MethodPost},
	"panjiva.list_data_sources":        {Path: "/metadata/data-sources", Method: http.MethodGet},
	"panjiva.get_data_source_metadata": {Path: "/metadata/data-source/{data_source}", Method: http.MethodGet},
	"panjiva.get_data_source_schema":   {Path: "/metadata/data-source/{data_source}/schema", Method: http.MethodGet, Wrap: "schemas"},
	"panjiva.bulk_search_shipments":    {Path: "/bulk/shipments/search", Method: http.MethodPost},
	"panjiva.bulk_rollup_shipments":    {Path: "/bulk/shipments/rollup", Method: http.MethodPost},
	"panjiva.batch_search_companies":   {Path: "/batch/companies/search", Method: http.MethodPost},
	"panjiva.get_bulk_job_status":      {Path: "/bulk/status/{job_id}", Method: http.MethodGet},
	"panjiva.get_batch_job_status":     {Path: "/batch/status/{job_id}", Method: http.MethodGet},
}

type panjivaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPanjivaExecutor() *panjivaExecutor {
	return &panjivaExecutor{client: http.DefaultClient, baseURL: panjivaBaseURL}
}

func (e *panjivaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := panjivaActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential panjivaCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Panjiva Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Panjiva Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	if credential.ClientID == "" || credential.ClientSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "clientId and clientSecret are required.")
	}

	if err := panjivaValidateDimensions(req.Input["dimensions"]); err != nil {
		return nil, err
	}
	path := action.Path
	for _, field := range []string{"data_source", "job_id"} {
		if !strings.Contains(path, "{"+field+"}") {
			continue
		}
		value, err := providers.ProviderInputString(req.Input, field)
		if err != nil {
			return nil, err
		}
		if value == "." || value == ".." || strings.ContainsAny(value, "/\\") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Panjiva %s.", field)
		}
		path = strings.ReplaceAll(path, "{"+field+"}", url.PathEscape(value))
	}

	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = panjivaBaseURL
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	token, err := panjivaToken(ctx, client, base, credential)
	if err != nil {
		return nil, err
	}
	var body []byte
	if action.Method == http.MethodPost {
		body, err = json.Marshal(req.Input)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Panjiva input could not be encoded.")
		}
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + token,
	}
	if action.Method == http.MethodPost {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  action.Method,
		URL:     base + path,
		Headers: headers,
		RawBody: string(body),
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, credential.ClientSecret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Panjiva")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, credential.ClientSecret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = fmt.Sprintf("Panjiva request failed with status %d", status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), token, credential.ClientSecret)
	}
	if action.Wrap != "" {
		return map[string]any{action.Wrap: payload}, nil
	}

	return payload, nil
}

func panjivaToken(ctx context.Context, client *http.Client, base string, credential panjivaCredential) (string, error) {
	body, err := json.Marshal(map[string]string{
		"grant_type":    "client_credentials",
		"client_id":     credential.ClientID,
		"client_secret": credential.ClientSecret,
	})
	if err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Panjiva credential could not be prepared.")
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     base + "/auth/token",
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		RawBody: string(body),
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, credential.ClientSecret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Panjiva token response")
	if err != nil {
		return "", providers.ProviderRedactError(err, credential.ClientSecret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = fmt.Sprintf("Panjiva token request failed with status %d", status)
		}
		return "", providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.ClientSecret)
	}
	token, err := providers.ProviderInputString(payload, "token")
	if err != nil {
		return "", providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Panjiva returned an invalid token response."), credential.ClientSecret)
	}
	expiresRaw, _ := payload["expires_at"].(string)
	expiresAt, err := time.Parse(time.RFC3339, expiresRaw)
	if err != nil || !expiresAt.After(time.Now()) {
		return "", providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Panjiva returned an invalid token expiration."), credential.ClientSecret)
	}

	return token, nil
}

func panjivaValidateDimensions(value any) error {
	dimensions, ok := value.([]any)
	if !ok {
		return nil
	}
	for index, item := range dimensions {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		offset, _, err := providers.ProviderOptionalNumber(record, "offset")
		if err != nil {
			return err
		}
		size, _, err := providers.ProviderOptionalNumber(record, "size")
		if err != nil {
			return err
		}
		if size == 0 {
			size = 10
		}
		if (index > 0 && offset > 0) || offset+size > 1000 {
			return contract.Errorf(contract.ErrInvalidInput, "Panjiva only permits offset on the first dimension, and offset plus size must not exceed 1000.")
		}
	}

	return nil
}
