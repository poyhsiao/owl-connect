package devtools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cloudflareWorkersAPIBaseURL = "https://api.cloudflare.com/client/v4"

type cloudflareWorkerCredential struct {
	APIKey    string `json:"apiKey"`
	AccountID string `json:"accountId"`
}

// cloudflareWorkerExecutor implements the Cloudflare Workers platform actions.
// This slice covers accounts, workers, and worker script listing.
type cloudflareWorkerExecutor struct {
	client *http.Client
	apiURL string
}

func NewCloudflareWorkerExecutor() *cloudflareWorkerExecutor {
	return &cloudflareWorkerExecutor{client: http.DefaultClient, apiURL: cloudflareWorkersAPIBaseURL}
}

func (e *cloudflareWorkerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readCloudflareWorkerCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if out, handled, err := e.scriptActions(ctx, credential, req); handled {
		return out, err
	}
	if out, handled, err := e.buildAndSecretActions(ctx, credential, req); handled {
		return out, err
	}

	switch req.ActionID {
	case "cloudflare_worker.list_accounts":
		query := url.Values{"page": {"1"}, "per_page": {"50"}}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil {
			return nil, err
		} else if ok {
			query.Set("per_page", strconv.Itoa(perPage))
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, "/accounts", query, nil, false)
		if err != nil {
			return nil, err
		}
		accounts, err := cloudflareAccountList(envelope["result"])
		if err != nil {
			return nil, err
		}

		return map[string]any{"accounts": accounts, "resultInfo": providers.CloudflareResultInfo(envelope["result_info"])}, nil
	case "cloudflare_worker.list_workers":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		cloudflarePagination(query, req.Input)
		for field, name := range map[string]string{"order": "order", "orderBy": "order_by"} {
			if value, ok := providers.CloudflareOptionalString(req.Input[field]); ok {
				query.Set(name, value)
			}
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/workers/workers", query, nil, false)
		if err != nil {
			return nil, err
		}
		workers, err := cloudflareWorkerList(envelope["result"])
		if err != nil {
			return nil, err
		}

		return map[string]any{"workers": workers, "resultInfo": providers.CloudflareResultInfo(envelope["result_info"])}, nil
	case "cloudflare_worker.get_worker", "cloudflare_worker.create_worker", "cloudflare_worker.update_worker",
		"cloudflare_worker.edit_worker", "cloudflare_worker.delete_worker":
		return e.mutateWorker(ctx, credential, req)
	case "cloudflare_worker.list_worker_scripts":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		cloudflarePagination(query, req.Input)
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts", query, nil, false)
		if err != nil {
			return nil, err
		}
		scripts, err := cloudflareWorkerScriptList(envelope["result"])
		if err != nil {
			return nil, err
		}

		return map[string]any{"scripts": scripts, "resultInfo": providers.CloudflareResultInfo(envelope["result_info"])}, nil
	case "cloudflare_worker.search_worker_scripts":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, err
		}
		id, hasID := providers.CloudflareOptionalString(req.Input["id"])
		name, hasName := providers.CloudflareOptionalString(req.Input["name"])
		if !hasID && !hasName {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id or name is required")
		}
		query := url.Values{}
		if hasID {
			query.Set("id", id)
		}
		if hasName {
			query.Set("name", name)
		}
		if orderBy, ok := providers.CloudflareOptionalString(req.Input["orderBy"]); ok {
			query.Set("order_by", orderBy)
		}
		cloudflarePagination(query, req.Input)
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts-search", query, nil, false)
		if err != nil {
			return nil, err
		}
		scripts, err := cloudflareWorkerScriptList(envelope["result"])
		if err != nil {
			return nil, err
		}

		return map[string]any{"scripts": scripts, "resultInfo": providers.CloudflareResultInfo(envelope["result_info"])}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *cloudflareWorkerExecutor) mutateWorker(ctx context.Context, credential cloudflareWorkerCredential, req contract.ExecuteRequest) (any, error) {
	accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	var body map[string]any
	if req.ActionID != "cloudflare_worker.get_worker" {
		body = buildCloudflareWorkerMutationBody(req.Input)
		method = map[string]string{
			"cloudflare_worker.create_worker": http.MethodPost,
			"cloudflare_worker.update_worker": http.MethodPut,
			"cloudflare_worker.edit_worker":   http.MethodPatch,
			"cloudflare_worker.delete_worker": http.MethodDelete,
		}[req.ActionID]
	}
	if req.ActionID == "cloudflare_worker.edit_worker" {
		provided := false
		for _, field := range []string{"name", "logpush", "observability", "subdomain", "tags", "tailConsumers"} {
			if _, ok := req.Input[field]; ok {
				provided = true
			}
		}
		if !provided {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one Worker field must be provided")
		}
	}
	path := "/accounts/" + url.PathEscape(accountID) + "/workers/workers"
	workerID := ""
	if req.ActionID != "cloudflare_worker.create_worker" {
		workerID, err = providers.ProviderInputString(req.Input, "workerId")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(workerID)
	}
	envelope, err := e.requestEnvelope(ctx, credential, method, path, nil, body, false)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "cloudflare_worker.delete_worker" {
		return map[string]any{"id": workerID, "deleted": true}, nil
	}
	worker, err := cloudflareWorker(envelope["result"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"worker": worker}, nil
}

// QueryIdentity verifies the API token, falling back to the account-scoped
// verification endpoint when the token is not a user token.
func (e *cloudflareWorkerExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readCloudflareWorkerCredential(credential)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(parsed.AccountID) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "accountId is required")
	}
	envelope, status, err := e.requestEnvelopeStatus(ctx, parsed, http.MethodGet, "/user/tokens/verify", nil, nil, true)
	if err != nil {
		if status != http.StatusBadRequest {
			return "", err
		}
		envelope, _, err = e.requestEnvelopeStatus(ctx, parsed, http.MethodGet, "/accounts/"+url.PathEscape(parsed.AccountID)+"/tokens/verify", nil, nil, true)
		if err != nil {
			return "", err
		}
	}
	if _, err := providers.CloudflareTokenVerification(envelope); err != nil {
		return "", err
	}

	return parsed.AccountID, nil
}

