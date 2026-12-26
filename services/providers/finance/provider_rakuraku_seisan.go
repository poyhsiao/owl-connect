package finance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type rakurakuSeisanExecutor struct {
	client              *http.Client
	upload              providers.TransitUploader
	AllowPrivateNetwork bool
}

func NewRakurakuSeisanExecutor(upload providers.TransitUploader) *rakurakuSeisanExecutor {
	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &rakurakuSeisanExecutor{
		client:              &client,
		upload:              upload,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

type rakurakuSeisanCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

func (e *rakurakuSeisanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential rakurakuSeisanCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Rakuraku Seisan Connection credential needs an apiKey.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	switch req.ActionID {
	case "rakuraku_seisan.download_journal_file":
		if e.upload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan journal downloads require transit file storage.")
		}
		id, err := providers.ProviderInputString(input, "fileGenerateId")
		if err != nil {
			return nil, err
		}
		var header http.Header
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:           http.MethodGet,
			URL:              baseURL + "/api/v1/fileGenerate/" + providers.JSEncode(id) + "/result",
			Headers:          map[string]string{"X-RS-apitoken": apiKey},
			MaxResponseBytes: 64 << 20,
			ResponseHeader:   &header,
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey)
		}
		prefix := strings.TrimSpace(string(raw[:min(len(raw), 1024)]))
		if status < 200 || status >= 300 || strings.HasPrefix(prefix, "{") || strings.Contains(strings.SplitN(prefix, "\n", 2)[0], "Status: 503 Maintenance mode") {
			return nil, providers.ProviderRedactError(rakurakuSeisanStatusError(status, raw), apiKey)
		}
		if strings.HasPrefix(prefix, "<") {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan returned HTML instead of a journal file.")
		}
		name := rakurakuSeisanFilename(header.Get("content-disposition"), id)
		mimeType := header.Get("content-type")
		if parsed, _, err := mime.ParseMediaType(mimeType); err == nil {
			mimeType = parsed
		}
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		record, err := e.upload(ctx, req.Token, name, raw, mimeType)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey)
		}
		return map[string]any{"file": record}, nil

	case "rakuraku_seisan.import_master_csv":
		fileURL, err := providers.ProviderInputString(input, "fileUrl")
		if err != nil {
			return nil, err
		}
		masterID, ok, err := providers.ProviderOptionalInt(input, "masterId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "masterId must be an integer.")
		}
		duplicateKey := 0
		if value, ok, err := providers.ProviderOptionalInt(input, "duplicateKey"); err != nil {
			return nil, err
		} else if ok {
			duplicateKey = value
		}
		if masterID == 18 && duplicateKey == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Approver imports require duplicateKey 1.")
		}
		csvRaw, csvStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:           http.MethodGet,
			URL:              fileURL,
			MaxResponseBytes: 5 << 20,
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey)
		}
		if csvStatus < 200 || csvStatus >= 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan CSV download failed with HTTP %d.", csvStatus)
		}
		if len(bytes.TrimSpace(csvRaw)) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "CSV file must not be empty.")
		}
		jsonBody, _ := json.Marshal(map[string]any{
			"masterId":          masterID,
			"duplicateKey":      duplicateKey,
			"sendPasswordEmail": boolInt(input["sendPasswordEmail"]),
			"createCategory":    boolInt(input["createCategory"]),
		})
		body := &providers.MultipartBody{Parts: []providers.MultipartPart{
			{Name: "json", Content: jsonBody},
			{Name: "uploadFile", FileName: "import.csv", ContentType: "application/octet-stream", Content: csvRaw},
		}}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:    http.MethodPost,
			URL:       baseURL + "/api/v1/csvimport",
			Multipart: body,
			Headers:   map[string]string{"X-RS-apitoken": apiKey},
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey)
		}
		payload, err := rakurakuSeisanAPIResponse(status, raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		processID, _ := payload["processId"].(string)
		if processID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan response is missing processId.")
		}
		return map[string]any{"processId": processID}, nil

	case "rakuraku_seisan.get_import_status":
		processID, err := providers.ProviderInputString(input, "processId")
		if err != nil {
			return nil, err
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     baseURL + "/api/v1/csvimportprocess/" + providers.JSEncode(processID),
			Headers: map[string]string{"X-RS-apitoken": apiKey},
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey)
		}
		payload, err := rakurakuSeisanAPIResponse(status, raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		processStatus, _ := payload["processStatus"].(string)
		if processStatus == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan response is missing processStatus.")
		}
		items, _ := payload["items"].(map[string]any)
		result := map[string]any{"processStatus": processStatus, "raw": payload}
		if value, ok := items["successCount"]; ok {
			count, err := rakurakuSeisanCount(value)
			if err != nil {
				return nil, providers.ProviderRedactError(err, apiKey)
			}
			result["successCount"] = count
		}
		if value, ok := items["failureCount"]; ok {
			count, err := rakurakuSeisanCount(value)
			if err != nil {
				return nil, providers.ProviderRedactError(err, apiKey)
			}
			result["failureCount"] = count
		}
		return result, nil

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *rakurakuSeisanExecutor) normalizeBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an HTTPS company URL with one account path and no credentials, query, or fragment.")
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) != 1 || segments[0] == "" || strings.Contains(segments[0], "%") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an HTTPS company URL with one account path.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target a private address.")
		}
	}

	return parsed.Scheme + "://" + parsed.Host + "/" + segments[0], nil
}

