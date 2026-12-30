package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"app/services/contract"
	"app/services/providers"
)

const clayBaseURL = "https://api.clay.com/public/v0"
const clayTransferTimeout = 5 * time.Minute
const clayMaxWebhookIDLength = 64

// clayExecutor implements the Clay search, routine and table actions.
type clayExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewClayExecutor(upload providers.TransitUploader) *clayExecutor {
	return &clayExecutor{
		client:  http.DefaultClient,
		baseURL: clayBaseURL,
		upload:  upload,
	}
}

func (e *clayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "clay.get_me", "clay.get_credit_balance", "clay.get_search_query_reference",
		"clay.get_workflow_run_query_reference", "clay.create_search", "clay.get_search_results",
		"clay.run_routine", "clay.get_routine_results", "clay.run_routine_batch",
		"clay.get_routine_batch_results", "clay.query_tables", "clay.query_workflow_runs":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Clay", providers.APIKeyHeader("clay-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "clay.get_me":
		return e.call(ctx, auth, secret, http.MethodGet, "/me", nil)
	case "clay.get_credit_balance":
		return e.call(ctx, auth, secret, http.MethodGet, "/credits/balance", nil)
	case "clay.get_search_query_reference":
		return e.call(ctx, auth, secret, http.MethodGet, "/search/query-mode/reference", nil)
	case "clay.get_workflow_run_query_reference":
		return e.call(ctx, auth, secret, http.MethodGet, "/workflows/runs/query/reference", nil)
	case "clay.create_search":
		return e.call(ctx, auth, secret, http.MethodPost, "/search/query-mode", input)
	case "clay.get_search_results":
		searchID, err := providers.ProviderInputString(input, "search_id")
		if err != nil {
			return nil, err
		}
		segment, err := clayEncodeSegment(searchID)
		if err != nil {
			return nil, err
		}

		return e.call(ctx, auth, secret, http.MethodPost, "/search/query-mode/"+segment+"/run", clayWithout(input, "search_id"))
	case "clay.run_routine":
		routineID, err := providers.ProviderInputString(input, "routine_id")
		if err != nil {
			return nil, err
		}
		segment, err := clayEncodeSegment(routineID)
		if err != nil {
			return nil, err
		}

		return e.call(ctx, auth, secret, http.MethodPost, "/routines/"+segment+"/run", clayWithout(input, "routine_id"))
	case "clay.get_routine_results":
		runID, err := providers.ProviderInputString(input, "routine_run_id")
		if err != nil {
			return nil, err
		}
		segment, err := clayEncodeSegment(runID)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if cursor, ok := input["cursor"].(string); ok {
			query.Set("cursor", cursor)
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		path := "/routines/run/" + segment + "/results"
		if encoded := query.Encode(); encoded != "" {
			path += "?" + encoded
		}

		return e.call(ctx, auth, secret, http.MethodGet, path, nil)
	case "clay.run_routine_batch":
		return e.runBatch(ctx, req, auth, secret, input)
	case "clay.get_routine_batch_results":
		runID, err := providers.ProviderInputString(input, "routine_run_id")
		if err != nil {
			return nil, err
		}
		segment, err := clayEncodeSegment(runID)
		if err != nil {
			return nil, err
		}

		return e.call(ctx, auth, secret, http.MethodGet, "/routines/run-batch/"+segment+"/results", nil)
	case "clay.query_tables":
		return e.call(ctx, auth, secret, http.MethodPost, "/tables/query", input)
	default: // clay.query_workflow_runs
		return e.call(ctx, auth, secret, http.MethodPost, "/workflows/runs/query", input)
	}
}

func (e *clayExecutor) call(
	ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, body map[string]any,
) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    e.baseURL + path,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, isRecord := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := "Clay request failed (HTTP " + strconv.Itoa(status) + ")"
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = "Clay: " + strings.TrimSpace(text)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if parseErr != nil || !isRecord {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Clay returned invalid JSON")
	}

	return record, nil
}

// redirectClient re-checks every redirect target unless private networks are
// explicitly allowed, so an external fileUrl or upload URL cannot bounce into
// a private host.
func (e *clayExecutor) redirectClient(ctx context.Context) *http.Client {
	return e.checkedClient(ctx, false)
}