func readCloudflareWorkerCredential(credentials string) (cloudflareWorkerCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return cloudflareWorkerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cloudflare Worker Connection credential is required.")
	}
	var credential cloudflareWorkerCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return cloudflareWorkerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cloudflare Worker Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.AccountID = strings.TrimSpace(credential.AccountID)
	if credential.APIKey == "" {
		return cloudflareWorkerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "apiKey is required")
	}

	return credential, nil
}

func resolveCloudflareWorkerAccountID(input map[string]any, credential cloudflareWorkerCredential) (string, error) {
	inputAccountID, _ := providers.CloudflareOptionalString(input["accountId"])
	accountID := credential.AccountID
	if accountID == "" {
		accountID = inputAccountID
	}
	if accountID == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "accountId is required in the connected credential")
	}
	if inputAccountID != "" && inputAccountID != accountID {
		return "", contract.Errorf(contract.ErrInvalidInput, "accountId must match the connected credential")
	}

	return accountID, nil
}

func (e *cloudflareWorkerExecutor) requestEnvelope(ctx context.Context, credential cloudflareWorkerCredential, method, path string, query url.Values, body map[string]any, validate bool) (map[string]any, error) {
	envelope, _, err := e.requestEnvelopeStatus(ctx, credential, method, path, query, body, validate)

	return envelope, err
}

func (e *cloudflareWorkerExecutor) requestEnvelopeStatus(ctx context.Context, credential cloudflareWorkerCredential, method, path string, query url.Values, body map[string]any, validate bool) (map[string]any, int, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + credential.APIKey,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers})
	if err != nil {
		return nil, 0, err
	}
	envelope := providers.CloudflareEnvelope(raw, status)
	if status < 200 || status >= 300 || envelope["success"] == false {
		return nil, status, providers.CloudflareError(status, envelope, validate)
	}

	return envelope, status, nil
}

func cloudflarePagination(query url.Values, input map[string]any) {
	for field, name := range map[string]string{"page": "page", "perPage": "per_page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
}

func cloudflareRequiredString(record map[string]any, field string) (string, error) {
	value, ok := providers.CloudflareOptionalString(record[field])
	if !ok || value == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare response: missing %s", field)
	}

	return value, nil
}

func cloudflareStringArray(value any) any {
	array, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func cloudflareObjectArray(value any) any {
	array, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func cloudflareCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func cloudflareAccountList(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare accounts response")
	}
	accounts := make([]any, 0, len(array))
	for _, item := range array {
		account, err := providers.CloudflareObject(item, "cloudflare account")
		if err != nil {
			return nil, err
		}
		id, err := cloudflareRequiredString(account, "id")
		if err != nil {
			return nil, err
		}
		normalized := map[string]any{"id": id}
		if name, ok := providers.CloudflareOptionalString(account["name"]); ok {
			normalized["name"] = name
		}
		if accountType, ok := providers.CloudflareOptionalString(account["type"]); ok {
			normalized["type"] = accountType
		}
		accounts = append(accounts, normalized)
	}

	return accounts, nil
}

func cloudflareWorkerList(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker list response")
	}
	workers := make([]any, 0, len(array))
	for _, item := range array {
		worker, err := cloudflareWorker(item)
		if err != nil {
			return nil, err
		}
		workers = append(workers, worker)
	}

	return workers, nil
}

