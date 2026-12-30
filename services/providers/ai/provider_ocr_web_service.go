package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	ocrWebServiceAPIBaseURL             = "https://www.ocrwebservice.com/restservices"
	ocrWebServiceMaxInputBytes          = 25 << 20
	ocrWebServiceRequestTimeout         = 60 * time.Second
	ocrWebServiceAccountInformationPath = "getAccountInformation"
	ocrWebServiceProcessDocumentPath    = "processDocument"
)

type ocrWebServiceCredential struct {
	Username    string `json:"username"`
	LicenseCode string `json:"licenseCode"`
}

// ocrWebServiceExecutor implements the OCR Web Service account, document
// processing and identity actions plus the OCR Web Service proxy.
type ocrWebServiceExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewOcrWebServiceExecutor() *ocrWebServiceExecutor {
	return &ocrWebServiceExecutor{
		client:              http.DefaultClient,
		baseURL:             ocrWebServiceAPIBaseURL,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *ocrWebServiceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readOcrWebServiceCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "ocr_web_service.get_account_information":
		payload, err := e.request(ctx, credential, ocrWebServiceAccountInformationPath, "execute", http.MethodGet, nil, "")
		if err != nil {
			return nil, err
		}

		return ocrWebServiceAccountInformation(payload)
	case "ocr_web_service.process_document_from_url":
		if req.Input["returnText"] != true && req.Input["outputFormats"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "returnText must be true or outputFormats must be provided")
		}
		fileURL, err := providers.ProviderInputString(req.Input, "fileUrl")
		if err != nil {
			return nil, err
		}
		query, err := ocrWebServiceProcessQuery(req.Input)
		if err != nil {
			return nil, err
		}
		file, err := e.download(ctx, fileURL)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, ocrWebServiceProcessDocumentPath, "execute", http.MethodPost, query, string(file))
		if err != nil {
			return nil, err
		}

		return ocrWebServiceProcessDocument(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity validates the credential against the account endpoint and
// reports the OCR Web Service username.
func (e *ocrWebServiceExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readOcrWebServiceCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, parsed, ocrWebServiceAccountInformationPath, "validate", http.MethodGet, nil, ""); err != nil {
		return "", err
	}

	return "ocr_web_service:" + parsed.Username, nil
}

func (e *ocrWebServiceExecutor) base() string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/")
	}

	return ocrWebServiceAPIBaseURL
}

func (e *ocrWebServiceExecutor) request(
	ctx context.Context,
	credential ocrWebServiceCredential,
	path, phase, method string,
	query url.Values,
	body string,
) (any, error) {
	endpoint := e.base() + "/" + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		RawBody: body,
		Headers: map[string]string{"authorization": ocrWebServiceAuthorization(credential)},
		Timeout: ocrWebServiceRequestTimeout,
	})
	if err != nil {
		return nil, err
	}
	payload, err := ocrWebServiceJSONPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, ocrWebServiceStatusError(status, payload, phase)
	}
	if message := ocrWebServiceErrorMessage(payload); message != "" {
		if phase == "validate" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return payload, nil
}

func ocrWebServiceAuthorization(credential ocrWebServiceCredential) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(credential.Username + ":" + credential.LicenseCode))

	return "Basic " + encoded
}

func ocrWebServiceJSONPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OCR Web Service returned invalid JSON")
	}

	return payload, nil
}

func ocrWebServiceStatusError(status int, payload any, phase string) error {
	message := ocrWebServiceErrorMessage(payload)
	if message == "" {
		message = "OCR Web Service request failed with " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if phase == "validate" && (status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusPaymentRequired) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if phase == "execute" && status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	// 401/403 from a provider mean the provider rejected the request, never
	// the caller's credentials, so providerStatusError folds them into 502.
	return providers.ProviderStatusError(status, message)
}

func ocrWebServiceErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"ErrorMessage", "OCRErrorMessage", "error"} {
		if text := strings.TrimSpace(ocrWebServiceString(record[field])); text != "" {
			return text
		}
	}

	return ""
}

