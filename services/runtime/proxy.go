package runtime

import (
	"context"
	"net/http"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/runs"
)

// FileTransit moves execution files between workspace storage and transit.
// files.Service satisfies it; runtime owns the interface so it never
// imports the concrete service.
type FileTransit interface {
	Download(ctx context.Context, token *models.RuntimeToken, fileID int64) (*models.FileRecord, []byte, error)
	UploadTransit(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
}

// ProxyInput is one POST /v1/proxy/{service} call.
type ProxyInput struct {
	Service        string
	ConnectionName string
	ConnectionID   string
	Endpoint       string
	Method         string
	Query          map[string][]string
	Headers        map[string][]string
	Body           []byte
	ContentType    string
	// FileID is an optional workspace file used as execution input. The
	// proxy copies it into transit storage and hands it to the executor.
	FileID int64
	Caller models.RunCaller
}

// ProxyResult is the upstream reply forwarded to the caller.
type ProxyResult struct {
	Status            int
	ContentType       string
	Body              []byte
	RemoteExecutionID string
}

// ExecuteProxy runs one provider proxy call for a workspace under a runtime
// token: policy check, connection resolution, bounded executor call, and Run
// audit with kind=proxy.
func (rt *Runtime) ExecuteProxy(ctx context.Context, token *models.RuntimeToken, in ProxyInput) (ProxyResult, error) {
	started := time.Now()
	result, outcome, runErr := rt.dispatchProxy(ctx, token, in)
	outcome.WorkspaceID = token.WorkspaceID
	if token.ID > 0 {
		outcome.RuntimeTokenID = &token.ID
	}
	outcome.Caller = in.Caller
	outcome.Err = runErr
	applyErrorMetadata(&outcome, runErr)
	outcome.DurationMs = int(time.Since(started).Milliseconds())
	rt.recordAudit(ctx, outcome)
	if runErr != nil {
		return ProxyResult{}, runErr
	}

	return result, nil
}

func (rt *Runtime) dispatchProxy(ctx context.Context, token *models.RuntimeToken, in ProxyInput) (ProxyResult, runs.Outcome, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	out := runs.Outcome{
		Provider: in.Service,
		Kind:     models.RunKindProxy,
		Action:   "proxy",
		Input:    map[string]any{"method": strings.ToUpper(in.Method), "endpoint": endpointPath(in.Endpoint)},
	}

	provider, ok := rt.Catalog.Provider(in.Service)
	if !ok {
		return ProxyResult{}, out, contract.Errorf(contract.ErrServiceNotFound, "Provider %s does not exist.", in.Service)
	}
	out.Provider = provider.Service

	scope, err := ScopeFor(ctx, token)
	if err != nil {
		return ProxyResult{}, out, err
	}
	if err := scope.CheckProxy(provider.Service); err != nil {
		decision := scope.DecideProxy(provider.Service)
		out.Policy = &decision
		return ProxyResult{}, out, err
	}

	target, err := rt.resolveTarget(ctx, token, scope, provider.Service, in.ConnectionName, in.ConnectionID)
	if err != nil {
		return ProxyResult{}, out, err
	}
	conn := target.connection
	out.Connection = target.auditConnection()
	if target.kind == targetMarketplace {
		return ProxyResult{}, out, contract.RemoteError("proxy_not_supported", "Marketplace connections do not support proxy execution.", http.StatusNotImplemented, "unsupported", "", "")
	}

	method := strings.ToUpper(strings.TrimSpace(in.Method))
	switch method {
	case http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodPatch, http.MethodPost, http.MethodPut:
	default:
		return ProxyResult{}, out, contract.Errorf(contract.ErrInvalidInput, "method must be one of DELETE, GET, HEAD, PATCH, POST or PUT.")
	}
	if target.kind == targetSaas && method == http.MethodHead {
		return ProxyResult{}, out, contract.RemoteError("invalid_input", "SaaS proxy supports only GET/POST/PUT/PATCH/DELETE.", http.StatusBadRequest, "invalid_input", "", "")
	}
	if (method == http.MethodGet || method == http.MethodHead) && len(in.Body) > 0 {
		return ProxyResult{}, out, contract.Errorf(contract.ErrInvalidInput, "GET and HEAD proxy requests must not include a body.")
	}
	if _, err := contract.NormalizeProxyEndpoint(in.Endpoint); err != nil {
		return ProxyResult{}, out, err
	}
	switch target.kind {
	case targetSaas:
		if in.FileID > 0 {
			return ProxyResult{}, out, contract.RemoteError("invalid_input", "SaaS proxy does not support file inputs.", http.StatusBadRequest, "invalid_input", "", "")
		}
		if rt.SaaS == nil {
			return ProxyResult{}, out, contract.RemoteError("oauth_source_unavailable", "SaaS execution is unavailable.", http.StatusServiceUnavailable, "unavailable", "", "")
		}
		query, err := singleValueMap(in.Query)
		if err != nil {
			return ProxyResult{}, out, err
		}
		headers, err := singleValueMap(in.Headers)
		if err != nil {
			return ProxyResult{}, out, err
		}
		remote, err := rt.SaaS.ExecuteProxy(ctx, conn, provider.Service, in.Endpoint, method, query, headers, in.Body, in.ContentType)
		if err != nil {
			return ProxyResult{}, out, err
		}
		if int64(len(remote.Body)) > contract.DefaultProxyMaxResponseBytes {
			return ProxyResult{}, out, contract.Errorf(contract.ErrProxyResponseTooLarge, "Provider response exceeded the %d byte limit.", contract.DefaultProxyMaxResponseBytes)
		}
		out.Output = map[string]any{"status": remote.Status, "bytes": len(remote.Body)}
		out.Status = remote.Status
		out.RemoteExecutionID = remote.RemoteExecutionID

		return ProxyResult{Status: remote.Status, ContentType: remote.ContentType, Body: remote.Body, RemoteExecutionID: remote.RemoteExecutionID}, out, nil
	}
	if provider.Proxy == nil {
		return ProxyResult{}, out, contract.Errorf(contract.ErrProxyNotSupported, "Proxy execution is not supported for %s.", provider.Service)
	}

	var file *contract.ProxyFile
	if in.FileID > 0 {
		record, body, err := rt.Files.Download(ctx, token, in.FileID)
		if err != nil {
			return ProxyResult{}, out, err
		}
		mimeType := "application/octet-stream"
		if record.Mime != nil && *record.Mime != "" {
			mimeType = *record.Mime
		}
		transit, err := rt.Files.UploadTransit(ctx, token, record.Filename, body, mimeType)
		if err != nil {
			return ProxyResult{}, out, err
		}
		file = &contract.ProxyFile{ID: transit.ID, Name: transit.Filename, MimeType: mimeType, Body: body}
	}

	contentType := in.ContentType
	if contentType == "" && len(in.Body) > 0 {
		contentType = "application/json"
	}
	credentials := conn.CredentialJSON()
	if rt.Credentials != nil {
		resolved, resolvedCredentials, err := rt.Credentials.ResolveCredential(ctx, conn, provider)
		if err != nil {
			return ProxyResult{}, out, err
		}
		conn = resolved
		credentials = resolvedCredentials
		if !target.virtual {
			out.Connection = conn
		}
	}

	resp, err := provider.Proxy.Proxy(ctx, contract.ProxyRequest{
		Service:     provider.Service,
		Method:      method,
		Path:        in.Endpoint,
		Query:       in.Query,
		Headers:     in.Headers,
		Body:        in.Body,
		ContentType: contentType,
		Credentials: credentials,
		File:        file,
	})
	if err != nil {
		return ProxyResult{}, out, err
	}
	if resp == nil {
		return ProxyResult{}, out, contract.Errorf(contract.ErrProviderRequest, "Provider returned no response.")
	}
	if int64(len(resp.Body)) > contract.DefaultProxyMaxResponseBytes {
		return ProxyResult{}, out, contract.Errorf(contract.ErrProxyResponseTooLarge, "Provider response exceeded the %d byte limit.", contract.DefaultProxyMaxResponseBytes)
	}

	out.Output = map[string]any{"status": resp.Status, "bytes": len(resp.Body)}
	out.Status = resp.Status

	return ProxyResult{Status: resp.Status, ContentType: resp.ContentType, Body: resp.Body}, out, nil
}

func singleValueMap(values map[string][]string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(values))
	for key, list := range values {
		if len(list) == 0 {
			continue
		}
		if len(list) > 1 {
			return nil, contract.RemoteError("invalid_input", "SaaS proxy supports only single string query values and headers.", http.StatusBadRequest, "invalid_input", "", "")
		}
		out[key] = list[0]
	}

	return out, nil
}

// endpointPath drops the query and fragment so the Run summary never stores
// caller-supplied secrets that may ride in a query string.
func endpointPath(endpoint string) string {
	if i := strings.IndexAny(endpoint, "?#"); i >= 0 {
		return endpoint[:i]
	}

	return endpoint
}