func cloudflareWorker(value any) (map[string]any, error) {
	worker, err := providers.CloudflareObject(value, "cloudflare worker")
	if err != nil {
		return nil, err
	}
	id, err := cloudflareRequiredString(worker, "id")
	if err != nil {
		return nil, err
	}
	name, ok := providers.CloudflareOptionalString(worker["name"])
	if !ok || name == "" {
		name = id
	}
	fields := map[string]any{
		"id":            id,
		"name":          name,
		"observability": worker["observability"],
		"references":    worker["references"],
		"subdomain":     worker["subdomain"],
		"tags":          cloudflareStringArray(worker["tags"]),
		"tailConsumers": cloudflareObjectArray(worker["tail_consumers"]),
	}
	if logpush, ok := worker["logpush"].(bool); ok {
		fields["logpush"] = logpush
	}
	for field, name := range map[string]string{
		"createdOn": "created_on", "updatedOn": "updated_on", "deployedOn": "deployed_on",
	} {
		if text, ok := providers.CloudflareOptionalString(worker[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields), nil
}

func cloudflareWorkerScriptList(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker script list response")
	}
	scripts := make([]any, 0, len(array))
	for _, item := range array {
		scripts = append(scripts, cloudflareWorkerScript(item))
	}

	return scripts, nil
}

func cloudflareWorkerScript(value any) map[string]any {
	script, ok := value.(map[string]any)
	if !ok {
		if value == nil {
			return map[string]any{}
		}
		return map[string]any{"raw": value}
	}
	id, _ := providers.CloudflareOptionalString(script["id"])
	name, hasName := providers.CloudflareOptionalString(script["script_name"])
	if !hasName {
		name, hasName = providers.CloudflareOptionalString(script["name"])
	}
	if !hasName {
		name = id
	}
	tag, hasTag := providers.CloudflareOptionalString(script["tag"])
	if !hasTag {
		tag, hasTag = providers.CloudflareOptionalString(script["script_tag"])
	}
	if !hasTag && id != "" && id != name {
		tag, hasTag = id, true
	}
	fields := map[string]any{
		"name":                 name,
		"compatibilityFlags":   cloudflareStringArray(script["compatibility_flags"]),
		"handlers":             cloudflareStringArray(script["handlers"]),
		"tags":                 cloudflareStringArray(script["tags"]),
		"logpush":              script["logpush"],
		"environmentIsDefault": script["environment_is_default"],
		"observability":        script["observability"],
	}
	if hasTag {
		fields["scriptTag"] = tag
	}
	for field, name := range map[string]string{
		"createdOn": "created_on", "modifiedOn": "modified_on", "compatibilityDate": "compatibility_date",
		"entrypoint": "entrypoint", "usageModel": "usage_model", "placementMode": "placement_mode",
		"environmentName": "environment_name", "serviceName": "service_name",
	} {
		if text, ok := providers.CloudflareOptionalString(script[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields)
}

func buildCloudflareWorkerMutationBody(input map[string]any) map[string]any {
	fields := map[string]any{}
	for field, name := range map[string]string{"name": "name", "logpush": "logpush", "observability": "observability", "subdomain": "subdomain"} {
		if value, ok := input[field]; ok {
			fields[name] = value
		}
	}
	if tags, ok := input["tags"].([]any); ok {
		normalized := make([]any, 0, len(tags))
		for _, tag := range tags {
			normalized = append(normalized, fmt.Sprint(tag))
		}
		fields["tags"] = normalized
	}
	if consumers, ok := input["tailConsumers"].([]any); ok {
		normalized := make([]any, 0, len(consumers))
		for _, consumer := range consumers {
			if record, ok := consumer.(map[string]any); ok {
				normalized = append(normalized, record)
			}
		}
		fields["tail_consumers"] = normalized
	}

	return fields
}

const (
	cloudflareDefaultModuleName        = "main.js"
	cloudflareDefaultModuleContentType = "application/javascript+module"
)

// requestEnvelopeMultipart sends a multipart/form-data body (script uploads).
func (e *cloudflareWorkerExecutor) requestEnvelopeMultipart(ctx context.Context, credential cloudflareWorkerCredential, method, path string, query url.Values, multipartBody *providers.MultipartBody) (map[string]any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    method,
		URL:       target,
		Multipart: multipartBody,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Bearer " + credential.APIKey,
		},
	})
	if err != nil {
		return nil, err
	}
	envelope := providers.CloudflareEnvelope(raw, status)
	if status < 200 || status >= 300 || envelope["success"] == false {
		return nil, providers.CloudflareError(status, envelope, false)
	}

	return envelope, nil
}

// requestText reads a plain or multipart text response (script content).
func (e *cloudflareWorkerExecutor) requestText(ctx context.Context, credential cloudflareWorkerCredential, method, path string) (map[string]any, error) {
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    e.apiURL + path,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Bearer " + credential.APIKey,
		},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		envelope := providers.CloudflareEnvelope(raw, status)
		return nil, providers.CloudflareError(status, envelope, false)
	}

	return cloudflareTextResponse(raw, header.Get("content-type")), nil
}

