package knowledge

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const bainiuAPIBaseURL = "https://openapi.bainiudata.com"

var bainiuVersions = map[string]string{
	"bainiu.get_company":               "A1",
	"bainiu.list_company_changes":      "A2",
	"bainiu.list_company_branches":     "A3",
	"bainiu.list_company_shareholders": "B1",
}

type bainiuCredential struct {
	APIKey   string `json:"apiKey"`
	ClientID string `json:"clientId"`
}

// bainiuExecutor implements the Bainiu company lookup and search actions.
type bainiuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBainiuExecutor() *bainiuExecutor {
	return &bainiuExecutor{client: http.DefaultClient, baseURL: bainiuAPIBaseURL}
}

func (e *bainiuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readBainiuCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	form := &bainiuForm{}
	var route string
	switch req.ActionID {
	case "bainiu.resolve_companies":
		route = "get_entid"
		if err := form.addRequired(req.Input, "key"); err != nil {
			return nil, err
		}
		form.addOptional(req.Input, "key_type")
	case "bainiu.search_companies":
		route = "mohu"
		data, err := bainiuSearchData(req.Input)
		if err != nil {
			return nil, err
		}
		form.set("data", data)
	case "bainiu.get_company", "bainiu.list_company_branches", "bainiu.list_company_shareholders", "bainiu.list_company_changes":
		route = "company_detail"
		if err := form.addRequired(req.Input, "key"); err != nil {
			return nil, err
		}
		form.addOptional(req.Input, "key_type")
		form.addOptional(req.Input, "page_index")
		form.addOptional(req.Input, "page_size")
		if req.ActionID == "bainiu.list_company_changes" {
			form.addOptional(req.Input, "alttype")
			form.addOptional(req.Input, "altdate_start")
			form.addOptional(req.Input, "altdate_end")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.request(ctx, credential, route, bainiuVersions[req.ActionID], form)
}

func (e *bainiuExecutor) request(ctx context.Context, credential bainiuCredential, route, version string, form *bainiuForm) (any, error) {
	parts := form.parts
	if version != "" {
		parts = append(parts, providers.MultipartPart{Name: "version", Content: []byte(version)})
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       e.baseURL + "/openapi/common/" + route + "/",
		Multipart: &providers.MultipartBody{Parts: parts},
		Headers:   bainiuSignedHeaders(credential.ClientID, credential.APIKey),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.ClientID), credential.APIKey)
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		payload = nil
	}
	record, _ := payload.(map[string]any)
	code, _ := record["code"].(string)
	if status < 200 || status >= 300 || code != "200" {
		message, _ := record["message"].(string)
		if message == "" {
			message = fmt.Sprintf("HTTP %d", status)
		}
		detail := message
		if code != "" {
			detail = code + ": " + message
		}
		detail = providers.ProviderRedactKey(detail, credential.APIKey)
		detail = providers.ProviderRedactKey(detail, credential.ClientID)
		errorStatus := status
		if errorStatus >= 200 && errorStatus < 300 || errorStatus == 0 {
			errorStatus = http.StatusBadGateway
		}
		return nil, providers.ProviderStatusError(errorStatus, "Bainiu request failed: "+detail)
	}

	result, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bainiu response must be an object.")
	}

	return result, nil
}

type bainiuForm struct {
	parts []providers.MultipartPart
}

func (f *bainiuForm) set(name, value string) {
	f.parts = append(f.parts, providers.MultipartPart{Name: name, Content: []byte(value)})
}

func (f *bainiuForm) addRequired(input map[string]any, name string) error {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return err
	}
	f.set(name, value)

	return nil
}

func (f *bainiuForm) addOptional(input map[string]any, name string) {
	value, ok := input[name]
	if !ok || value == nil {
		return
	}
	f.set(name, bainiuStringValue(value))
}

// bainiuStringValue matches JavaScript String(value) for the scalar JSON
// values an action input can carry.
func bainiuStringValue(value any) string {
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return providers.ProviderStringValue(value)
	}
}

func bainiuSearchData(input map[string]any) (string, error) {
	query, ok := input["data"].(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
	}
	data := make(map[string]any, len(query))
	for key, value := range query {
		data[key] = value
	}
	for _, field := range []string{"page_index", "page_size"} {
		value, ok := data[field]
		if !ok {
			continue
		}
		if value == nil {
			delete(data, field)
			continue
		}
		data[field] = bainiuStringValue(value)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "data is not JSON serializable.")
	}

	return string(encoded), nil
}

func readBainiuCredential(credentials string) (bainiuCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return bainiuCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Bainiu Connection has no api_key credential.")
	}
	var credential bainiuCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return bainiuCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Bainiu Connection credential must be JSON with an apiKey and clientId.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	if credential.APIKey == "" {
		return bainiuCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Bainiu Connection credential needs an apiKey.")
	}
	if credential.ClientID == "" {
		return bainiuCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Bainiu Connection credential needs a clientId.")
	}

	return credential, nil
}

func bainiuSignedHeaders(clientID, clientKey string) map[string]string {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	sum := md5.Sum([]byte(clientID + "-" + timestamp + "-" + clientKey))

	return map[string]string{
		"accept":        "application/json",
		"CLIENTID":      clientID,
		"TIMESPAN":      timestamp,
		"Authorization": strings.ToUpper(hex.EncodeToString(sum[:])),
	}
}

type bainiuProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBainiuProxy() *bainiuProxy {
	return &bainiuProxy{
		baseURL: bainiuAPIBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		},
	}
}

// Proxy forwards caller requests to the Bainiu API with signed headers.
func (p *bainiuProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readBainiuCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	endpoint, err := contract.NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	if endpoint != "/openapi" && !strings.HasPrefix(endpoint, "/openapi/") {
		return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadRequest, Message: "endpoint is not supported for this provider"}
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bainiu Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := *p.forward
	forward.Headers = func(string) map[string]string {
		return bainiuSignedHeaders(credential.ClientID, credential.APIKey)
	}

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.ClientID), credential.APIKey)
	}
	body := providers.ProviderRedactKey(string(response.Body), credential.APIKey)
	response.Body = []byte(providers.ProviderRedactKey(body, credential.ClientID))

	return response, nil
}
