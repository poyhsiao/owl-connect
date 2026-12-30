package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type odooCredential struct {
	BaseURL  string `json:"baseUrl"`
	Database string `json:"database"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type odooSession struct {
	credential odooCredential
	endpoint   string
	uid        int
}

// odooExecutor implements the Odoo JSON-RPC model actions and the session
// identity query.
type odooExecutor struct {
	client *http.Client
}

func NewOdooExecutor() *odooExecutor {
	return &odooExecutor{client: http.DefaultClient}
}

func (e *odooExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	session, err := e.authenticate(ctx, req.Credentials, false)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "odoo.search":
		model, domain, err := odooModelAndDomain(req.Input)
		if err != nil {
			return nil, err
		}
		kwargs, err := odooPagination(req.Input)
		if err != nil {
			return nil, err
		}
		if _, ok := kwargs["limit"]; !ok {
			kwargs["limit"] = 100
		}
		ids, err := e.execute(ctx, session, model, "search", []any{domain}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ids": ids}, nil
	case "odoo.read":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		ids, err := odooIDs(req.Input)
		if err != nil {
			return nil, err
		}
		kwargs := map[string]any{}
		odooCopyOptional(kwargs, req.Input, map[string]string{"fields": "fields", "context": "context"})
		records, err := e.execute(ctx, session, model, "read", []any{ids}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"records": records}, nil
	case "odoo.search_read":
		model, domain, err := odooModelAndDomain(req.Input)
		if err != nil {
			return nil, err
		}
		kwargs, err := odooPagination(req.Input)
		if err != nil {
			return nil, err
		}
		if _, ok := kwargs["limit"]; !ok {
			kwargs["limit"] = 100
		}
		odooCopyOptional(kwargs, req.Input, map[string]string{"fields": "fields"})
		records, err := e.execute(ctx, session, model, "search_read", []any{domain}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"records": records}, nil
	case "odoo.search_count":
		model, domain, err := odooModelAndDomain(req.Input)
		if err != nil {
			return nil, err
		}
		kwargs := map[string]any{}
		odooCopyOptional(kwargs, req.Input, map[string]string{"context": "context"})
		count, err := e.execute(ctx, session, model, "search_count", []any{domain}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"count": count}, nil
	case "odoo.fields_get":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		kwargs := map[string]any{}
		odooCopyOptional(kwargs, req.Input, map[string]string{"fields": "allfields", "attributes": "attributes", "context": "context"})
		fields, err := e.execute(ctx, session, model, "fields_get", []any{}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"fields": fields}, nil
	case "odoo.create":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		values, ok := req.Input["values"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "values must be a JSON object.")
		}
		kwargs := map[string]any{}
		odooCopyOptional(kwargs, req.Input, map[string]string{"context": "context"})
		id, err := e.execute(ctx, session, model, "create", []any{values}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": id}, nil
	case "odoo.write":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		ids, err := odooIDs(req.Input)
		if err != nil {
			return nil, err
		}
		values, ok := req.Input["values"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "values must be a JSON object.")
		}
		kwargs := map[string]any{}
		odooCopyOptional(kwargs, req.Input, map[string]string{"context": "context"})
		success, err := e.execute(ctx, session, model, "write", []any{ids, values}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"success": success}, nil
	case "odoo.unlink":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		ids, err := odooIDs(req.Input)
		if err != nil {
			return nil, err
		}
		kwargs := map[string]any{}
		odooCopyOptional(kwargs, req.Input, map[string]string{"context": "context"})
		success, err := e.execute(ctx, session, model, "unlink", []any{ids}, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"success": success}, nil
	case "odoo.execute_kw":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		method, err := providers.ProviderInputString(req.Input, "method")
		if err != nil {
			return nil, err
		}
		args, _ := req.Input["args"].([]any)
		if args == nil {
			args = []any{}
		}
		kwargs, _ := req.Input["kwargs"].(map[string]any)
		if kwargs == nil {
			kwargs = map[string]any{}
		}
		result, err := e.execute(ctx, session, model, method, args, kwargs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": result}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity opens a session and reports endpoint:database:uid.
func (e *odooExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	session, err := e.authenticate(ctx, credential, true)
	if err != nil {
		return "", err
	}

	return session.endpoint + ":" + session.credential.Database + ":" + strconv.Itoa(session.uid), nil
}

func (e *odooExecutor) authenticate(ctx context.Context, credentials string, validate bool) (*odooSession, error) {
	credential, err := e.readCredential(ctx, credentials)
	if err != nil {
		return nil, err
	}
	endpoint := credential.BaseURL + "/jsonrpc"
	raw, status, err := e.rpc(ctx, endpoint, "common", "authenticate", []any{
		credential.Database, credential.Username, credential.Password, map[string]any{},
	})
	if err != nil {
		return nil, err
	}
	result, err := e.rpcResult(raw, status, validate)
	if err != nil {
		return nil, err
	}
	if result == false {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Odoo authentication failed. Check the database, username, and password or API key.")
	}
	uid, ok := result.(float64)
	if !ok || uid <= 0 || uid != float64(int(uid)) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Odoo authentication returned an invalid user ID.")
	}

	return &odooSession{credential: credential, endpoint: endpoint, uid: int(uid)}, nil
}

func (e *odooExecutor) execute(ctx context.Context, session *odooSession, model, method string, args []any, kwargs map[string]any) (any, error) {
	raw, status, err := e.rpc(ctx, session.endpoint, "object", "execute_kw", []any{
		session.credential.Database,
		session.uid,
		session.credential.Password,
		model,
		method,
		args,
		kwargs,
	})
	if err != nil {
		return nil, err
	}

	return e.rpcResult(raw, status, false)
}

func (e *odooExecutor) rpc(ctx context.Context, endpoint, service, method string, args []any) ([]byte, int, error) {
	return providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    endpoint,
		Body: map[string]any{
			"jsonrpc": "2.0",
			"method":  "call",
			"params":  map[string]any{"service": service, "method": method, "args": args},
			"id":      1,
		},
	})
}

// rpcResult unwraps a JSON-RPC envelope, mapping Odoo exception names onto
// runtime errors the same way the upstream executor does.
func (e *odooExecutor) rpcResult(raw []byte, status int, validate bool) (any, error) {
	if status < 200 || status >= 300 {
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Odoo request failed with HTTP %d.", status)
		}
		return nil, providers.ProviderStatusError(status, fmt.Sprintf("Odoo request failed with HTTP %d.", status))
	}
	payload, err := providers.ProviderJSONObject(raw, "Odoo response")
	if err != nil {
		return nil, err
	}
	if payload["jsonrpc"] != "2.0" || payload["id"] != float64(1) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Odoo returned an invalid JSON-RPC envelope.")
	}
	if rawError, ok := payload["error"]; ok {
		errorRecord, _ := rawError.(map[string]any)
		data, _ := errorRecord["data"].(map[string]any)
		name, _ := data["name"].(string)
		message, _ := data["message"].(string)
		if message == "" {
			message, _ = errorRecord["message"].(string)
		}
		if message == "" {
			message = "Odoo RPC request failed."
		}
		switch name {
		case "odoo.exceptions.AccessDenied":
			if validate {
				return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			return nil, providers.ProviderStatusError(http.StatusUnauthorized, message)
		case "odoo.exceptions.AccessError":
			return nil, providers.ProviderStatusError(http.StatusForbidden, message)
		case "odoo.exceptions.UserError", "odoo.exceptions.ValidationError", "odoo.exceptions.MissingError":
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
		}
	}
	result, ok := payload["result"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Odoo response is missing the RPC result.")
	}

	return result, nil
}

func (e *odooExecutor) readCredential(ctx context.Context, credentials string) (odooCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return odooCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection credential is required.")
	}
	var credential odooCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return odooCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(ctx, credential.BaseURL)
	if err != nil {
		return odooCredential{}, err
	}
	credential.BaseURL = baseURL
	credential.Database = strings.TrimSpace(credential.Database)
	credential.Username = strings.TrimSpace(credential.Username)
	if credential.Database == "" || credential.Username == "" || credential.Password == "" {
		return odooCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection credential needs database, username, and password.")
	}

	return credential, nil
}

// normalizeBaseURL validates the instance URL and strips trailing slashes. The
// /jsonrpc path is appended per request.
func (e *odooExecutor) normalizeBaseURL(ctx context.Context, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection baseUrl must be an absolute URL.")
	}
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	if parsed.Scheme != "https" && !allowPrivate {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection baseUrl must use HTTPS.")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection baseUrl must use HTTP or HTTPS.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection baseUrl must not contain credentials, a query, or a fragment.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Odoo Connection baseUrl must not target a private address.")
		}
	}

	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func odooModelAndDomain(input map[string]any) (string, []any, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return "", nil, err
	}
	domain, ok := input["domain"].([]any)
	if !ok {
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "domain must be a JSON array.")
	}

	return model, domain, nil
}

func odooIDs(input map[string]any) ([]any, error) {
	ids, ok := input["ids"].([]any)
	if !ok || len(ids) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids must be a non-empty array.")
	}
	for _, id := range ids {
		number, ok := id.(float64)
		if !ok || number < 1 || number != float64(int(number)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids must contain positive integers.")
		}
	}

	return ids, nil
}

func odooPagination(input map[string]any) (map[string]any, error) {
	kwargs := map[string]any{}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		}
		kwargs["limit"] = limit
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		if offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		}
		kwargs["offset"] = offset
	}
	odooCopyOptional(kwargs, input, map[string]string{"order": "order", "context": "context"})

	return kwargs, nil
}

func odooCopyOptional(target map[string]any, input map[string]any, fields map[string]string) {
	for field, name := range fields {
		if value, ok := input[field]; ok && value != nil {
			target[name] = value
		}
	}
}
