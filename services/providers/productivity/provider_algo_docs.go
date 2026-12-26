package productivity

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

const algoDocsBaseURL = "https://api.algodocs.com/v1"

// algoDocsExecutor implements the AlgoDocs document import and extracted data
// actions against the AlgoDocs REST API.
type algoDocsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAlgoDocsExecutor() *algoDocsExecutor {
	return &algoDocsExecutor{client: http.DefaultClient, baseURL: algoDocsBaseURL}
}

func (e *algoDocsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AlgoDocs", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "algo_docs.get_me":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/me", nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := algoDocsRecord(payload, "account identity")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"fullName": algoDocsNullableString(record["fullName"]),
			"email":    algoDocsNullableString(record["email"]),
			"raw":      record,
		}, nil
	case "algo_docs.list_extractors":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/extractors", nil, nil)
		if err != nil {
			return nil, err
		}
		extractors, err := algoDocsRecordArray(payload, "extractor list")
		if err != nil {
			return nil, err
		}

		return map[string]any{"extractors": extractors, "raw": extractors}, nil
	case "algo_docs.list_folders":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/folders", nil, nil)
		if err != nil {
			return nil, err
		}
		folders, err := algoDocsRecordArray(payload, "folder list")
		if err != nil {
			return nil, err
		}

		return map[string]any{"folders": folders, "raw": folders}, nil
	case "algo_docs.upload_document_from_url":
		extractorID, err := algoDocsRequiredString(req.Input, "extractorId")
		if err != nil {
			return nil, err
		}
		folderID, err := algoDocsRequiredString(req.Input, "folderId")
		if err != nil {
			return nil, err
		}
		fileURL, err := algoDocsRequiredString(req.Input, "fileUrl")
		if err != nil {
			return nil, err
		}
		body := &providers.MultipartBody{Parts: []providers.MultipartPart{{Name: "url", Content: []byte(fileURL)}}}
		path := "/document/upload_url/" + providers.JSEncode(extractorID) + "/" + providers.JSEncode(folderID)
		payload, err := e.request(ctx, auth, secret, http.MethodPost, path, nil, body)
		if err != nil {
			return nil, err
		}
		document, err := algoDocsRecord(payload, "document upload")
		if err != nil {
			return nil, err
		}

		return map[string]any{"document": document, "raw": document}, nil
	case "algo_docs.get_extracted_data_by_document":
		documentID, err := algoDocsRequiredInt(req.Input, "documentId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/extracted_data/"+strconv.Itoa(documentID), nil, nil)
		if err != nil {
			return nil, err
		}
		records, err := algoDocsRecordArray(payload, "document extracted data")
		if err != nil {
			return nil, err
		}

		return map[string]any{"records": records, "raw": records}, nil
	case "algo_docs.list_extracted_data":
		extractorID, err := algoDocsRequiredString(req.Input, "extractorId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if folderID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "folderId")); folderID != "" {
			query.Set("folder_id", folderID)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if date := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "date")); date != "" {
			query.Set("date", date)
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/extracted_data/"+providers.JSEncode(extractorID), query, nil)
		if err != nil {
			return nil, err
		}
		records, err := algoDocsRecordArray(payload, "extracted data list")
		if err != nil {
			return nil, err
		}

		return map[string]any{"records": records, "raw": records}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *algoDocsExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if multipart, ok := body.(*providers.MultipartBody); ok {
		call.Multipart = multipart
	} else {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := algoDocsPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(algoDocsErrorMessage(payload, status), secret))
	}

	return payload, nil
}

// algoDocsPayload keeps the reference's leniency: an empty body is an empty
// object and a non-JSON body is returned as text.
func algoDocsPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func algoDocsErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message", "Message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return "AlgoDocs request failed with " + strconv.Itoa(status)
}

func algoDocsRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AlgoDocs %s response is invalid", label)
	}

	return record, nil
}

func algoDocsRecordArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AlgoDocs %s response is invalid", label)
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, err := algoDocsRecord(item, label)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}

	return records, nil
}

func algoDocsNullableString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return nil
}

func algoDocsRequiredString(input map[string]any, name string) (string, error) {
	text, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(text), nil
}

func algoDocsRequiredInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}
