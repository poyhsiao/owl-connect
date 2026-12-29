package marketing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	mopinionAPIBaseURL = "https://api.mopinion.com"
	mopinionAPIVersion = "3.0.0"
)

type mopinionCredential struct {
	PublicKey      string `json:"publicKey"`
	SignatureToken string `json:"signatureToken"`
}

type mopinionRoute struct {
	Path       string
	PathKeys   []string
	Query      []string
	FilterKeys bool
	OutputKey  string
	Collection bool
}

var mopinionRoutes = map[string]mopinionRoute{
	"mopinion.get_account":           {Path: "/account", OutputKey: "account"},
	"mopinion.get_report":            {Path: "/reports/{reportId}", PathKeys: []string{"reportId"}, OutputKey: "report"},
	"mopinion.get_dataset":           {Path: "/datasets/{datasetId}", PathKeys: []string{"datasetId"}, OutputKey: "dataset"},
	"mopinion.list_deployments":      {Path: "/deployments", Query: []string{"page", "limit"}, OutputKey: "deployments", Collection: true},
	"mopinion.get_deployment":        {Path: "/deployments/{deploymentId}", PathKeys: []string{"deploymentId"}, OutputKey: "deployment"},
	"mopinion.list_dataset_feedback": {Path: "/datasets/{datasetId}/feedback", PathKeys: []string{"datasetId"}, Query: []string{"page", "limit", "sort", "order"}, FilterKeys: true, OutputKey: "feedback", Collection: true},
	"mopinion.get_dataset_feedback":  {Path: "/datasets/{datasetId}/feedback/{feedbackId}", PathKeys: []string{"datasetId", "feedbackId"}, OutputKey: "feedback"},
	"mopinion.list_report_feedback":  {Path: "/reports/{reportId}/feedback", PathKeys: []string{"reportId"}, Query: []string{"page", "limit", "sort", "order"}, FilterKeys: true, OutputKey: "feedback", Collection: true},
	"mopinion.get_report_feedback":   {Path: "/reports/{reportId}/feedback/{feedbackId}", PathKeys: []string{"reportId", "feedbackId"}, OutputKey: "feedback"},
	"mopinion.list_dataset_fields":   {Path: "/datasets/{datasetId}/fields", PathKeys: []string{"datasetId"}, OutputKey: "fields", Collection: true},
	"mopinion.list_report_fields":    {Path: "/reports/{reportId}/fields", PathKeys: []string{"reportId"}, OutputKey: "fields", Collection: true},
}

type mopinionExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMopinionExecutor() *mopinionExecutor {
	return &mopinionExecutor{client: http.DefaultClient, baseURL: mopinionAPIBaseURL}
}

func (e *mopinionExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := mopinionRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var cred mopinionCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mopinion Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mopinion Connection credential must be a JSON object.")
	}
	cred.PublicKey = strings.TrimSpace(cred.PublicKey)
	cred.SignatureToken = strings.TrimSpace(cred.SignatureToken)
	if cred.PublicKey == "" || cred.SignatureToken == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "mopinion needs publicKey and signatureToken.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.Path
	for _, key := range route.PathKeys {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", url.PathEscape(value))
	}
	query := url.Values{}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	if route.FilterKeys {
		if filters, ok := input["filters"].(map[string]any); ok {
			for key, value := range filters {
				if value != nil {
					query.Set("filter["+key+"]", providers.ProviderStringValue(value))
				}
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	token := mopinionAuthToken(cred, path)
	headers := map[string]string{
		"version":      mopinionAPIVersion,
		"x-auth-token": token,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, cred.SignatureToken, token)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 || parseErr != nil {
		message := providers.ProviderJSONErrorMessage(raw, "title", "detail", "message")
		if message == "" {
			message = "mopinion request failed with HTTP " + http.StatusText(status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), cred.SignatureToken, token)
	}
	if !route.Collection {
		return map[string]any{route.OutputKey: payload}, nil
	}
	items, meta := mopinionCollection(payload)
	return map[string]any{route.OutputKey: items, "meta": meta}, nil
}

func mopinionAuthToken(cred mopinionCredential, path string) string {
	mac := hmac.New(sha256.New, []byte(cred.SignatureToken))
	_, _ = mac.Write([]byte(path + "|"))
	return base64.StdEncoding.EncodeToString([]byte(cred.PublicKey + ":" + hex.EncodeToString(mac.Sum(nil))))
}

func mopinionCollection(payload any) ([]any, any) {
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}, nil
	}
	for _, key := range []string{"data", "member"} {
		if items, ok := record[key].([]any); ok {
			return items, record["_meta"]
		}
	}
	return []any{record}, nil
}