// uploadRedirectClient also enforces HTTPS on upload PUT redirects unless
// private networks are explicitly allowed.
func (e *clayExecutor) uploadRedirectClient(ctx context.Context) *http.Client {
	return e.checkedClient(ctx, true)
}

func (e *clayExecutor) checkedClient(ctx context.Context, requireHTTPS bool) *http.Client {
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	client := *e.client
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(request, via); err != nil {
				return err
			}
		}
		if allowPrivate {
			return nil
		}
		if requireHTTPS && request.URL.Scheme != "https" {
			return errors.New("Clay upload redirects must use HTTPS")
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

func (e *clayExecutor) runBatch(
	ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, secret string, input map[string]any,
) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Clay batch upload requires streaming transit storage")
	}
	if value, present := input["webhook_id"]; present {
		webhookID, ok := value.(string)
		if !ok || len(webhookID) == 0 || utf8.RuneCountInString(webhookID) > clayMaxWebhookIDLength {
			return nil, contract.Errorf(contract.ErrInvalidInput, "webhook_id must be a string of 1 to %d characters.", clayMaxWebhookIDLength)
		}
	}
	routineID, err := providers.ProviderInputString(input, "routine_id")
	if err != nil {
		return nil, err
	}
	fileURL, err := providers.ProviderInputString(input, "fileUrl")
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(fileURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an absolute http(s) URL")
	}
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must not target a private address")
		}
	}

	body, status, err := providers.DoProviderCall(ctx, e.redirectClient(ctx), providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              fileURL,
		Timeout:          clayTransferTimeout,
		MaxResponseBytes: contract.MaxFileBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "Clay batch file download failed (HTTP "+strconv.Itoa(status)+")")
	}
	if len(body) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Clay batch file is empty")
	}
	if _, err := e.upload(ctx, req.Token, "input.jsonl", body, "application/x-ndjson"); err != nil {
		return nil, err
	}

	segment, err := clayEncodeSegment(routineID)
	if err != nil {
		return nil, err
	}
	upload, err := e.call(ctx, auth, secret, http.MethodPost, "/routines/"+segment+"/run-batch/upload-url", nil)
	if err != nil {
		return nil, err
	}
	uploadURL, _ := upload["upload_url"].(string)
	fileID, _ := upload["file_id"].(string)
	if uploadURL == "" || fileID == "" {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Clay batch upload response is missing upload_url or file_id")
	}
	target, err := url.Parse(uploadURL)
	if err != nil || target.Host == "" || (target.Scheme != "https" && !(allowPrivate && target.Scheme == "http")) {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Clay upload_url must use HTTPS")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(target.Hostname()); err != nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Clay upload_url must target a public address")
		}
	}
	_, status, err = providers.DoProviderCall(ctx, e.uploadRedirectClient(ctx), providers.ProviderCall{
		Method:  http.MethodPut,
		URL:     uploadURL,
		Timeout: clayTransferTimeout,
		RawBody: string(body),
		Headers: map[string]string{
			"content-type":   "application/x-ndjson",
			"content-length": strconv.Itoa(len(body)),
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "Clay batch file upload failed (HTTP "+strconv.Itoa(status)+")")
	}
	start := map[string]any{"file_id": fileID}
	if webhookID, ok := input["webhook_id"].(string); ok {
		start["webhook_id"] = webhookID
	}

	return e.call(ctx, auth, secret, http.MethodPost, "/routines/"+segment+"/run-batch/start", start)
}

func clayWithout(input map[string]any, keys ...string) map[string]any {
	skip := make(map[string]bool, len(keys))
	for _, key := range keys {
		skip[key] = true
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		if !skip[key] {
			out[key] = value
		}
	}

	return out
}

func clayEncodeSegment(value string) (string, error) {
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "Invalid Clay resource ID")
	}

	return providers.JSEncode(value), nil
}

type clayProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewClayProxy() *clayProxy {
	return &clayProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{
				"clay-api-key": apiKey,
				"accept":       "application/json",
				"content-type": "application/json",
				"user-agent":   providers.ProviderUserAgent,
			}
		},
	}}
}

func (p *clayProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Clay")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": clayBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Clay Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