func (e *cloudflareWorkerExecutor) scriptActions(ctx context.Context, credential cloudflareWorkerCredential, req contract.ExecuteRequest) (any, bool, error) {
	switch req.ActionID {
	case "cloudflare_worker.upload_worker_script":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, true, err
		}
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		multipartBody, err := buildCloudflareWorkerScriptUpload(req.Input)
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		if inherit, ok := providers.CloudflareOptionalString(req.Input["bindingsInherit"]); ok {
			query.Set("bindings_inherit", inherit)
		}
		envelope, err := e.requestEnvelopeMultipart(ctx, credential, http.MethodPut, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts/"+url.PathEscape(scriptName), query, multipartBody)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"script": cloudflareWorkerScript(envelope["result"])}, true, nil
	case "cloudflare_worker.put_worker_script_content":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, true, err
		}
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		contentType, ok := providers.CloudflareOptionalString(req.Input["contentType"])
		if !ok {
			contentType = cloudflareDefaultModuleContentType
		}
		multipartBody, err := buildCloudflareWorkerScriptContent(req.Input, contentType)
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelopeMultipart(ctx, credential, http.MethodPut, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts/"+url.PathEscape(scriptName)+"/content", nil, multipartBody)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"script": cloudflareWorkerScript(envelope["result"])}, true, nil
	case "cloudflare_worker.get_worker_script_content":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, true, err
		}
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		out, err := e.requestText(ctx, credential, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts/"+url.PathEscape(scriptName)+"/content/v2")
		return out, true, err
	case "cloudflare_worker.get_worker_script_settings":
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, true, err
		}
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts/"+url.PathEscape(scriptName)+"/settings", nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"settings": cloudflareWorkerScriptSettings(envelope["result"])}, true, nil
	case "cloudflare_worker.patch_worker_script_settings":
		patchFields := []string{
			"bindings", "compatibilityDate", "compatibilityFlags", "logpush", "observability",
			"placementMode", "tags", "tailConsumers", "usageModel", "limits", "migrations",
		}
		provided := false
		for _, field := range patchFields {
			if _, ok := req.Input[field]; ok {
				provided = true
			}
		}
		if !provided {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "at least one Worker settings field must be provided")
		}
		accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
		if err != nil {
			return nil, true, err
		}
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		settings, err := json.Marshal(buildCloudflareWorkerScriptSettingsBody(req.Input))
		if err != nil {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "The Worker settings are not JSON serializable.")
		}
		multipartBody := &providers.MultipartBody{Parts: []providers.MultipartPart{{
			Name: "settings", FileName: "settings.json", ContentType: "application/json", Content: settings,
		}}}
		envelope, err := e.requestEnvelopeMultipart(ctx, credential, http.MethodPatch, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts/"+url.PathEscape(scriptName)+"/settings", nil, multipartBody)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"settings": cloudflareWorkerScriptSettings(envelope["result"])}, true, nil
	}

	return nil, false, nil
}

func buildCloudflareWorkerScriptUpload(input map[string]any) (*providers.MultipartBody, error) {
	mainModuleName, ok := providers.CloudflareOptionalString(input["mainModuleName"])
	if !ok || mainModuleName == "" {
		mainModuleName = cloudflareDefaultModuleName
	}
	mainModuleContentType, ok := providers.CloudflareOptionalString(input["mainModuleContentType"])
	if !ok || mainModuleContentType == "" {
		mainModuleContentType = cloudflareDefaultModuleContentType
	}
	mainModuleContent, err := providers.ProviderInputString(input, "mainModuleContent")
	if err != nil {
		return nil, err
	}
	parts := []providers.MultipartPart{{
		Name: mainModuleName, FileName: mainModuleName, ContentType: mainModuleContentType, Content: []byte(mainModuleContent),
	}}
	if modules, ok := input["modules"].([]any); ok {
		for _, raw := range modules {
			module, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "modules must contain objects.")
			}
			moduleName, err := providers.ProviderInputString(module, "name")
			if err != nil {
				return nil, err
			}
			moduleType, ok := providers.CloudflareOptionalString(module["contentType"])
			if !ok || moduleType == "" {
				moduleType = cloudflareDefaultModuleContentType
			}
			parts = append(parts, providers.MultipartPart{
				Name: moduleName, FileName: moduleName, ContentType: moduleType,
				Content: []byte(fmt.Sprint(module["content"])),
			})
		}
	}
	metadata, err := json.Marshal(buildCloudflareWorkerScriptUploadMetadata(input, mainModuleName))
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Worker script metadata is not JSON serializable.")
	}
	parts = append(parts, providers.MultipartPart{Name: "metadata", FileName: "metadata.json", ContentType: "application/json", Content: metadata})

	return &providers.MultipartBody{Parts: parts}, nil
}

func buildCloudflareWorkerScriptUploadMetadata(input map[string]any, mainModuleName string) map[string]any {
	fields := map[string]any{
		"main_module":         mainModuleName,
		"bindings":            cloudflareObjectArray(input["bindings"]),
		"compatibility_flags": cloudflareStringArray(input["compatibilityFlags"]),
		"tags":                cloudflareStringArray(input["tags"]),
		"tail_consumers":      cloudflareObjectArray(input["tailConsumers"]),
		"migrations":          cloudflareObjectArray(input["migrations"]),
		"placement":           input["placement"],
		"annotations":         input["annotations"],
		"assets":              input["assets"],
	}
	if compatibilityDate, ok := providers.CloudflareOptionalString(input["compatibilityDate"]); ok {
		fields["compatibility_date"] = compatibilityDate
	}
	if logpush, ok := input["logpush"].(bool); ok {
		fields["logpush"] = logpush
	}
	if keepAssets, ok := input["keepAssets"].(bool); ok {
		fields["keep_assets"] = keepAssets
	}

	return cloudflareCompact(fields)
}