func rakurakuSeisanAPIResponse(status int, raw []byte) (map[string]any, error) {
	prefix := strings.TrimSpace(string(raw[:min(len(raw), 1024)]))
	if strings.Contains(strings.SplitN(prefix, "\n", 2)[0], "Status: 503 Maintenance mode") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan is under maintenance.")
	}
	var payload map[string]any
	isJSON := strings.HasPrefix(prefix, "{")
	if isJSON {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 || (isJSON && payload["status"] == "error") {
		return nil, rakurakuSeisanStatusError(status, raw)
	}
	if prefix != "" && !isJSON {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan returned an invalid response.")
	}
	if payload == nil {
		payload = map[string]any{}
	}

	return payload, nil
}

func rakurakuSeisanStatusError(status int, raw []byte) error {
	if strings.Contains(string(raw[:min(len(raw), 1024)]), "Status: 503 Maintenance mode") {
		return providers.ProviderStatusError(http.StatusServiceUnavailable, "Rakuraku Seisan is under maintenance.")
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return providers.ProviderStatusError(status, "")
	}
	errors, _ := payload["errors"].(map[string]any)
	msg, _ := errors["msg"].(string)
	code, _ := errors["code"].(string)
	var details []string
	if list, ok := errors["description"].([]any); ok {
		for _, item := range list {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := entry["name"].(string)
			text, _ := entry["msg"].(string)
			if name != "" && text != "" {
				details = append(details, name+": "+text)
			} else if text != "" {
				details = append(details, text)
			}
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", status)
	}
	message := "Rakuraku Seisan: " + msg
	if code != "" {
		message += " (code " + code + ")"
	}
	if len(details) > 0 {
		message += ": " + strings.Join(details, "; ")
	}
	if status >= 200 && status < 300 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func rakurakuSeisanCount(value any) (int, error) {
	if number, ok := providers.ProviderInteger(value); ok && number >= 0 {
		return number, nil
	}
	if text, ok := value.(string); ok {
		if number, err := strconv.Atoi(strings.TrimSpace(text)); err == nil && number >= 0 {
			return number, nil
		}
	}
	return 0, contract.Errorf(contract.ErrProviderRequest, "Rakuraku Seisan returned an invalid import count.")
}

func boolInt(value any) int {
	if boolean, ok := value.(bool); ok && boolean {
		return 1
	}

	return 0
}

func rakurakuSeisanFilename(disposition, id string) string {
	for _, part := range strings.Split(disposition, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "filename=") {
			name := strings.Trim(part[len("filename="):], `"`)
			if slash := strings.LastIndexAny(name, `/\`); slash >= 0 {
				name = name[slash+1:]
			}
			if name != "" {
				return name
			}
		}
	}

	return "journal-" + id + ".dat"
}