func (e *ocrWebServiceExecutor) download(ctx context.Context, value string) ([]byte, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an absolute http(s) URL")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must not target a private address")
		}
	}

	client := *e.client
	previousRedirect := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previousRedirect != nil {
			if err := previousRedirect(request, via); err != nil {
				return err
			}
		}
		if e.AllowPrivateNetwork {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	ctx, cancel := context.WithTimeout(ctx, ocrWebServiceRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an absolute http(s) URL")
	}
	request.Header.Set("user-agent", providers.ProviderUserAgent)
	response, err := providers.ProviderHTTPClient(ctx, &client).Do(request)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "failed to fetch fileUrl")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "failed to fetch fileUrl: %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, ocrWebServiceMaxInputBytes+1))
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "failed to fetch fileUrl")
	}
	if len(body) > ocrWebServiceMaxInputBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl payload exceeded %d bytes", ocrWebServiceMaxInputBytes)
	}

	return body, nil
}

func ocrWebServiceProcessQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	languages, err := ocrWebServiceStringList(input["languages"])
	if err != nil {
		return nil, err
	}
	if languages != nil {
		query.Set("language", strings.Join(languages, ","))
	}
	ocrWebServiceSet(query, "pagerange", strings.TrimSpace(providers.ProviderOptionalString(input, "pageRange")))
	if value, ok := input["toBlackAndWhite"].(bool); ok {
		query.Set("tobw", strconv.FormatBool(value))
	}
	zones, err := ocrWebServiceZones(input["zones"])
	if err != nil {
		return nil, err
	}
	if zones != nil {
		query.Set("zone", *zones)
	}
	outputFormats, err := ocrWebServiceStringList(input["outputFormats"])
	if err != nil {
		return nil, err
	}
	if outputFormats != nil {
		query.Set("outputformat", strings.Join(outputFormats, ","))
	}
	if value, ok := input["returnText"].(bool); ok {
		query.Set("gettext", strconv.FormatBool(value))
	}
	if value, ok := input["returnWords"].(bool); ok {
		query.Set("getwords", strconv.FormatBool(value))
	}
	if value, ok := input["newline"].(bool); ok && value {
		query.Set("newline", "1")
	}
	ocrWebServiceSet(query, "description", strings.TrimSpace(providers.ProviderOptionalString(input, "description")))

	return query, nil
}

func ocrWebServiceSet(query url.Values, name, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

func ocrWebServiceStringList(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		text = strings.TrimSpace(text)
		if !ok || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "list item is required")
		}
		out = append(out, text)
	}

	return out, nil
}

func ocrWebServiceZones(value any) (*string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, nil
	}
	zones := make([]string, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "zone item must be an object")
		}
		coordinates := make([]string, 0, 4)
		for _, field := range []string{"top", "left", "height", "width"} {
			number, err := ocrWebServiceInteger(record[field], "zone."+field)
			if err != nil {
				return nil, err
			}
			coordinates = append(coordinates, strconv.Itoa(number))
		}
		zones = append(zones, strings.Join(coordinates, ":"))
	}

	joined := strings.Join(zones, ",")

	return &joined, nil
}

func ocrWebServiceInteger(value any, field string) (int, error) {
	switch number := value.(type) {
	case float64:
		if number == float64(int(number)) {
			return int(number), nil
		}
	case int:
		return number, nil
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(number)); err == nil {
			return parsed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", field)
}

func ocrWebServiceAccountInformation(payload any) (map[string]any, error) {
	record, err := ocrWebServiceResponseObject(payload, "OCR Web Service account response")
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"lastProcessingTime": ocrWebServiceNullableString(record["LastProcessingTime"]),
		"subscriptionPlan":   ocrWebServiceNullableString(ocrWebServiceFirst(record["SubcriptionPlan"], record["SubscriptionPlan"])),
		"expirationDate":     ocrWebServiceNullableString(record["ExpirationDate"]),
	}
	if value, ok := ocrWebServiceOptionalInteger(record["AvailablePages"]); ok {
		out["availablePages"] = value
	}
	if value, ok := ocrWebServiceOptionalInteger(record["MaxPages"]); ok {
		out["maxPages"] = value
	}

	return out, nil
}