func buildCloudflareWorkerScriptContent(input map[string]any, contentType string) (*providers.MultipartBody, error) {
	mainModuleName, ok := providers.CloudflareOptionalString(input["mainModuleName"])
	if !ok || mainModuleName == "" {
		mainModuleName = cloudflareDefaultModuleName
	}
	content, err := providers.ProviderInputString(input, "content")
	if err != nil {
		return nil, err
	}
	metadata, err := json.Marshal(map[string]any{"main_module": mainModuleName})
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Worker script metadata is not JSON serializable.")
	}

	return &providers.MultipartBody{Parts: []providers.MultipartPart{
		{Name: mainModuleName, FileName: mainModuleName, ContentType: contentType, Content: []byte(content)},
		{Name: "metadata", FileName: "metadata.json", ContentType: "application/json", Content: metadata},
	}}, nil
}

func buildCloudflareWorkerScriptSettingsBody(input map[string]any) map[string]any {
	fields := map[string]any{
		"bindings":            cloudflareObjectArray(input["bindings"]),
		"compatibility_flags": cloudflareStringArray(input["compatibilityFlags"]),
		"tags":                cloudflareStringArray(input["tags"]),
		"tail_consumers":      cloudflareObjectArray(input["tailConsumers"]),
		"observability":       input["observability"],
		"limits":              input["limits"],
		"migrations":          input["migrations"],
	}
	for field, name := range map[string]string{
		"compatibilityDate": "compatibility_date", "placementMode": "placement_mode", "usageModel": "usage_model",
	} {
		if text, ok := providers.CloudflareOptionalString(input[field]); ok {
			fields[name] = text
		}
	}
	if logpush, ok := input["logpush"].(bool); ok {
		fields["logpush"] = logpush
	}

	return cloudflareCompact(fields)
}

func cloudflareWorkerScriptSettings(value any) map[string]any {
	settings, ok := value.(map[string]any)
	if !ok {
		if value == nil {
			return map[string]any{}
		}
		return map[string]any{"raw": value}
	}
	fields := map[string]any{
		"bindings":           cloudflareObjectArray(settings["bindings"]),
		"compatibilityFlags": cloudflareStringArray(settings["compatibility_flags"]),
		"tags":               cloudflareStringArray(settings["tags"]),
		"tailConsumers":      cloudflareObjectArray(settings["tail_consumers"]),
		"observability":      settings["observability"],
		"limits":             settings["limits"],
		"migrations":         settings["migrations"],
	}
	for field, name := range map[string]string{
		"compatibilityDate": "compatibility_date", "placementMode": "placement_mode", "usageModel": "usage_model",
	} {
		if text, ok := providers.CloudflareOptionalString(settings[name]); ok {
			fields[field] = text
		}
	}
	if logpush, ok := settings["logpush"].(bool); ok {
		fields["logpush"] = logpush
	}

	return cloudflareCompact(fields)
}

// cloudflareTextResponse returns script content, unwrapping the metadata part
// of a multipart response when Cloudflare sends one.
func cloudflareTextResponse(raw []byte, contentType string) map[string]any {
	if !strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
		out := map[string]any{"content": string(raw), "contentType": nil}
		if contentType != "" {
			out["contentType"] = contentType
		}
		return out
	}
	_, mediaParams, err := mime.ParseMediaType(contentType)
	if err != nil {
		return map[string]any{"content": string(raw), "contentType": contentType}
	}
	reader := multipart.NewReader(bytes.NewReader(raw), mediaParams["boundary"])
	contents := map[string]map[string]any{}
	order := []string{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return map[string]any{"content": string(raw), "contentType": contentType}
		}
		data, _ := io.ReadAll(part)
		name := part.FormName()
		contents[name] = map[string]any{"content": string(data), "contentType": part.Header.Get("content-type")}
		order = append(order, name)
	}
	partName := ""
	if metadata, ok := contents["metadata"]; ok {
		var parsed map[string]any
		if json.Unmarshal([]byte(metadata["content"].(string)), &parsed) == nil {
			if module, ok := parsed["main_module"].(string); ok {
				partName = module
			}
			if partName == "" {
				if bodyPart, ok := parsed["body_part"].(string); ok {
					partName = bodyPart
				}
			}
		}
	}
	if partName == "" || contents[partName] == nil {
		for _, name := range order {
			if name != "metadata" && name != "settings" {
				partName = name
				break
			}
		}
	}
	if part, ok := contents[partName]; ok {
		contentType := part["contentType"].(string)
		if contentType == "" {
			contentType = "text/plain"
		}
		return map[string]any{"content": part["content"], "contentType": contentType}
	}

	return map[string]any{"content": string(raw), "contentType": contentType}
}

func (e *cloudflareWorkerExecutor) buildAndSecretActions(ctx context.Context, credential cloudflareWorkerCredential, req contract.ExecuteRequest) (any, bool, error) {
	accountID, err := resolveCloudflareWorkerAccountID(req.Input, credential)
	if err != nil {
		return nil, true, err
	}
	accountPath := "/accounts/" + url.PathEscape(accountID)
	switch req.ActionID {
	case "cloudflare_worker.list_worker_script_secrets":
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, accountPath+"/workers/scripts/"+url.PathEscape(scriptName)+"/secrets", nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		secrets, err := cloudflareWorkerSecretList(envelope["result"])
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"secrets": secrets, "resultInfo": providers.CloudflareResultInfo(envelope["result_info"])}, true, nil
	case "cloudflare_worker.get_worker_script_secret":
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		secretName, err := providers.ProviderInputString(req.Input, "secretName")
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, accountPath+"/workers/scripts/"+url.PathEscape(scriptName)+"/secrets/"+url.PathEscape(secretName), nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		secret, err := cloudflareWorkerSecret(envelope["result"])
		return map[string]any{"secret": secret}, true, err
	case "cloudflare_worker.put_worker_script_secret":
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		body := map[string]any{}
		if name, ok := providers.CloudflareOptionalString(req.Input["name"]); ok {
			body["name"] = name
		}
		if text, ok := req.Input["text"].(string); ok {
			body["text"] = text
		}
		secretType, ok := providers.CloudflareOptionalString(req.Input["type"])
		if !ok {
			secretType = "secret_text"
		}
		body["type"] = secretType
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodPut, accountPath+"/workers/scripts/"+url.PathEscape(scriptName)+"/secrets", nil, body, false)
		if err != nil {
			return nil, true, err
		}
		secret, err := cloudflareWorkerSecret(envelope["result"])
		return map[string]any{"secret": secret}, true, err
	case "cloudflare_worker.delete_worker_script_secret":
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		secretName, err := providers.ProviderInputString(req.Input, "secretName")
		if err != nil {
			return nil, true, err
		}
		if _, err := e.requestEnvelope(ctx, credential, http.MethodDelete, accountPath+"/workers/scripts/"+url.PathEscape(scriptName)+"/secrets/"+url.PathEscape(secretName), nil, nil, false); err != nil {
			return nil, true, err
		}
		return map[string]any{"name": secretName, "deleted": true}, true, nil
	case "cloudflare_worker.delete_worker_script":
		scriptName, err := providers.ProviderInputString(req.Input, "scriptName")
		if err != nil {
			return nil, true, err
		}
		path := accountPath + "/workers/scripts/" + url.PathEscape(scriptName)
		if force, ok := req.Input["force"].(bool); ok {
			path += "?force=" + strconv.FormatBool(force)
		}
		if _, err := e.requestText(ctx, credential, http.MethodDelete, path); err != nil {
			return nil, true, err
		}
		return map[string]any{"scriptName": scriptName, "deleted": true}, true, nil
	case "cloudflare_worker.list_build_triggers":
		scriptTag, err := providers.ProviderInputString(req.Input, "scriptTag")
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, accountPath+"/builds/workers/"+url.PathEscape(scriptTag)+"/triggers", nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		triggers, err := cloudflareBuildTriggerList(envelope["result"])
		return map[string]any{"triggers": triggers}, true, err
	case "cloudflare_worker.create_manual_build":
		triggerUUID, err := providers.ProviderInputString(req.Input, "triggerUuid")
		if err != nil {
			return nil, true, err
		}
		branch, hasBranch := providers.CloudflareOptionalString(req.Input["branch"])
		commitHash, hasCommit := providers.CloudflareOptionalString(req.Input["commitHash"])
		if !hasBranch && !hasCommit {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "branch or commitHash is required")
		}
		body := map[string]any{}
		if hasBranch {
			body["branch"] = branch
		}
		if hasCommit {
			body["commit_hash"] = commitHash
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodPost, accountPath+"/builds/triggers/"+url.PathEscape(triggerUUID)+"/builds", nil, body, false)
		if err != nil {
			return nil, true, err
		}
		build, err := providers.CloudflareObject(envelope["result"], "cloudflare worker build creation")
		if err != nil {
			return nil, true, err
		}
		buildUUID, err := cloudflareRequiredString(build, "build_uuid")
		if err != nil {
			return nil, true, err
		}
		out := map[string]any{"buildUuid": buildUUID}
		if createdOn, ok := providers.CloudflareOptionalString(build["created_on"]); ok {
			out["createdOn"] = createdOn
		}
		return out, true, nil
	case "cloudflare_worker.list_builds":
		scriptTag, err := providers.ProviderInputString(req.Input, "scriptTag")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		cloudflarePagination(query, req.Input)
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, accountPath+"/builds/workers/"+url.PathEscape(scriptTag)+"/builds", query, nil, false)
		if err != nil {
			return nil, true, err
		}
		builds, err := cloudflareBuildList(envelope["result"])
		if err != nil {
			return nil, true, err
		}
		return cloudflareCompact(map[string]any{"builds": builds, "resultInfo": providers.CloudflareResultInfo(envelope["result_info"])}), true, nil
	case "cloudflare_worker.get_build":
		buildUUID, err := providers.ProviderInputString(req.Input, "buildUuid")
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, accountPath+"/builds/builds/"+url.PathEscape(buildUUID), nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		build, err := cloudflareBuild(envelope["result"])
		return map[string]any{"build": build}, true, err
	case "cloudflare_worker.get_build_logs":
		buildUUID, err := providers.ProviderInputString(req.Input, "buildUuid")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		if cursor, ok := providers.CloudflareOptionalString(req.Input["cursor"]); ok {
			query.Set("cursor", cursor)
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodGet, accountPath+"/builds/builds/"+url.PathEscape(buildUUID)+"/logs", query, nil, false)
		if err != nil {
			return nil, true, err
		}
		logs, err := providers.CloudflareObject(envelope["result"], "cloudflare worker build logs")
		if err != nil {
			return nil, true, err
		}
		lines, err := cloudflareBuildLogLines(logs["lines"])
		if err != nil {
			return nil, true, err
		}
		out := map[string]any{"lines": lines}
		if cursor, ok := providers.CloudflareOptionalString(logs["cursor"]); ok {
			out["cursor"] = cursor
		}
		if truncated, ok := logs["truncated"].(bool); ok {
			out["truncated"] = truncated
		}
		return out, true, nil
	case "cloudflare_worker.cancel_build":
		buildUUID, err := providers.ProviderInputString(req.Input, "buildUuid")
		if err != nil {
			return nil, true, err
		}
		envelope, err := e.requestEnvelope(ctx, credential, http.MethodPut, accountPath+"/builds/builds/"+url.PathEscape(buildUUID)+"/cancel", nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		build, err := providers.CloudflareObject(envelope["result"], "cloudflare cancelled worker build")
		if err != nil {
			return nil, true, err
		}
		out := map[string]any{}
		if id, ok := providers.CloudflareOptionalString(build["build_uuid"]); ok {
			out["buildUuid"] = id
		} else {
			out["buildUuid"] = buildUUID
		}
		if outcome, ok := providers.CloudflareOptionalString(build["build_outcome"]); ok {
			out["buildOutcome"] = outcome
		}
		if raw, ok := build["stopped_on"]; ok {
			if raw == nil {
				out["stoppedOn"] = nil
			} else if text, ok := raw.(string); ok {
				out["stoppedOn"] = text
			}
		}
		return out, true, nil
	}

	return nil, false, nil
}