func ocrWebServiceProcessDocument(payload any) (map[string]any, error) {
	record, err := ocrWebServiceResponseObject(payload, "OCR Web Service processDocument response")
	if err != nil {
		return nil, err
	}
	ocrText := ocrWebServiceTextMatrix(record["OCRText"])
	flat := make([]string, 0)
	for _, zone := range ocrText {
		flat = append(flat, zone...)
	}
	out := map[string]any{
		"text":            strings.Join(flat, "\n"),
		"ocrText":         ocrText,
		"outputFileUrl":   ocrWebServiceNullableString(record["OutputFileUrl"]),
		"taskDescription": ocrWebServiceNullableString(record["TaskDescription"]),
	}
	if value, ok := ocrWebServiceOptionalInteger(record["AvailablePages"]); ok {
		out["availablePages"] = value
	}
	if value, ok := ocrWebServiceOptionalInteger(record["ProcessedPages"]); ok {
		out["processedPages"] = value
	}

	return out, nil
}

func ocrWebServiceTextMatrix(value any) [][]string {
	zones, ok := value.([]any)
	if !ok {
		return [][]string{}
	}
	out := make([][]string, 0, len(zones))
	for _, zone := range zones {
		if pages, ok := zone.([]any); ok {
			row := make([]string, 0, len(pages))
			for _, page := range pages {
				row = append(row, ocrWebServiceString(page))
			}
			out = append(out, row)
			continue
		}
		out = append(out, []string{ocrWebServiceString(zone)})
	}

	return out
}

func ocrWebServiceResponseObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was malformed", label)
	}

	return record, nil
}

func ocrWebServiceNullableString(value any) any {
	text := strings.TrimSpace(ocrWebServiceString(value))
	if text == "" {
		return nil
	}

	return text
}

func ocrWebServiceOptionalInteger(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	case int:
		return number, true
	}

	return 0, false
}

func ocrWebServiceString(value any) string {
	switch text := value.(type) {
	case nil:
		return ""
	case string:
		return text
	case float64:
		return strconv.FormatFloat(text, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(text)
	default:
		return ""
	}
}

func ocrWebServiceFirst(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}

	return nil
}

func readOcrWebServiceCredential(credentials string) (ocrWebServiceCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return ocrWebServiceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The OCR Web Service Connection credential is required.")
	}
	var credential ocrWebServiceCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ocrWebServiceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The OCR Web Service Connection credential must be a JSON object.")
	}
	credential.Username = strings.TrimSpace(credential.Username)
	credential.LicenseCode = strings.TrimSpace(credential.LicenseCode)
	if credential.Username == "" {
		return ocrWebServiceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "username is required")
	}
	if credential.LicenseCode == "" {
		return ocrWebServiceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "licenseCode is required")
	}

	return credential, nil
}

// ocrWebServiceProxy forwards caller requests to OCR Web Service with the
// stored Basic authorization, reusing the bounded generic proxy.
type ocrWebServiceProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewOcrWebServiceProxy() *ocrWebServiceProxy {
	return &ocrWebServiceProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Basic " + apiKey
			},
		},
		baseURL: ocrWebServiceAPIBaseURL,
	}
}

func (p *ocrWebServiceProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readOcrWebServiceCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := p.baseURL
	if baseURL == "" {
		baseURL = ocrWebServiceAPIBaseURL
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": baseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.Username + ":" + credential.LicenseCode)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OCR Web Service Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