func cloudflareWorkerSecretList(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker secret list response")
	}
	secrets := make([]any, 0, len(array))
	for _, item := range array {
		secret, err := cloudflareWorkerSecret(item)
		if err != nil {
			return nil, err
		}
		secrets = append(secrets, secret)
	}

	return secrets, nil
}

func cloudflareWorkerSecret(value any) (map[string]any, error) {
	secret, err := providers.CloudflareObject(value, "cloudflare worker secret")
	if err != nil {
		return nil, err
	}
	name, err := cloudflareRequiredString(secret, "name")
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"name": name}
	for field, name := range map[string]string{
		"type": "type", "text": "text", "algorithm": "algorithm", "format": "format",
		"publicKey": "public_key", "iv": "iv",
	} {
		if text, ok := providers.CloudflareOptionalString(secret[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields), nil
}

func cloudflareBuildTriggerList(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare build trigger list response")
	}
	triggers := make([]any, 0, len(array))
	for _, item := range array {
		trigger, err := cloudflareBuildTrigger(item)
		if err != nil {
			return nil, err
		}
		triggers = append(triggers, trigger)
	}

	return triggers, nil
}

func cloudflareBuildTrigger(value any) (map[string]any, error) {
	trigger, err := providers.CloudflareObject(value, "cloudflare worker build trigger")
	if err != nil {
		return nil, err
	}
	triggerUUID, err := cloudflareRequiredString(trigger, "trigger_uuid")
	if err != nil {
		return nil, err
	}
	fields := map[string]any{
		"triggerUuid":    triggerUUID,
		"branchIncludes": cloudflareStringArray(trigger["branch_includes"]),
		"branchExcludes": cloudflareStringArray(trigger["branch_excludes"]),
		"pathIncludes":   cloudflareStringArray(trigger["path_includes"]),
		"pathExcludes":   cloudflareStringArray(trigger["path_excludes"]),
		"repoConnection": cloudflareBuildRepoConnection(trigger["repo_connection"]),
	}
	for field, name := range map[string]string{
		"triggerName": "trigger_name", "externalScriptId": "external_script_id", "buildCommand": "build_command",
		"deployCommand": "deploy_command", "rootDirectory": "root_directory", "buildTokenUuid": "build_token_uuid",
		"buildTokenName": "build_token_name", "createdOn": "created_on", "modifiedOn": "modified_on",
	} {
		if text, ok := providers.CloudflareOptionalString(trigger[name]); ok {
			fields[field] = text
		}
	}
	if cached, ok := trigger["build_caching_enabled"].(bool); ok {
		fields["buildCachingEnabled"] = cached
	}

	return cloudflareCompact(fields), nil
}

func cloudflareBuildRepoConnection(value any) any {
	connection, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	fields := map[string]any{}
	for field, name := range map[string]string{
		"providerAccountId": "provider_account_id", "providerAccountName": "provider_account_name",
		"providerType": "provider_type", "repoConnectionUuid": "repo_connection_uuid",
		"repoId": "repo_id", "repoName": "repo_name", "createdOn": "created_on", "modifiedOn": "modified_on",
	} {
		if text, ok := providers.CloudflareOptionalString(connection[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields)
}

func cloudflareBuildList(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker build list response")
	}
	builds := make([]any, 0, len(array))
	for _, item := range array {
		build, err := cloudflareBuild(item)
		if err != nil {
			return nil, err
		}
		builds = append(builds, build)
	}

	return builds, nil
}

func cloudflareBuild(value any) (map[string]any, error) {
	build, err := providers.CloudflareObject(value, "cloudflare worker build")
	if err != nil {
		return nil, err
	}
	buildUUID, err := cloudflareRequiredString(build, "build_uuid")
	if err != nil {
		return nil, err
	}
	status, _ := providers.CloudflareOptionalString(build["status"])
	outcome, _ := providers.CloudflareOptionalString(build["build_outcome"])
	fields := map[string]any{
		"buildUuid":       buildUUID,
		"state":           cloudflareBuildState(status, outcome),
		"triggerMetadata": cloudflareBuildTriggerMetadata(build["build_trigger_metadata"]),
		"trigger":         cloudflareBuildTriggerOptional(build["trigger"]),
		"pullRequest":     cloudflareBuildPullRequest(build["pull_request"]),
	}
	if status != "" {
		fields["status"] = status
	}
	if outcome != "" {
		fields["buildOutcome"] = outcome
	}
	for field, name := range map[string]string{
		"createdOn": "created_on", "modifiedOn": "modified_on",
	} {
		if text, ok := providers.CloudflareOptionalString(build[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields), nil
}

func cloudflareBuildTriggerOptional(value any) any {
	if value == nil {
		return nil
	}
	trigger, err := cloudflareBuildTrigger(value)
	if err != nil {
		return nil
	}

	return trigger
}

func cloudflareBuildState(status, outcome string) string {
	switch status {
	case "queued", "initializing", "running":
		return status
	case "stopped":
		if outcome == "success" || outcome == "skipped" {
			return "succeeded"
		}
		if outcome == "fail" || outcome == "cancelled" || outcome == "terminated" {
			return "failed"
		}
	}

	return "stopped"
}

func cloudflareBuildTriggerMetadata(value any) any {
	metadata, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	fields := map[string]any{"environmentVariables": metadata["environment_variables"]}
	for field, name := range map[string]string{
		"author": "author", "branch": "branch", "buildCommand": "build_command", "deployCommand": "deploy_command",
		"buildTokenName": "build_token_name", "buildTokenUuid": "build_token_uuid",
		"buildTriggerSource": "build_trigger_source", "commitHash": "commit_hash",
		"commitMessage": "commit_message", "providerAccountName": "provider_account_name",
		"providerType": "provider_type", "repoName": "repo_name", "rootDirectory": "root_directory",
	} {
		if text, ok := providers.CloudflareOptionalString(metadata[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields)
}

func cloudflareBuildPullRequest(value any) any {
	pullRequest, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	fields := map[string]any{}
	for field, name := range map[string]string{"createdOn": "created_on", "pullRequestUrl": "pull_request_url"} {
		if text, ok := providers.CloudflareOptionalString(pullRequest[name]); ok {
			fields[field] = text
		}
	}

	return cloudflareCompact(fields)
}

func cloudflareBuildLogLines(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker build logs response")
	}
	lines := make([]any, 0, len(array))
	for _, line := range array {
		pair, ok := line.([]any)
		if !ok || len(pair) < 2 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker build log line")
		}
		timestamp, ok := pair[0].(float64)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker build log line")
		}
		message, ok := pair[1].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed cloudflare worker build log line")
		}
		lines = append(lines, map[string]any{"timestamp": timestamp, "message": message})
	}

	return lines, nil
}

// cloudflareWorkerProxy forwards caller requests to the Cloudflare API with the
// stored API token, reusing the bounded generic proxy.
type cloudflareWorkerProxy struct {
	executor *cloudflareWorkerExecutor
}

func NewCloudflareWorkerProxy() *cloudflareWorkerProxy {
	return &cloudflareWorkerProxy{executor: NewCloudflareWorkerExecutor()}
}

func (p *cloudflareWorkerProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readCloudflareWorkerCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{"authorization": "Bearer " + credential.APIKey, "accept": "application/json"}
		},
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cloudflare Worker Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return forward.Proxy(ctx, req)
}
