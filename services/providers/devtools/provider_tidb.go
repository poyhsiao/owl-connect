package devtools

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var tidbDefaultBases = map[string]string{
	"iam":               "https://iam.tidbapi.com/v1beta1",
	"starter_essential": "https://serverless.tidbapi.com/v1beta1",
	"dedicated":         "https://dedicated.tidbapi.com/v1beta1",
}

type tidbCredential struct {
	PublicKey  string `json:"publicKey"`
	PrivateKey string `json:"privateKey"`
}

type tidbAction struct {
	Family string
	Path   string
	Fields []string
	Multi  []string
	// Required lists request input fields needed to build Path.
	Required []string
	ListKey  string
	Wrap     string
}

var tidbActions = map[string]tidbAction{
	"tidb.list_api_keys":        {Family: "iam", Path: "/apikeys", Fields: []string{"projectId", "pageSize", "pageToken"}, ListKey: "apiKeys", Wrap: "apiKeys"},
	"tidb.get_api_key":          {Family: "iam", Path: "/apikeys/{accessKey}", Required: []string{"accessKey"}},
	"tidb.list_audit_logs":      {Family: "iam", Path: "/auditLogs", Fields: []string{"pageSize", "pageToken", "startTime", "endTime", "auditEventTypes", "keyword"}, ListKey: "auditLogs"},
	"tidb.list_clusters":        {Path: "/clusters", Fields: []string{"projectId", "filter", "pageSize", "pageToken", "skip"}, Multi: []string{"clusterIds", "regionIds", "clusterStates"}, ListKey: "clusters"},
	"tidb.get_cluster":          {Path: "/clusters/{clusterId}", Required: []string{"clusterId"}, Fields: []string{"view"}},
	"tidb.list_regions":         {Path: "/regions", Fields: []string{"cloudProvider", "projectId", "pageSize", "pageToken", "skip"}, ListKey: "regions"},
	"tidb.show_node_quota":      {Family: "dedicated", Path: "/clusters:showNodeQuota", ListKey: "componentQuotas", Wrap: "componentQuotas"},
	"tidb.show_cloud_providers": {Family: "dedicated", Path: "/regions:showCloudProviders", Fields: []string{"projectId"}, ListKey: "cloudProviders", Wrap: "cloudProviders"},
	"tidb.get_region":           {Family: "dedicated", Path: "/regions/{regionId}", Required: []string{"regionId"}, Fields: []string{"projectId"}},
	"tidb.list_node_specs":      {Family: "dedicated", Path: "/regions/{regionId}/nodeSpecs", Required: []string{"regionId"}, Fields: []string{"componentType", "projectId", "clusterId", "pageSize", "pageToken", "skip"}, ListKey: "nodeSpecs"},
	"tidb.get_node_spec":        {Family: "dedicated", Path: "/regions/{regionId}/componentTypes/{componentType}/nodeSpecs/{nodeSpecKey}", Required: []string{"regionId", "componentType", "nodeSpecKey"}, Fields: []string{"projectId", "clusterId"}},
	"tidb.list_imports":         {Path: "/clusters/{clusterId}/imports", Required: []string{"clusterId"}, Fields: []string{"status", "pageSize", "pageToken", "skip", "startTime", "endTime", "orderBy"}, ListKey: "imports"},
	"tidb.get_import":           {Path: "/clusters/{clusterId}/imports/{importId}", Required: []string{"clusterId", "importId"}},
	"tidb.list_exports":         {Family: "starter_essential", Path: "/clusters/{clusterId}/exports", Required: []string{"clusterId"}, Fields: []string{"status", "pageSize", "pageToken", "skip", "startTime", "endTime", "orderBy"}, ListKey: "exports"},
	"tidb.get_export":           {Family: "starter_essential", Path: "/clusters/{clusterId}/exports/{exportId}", Required: []string{"clusterId", "exportId"}},
	"tidb.list_branches":        {Family: "starter_essential", Path: "/clusters/{clusterId}/branches", Required: []string{"clusterId"}, Fields: []string{"pageSize", "pageToken"}, ListKey: "branches"},
	"tidb.get_branch":           {Family: "starter_essential", Path: "/clusters/{clusterId}/branches/{branchId}", Required: []string{"clusterId", "branchId"}, Fields: []string{"view"}},
}

type tidbExecutor struct {
	client *http.Client
	bases  map[string]string
}

func NewTiDBExecutor() *tidbExecutor {
	return &tidbExecutor{client: http.DefaultClient, bases: tidbDefaultBases}
}

func (e *tidbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := tidbActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential tidbCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The TiDB Cloud Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The TiDB Cloud Connection credential must be a JSON object.")
	}
	credential.PublicKey = strings.TrimSpace(credential.PublicKey)
	credential.PrivateKey = strings.TrimSpace(credential.PrivateKey)
	if credential.PublicKey == "" || credential.PrivateKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "publicKey and privateKey are required.")
	}

	family := action.Family
	if family == "" {
		if req.Input["apiFamily"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "apiFamily is required.")
		}
		family = providers.ProviderStringValue(req.Input["apiFamily"])
		if family != "starter_essential" && family != "dedicated" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "apiFamily must be starter_essential or dedicated.")
		}
	}
	path := action.Path
	for _, field := range action.Required {
		value, err := providers.ProviderInputString(req.Input, field)
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
		path = strings.ReplaceAll(path, "{"+field+"}", url.PathEscape(value))
	}
	query := url.Values{}
	for _, field := range action.Fields {
		if (field == "projectId" && family == "iam") || (field == "filter" && family != "starter_essential") || (field == "view" && family != "starter_essential") {
			continue
		}
		if value, ok := req.Input[field]; ok && value != nil {
			query.Set(field, providers.ProviderStringValue(value))
		}
	}
	for _, field := range action.Multi {
		if items, ok := req.Input[field].([]any); ok {
			for _, item := range items {
				query.Add(field, providers.ProviderStringValue(item))
			}
		}
	}

	base := tidbDefaultBases[family]
	if e.bases != nil && e.bases[family] != "" {
		base = e.bases[family]
	}
	endpoint := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := e.request(ctx, client, http.MethodGet, endpoint, credential)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.PrivateKey)
	}
	var payload map[string]any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "TiDB Cloud returned an invalid JSON response."), credential.PrivateKey)
		}
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = fmt.Sprintf("TiDB Cloud request failed with status %d", status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), credential.PrivateKey)
	}
	if action.Wrap != "" {
		list := payload[action.ListKey]
		if list == nil {
			list = []any{}
		}
		wrapped := map[string]any{action.Wrap: list}
		if token := payload["nextPageToken"]; token != nil {
			wrapped["nextPageToken"] = token
		}
		if total := payload["totalSize"]; total != nil {
			wrapped["totalSize"] = total
		}
		return wrapped, nil
	}
	if action.ListKey != "" {
		out := map[string]any{action.ListKey: payload[action.ListKey]}
		if out[action.ListKey] == nil {
			out[action.ListKey] = []any{}
		}
		out["nextPageToken"] = providers.ProviderNullableString(payload["nextPageToken"])
		if total, present, err := providers.ProviderOptionalInt(payload, "totalSize"); err == nil && present {
			out["totalSize"] = total
		} else {
			out["totalSize"] = nil
		}
		return out, nil
	}

	return payload, nil
}

func (e *tidbExecutor) request(ctx context.Context, client *http.Client, method, endpoint string, credential tidbCredential) ([]byte, int, error) {
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: endpoint, ResponseHeader: &header,
	})
	if err != nil {
		return nil, status, err
	}
	if status != http.StatusUnauthorized {
		return raw, status, nil
	}
	challenge := tidbParseDigestChallenge(header.Get("www-authenticate"))
	if challenge == nil {
		return raw, status, nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, status, err
	}
	authorization, err := tidbDigestAuthorization(challenge, method, parsed.RequestURI(), credential.PublicKey, credential.PrivateKey)
	if err != nil {
		return nil, status, err
	}
	raw, status, err = providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: endpoint, Headers: map[string]string{"authorization": authorization},
	})
	if err != nil {
		return nil, status, err
	}

	return raw, status, nil
}

type tidbDigestChallenge struct {
	Realm     string
	Nonce     string
	Qop       string
	Opaque    string
	Algorithm string
}

func tidbParseDigestChallenge(header string) *tidbDigestChallenge {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(header)), "digest ") {
		return nil
	}
	params := map[string]string{}
	var current strings.Builder
	quoted := false
	body := strings.TrimSpace(header[len("digest "):])
	for _, ch := range body {
		if ch == '"' {
			quoted = !quoted
			current.WriteRune(ch)
			continue
		}
		if ch == ',' && !quoted {
			part := strings.TrimSpace(current.String())
			if idx := strings.Index(part, "="); idx > 0 {
				value := strings.TrimSpace(part[idx+1:])
				params[strings.TrimSpace(part[:idx])] = strings.Trim(strings.TrimSpace(value), `"`)
			}
			current.Reset()
			continue
		}
		current.WriteRune(ch)
	}
	if part := strings.TrimSpace(current.String()); part != "" {
		if idx := strings.Index(part, "="); idx > 0 {
			value := strings.TrimSpace(part[idx+1:])
			params[strings.TrimSpace(part[:idx])] = strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	if params["realm"] == "" || params["nonce"] == "" {
		return nil
	}
	qop := ""
	for _, option := range strings.Split(params["qop"], ",") {
		if strings.TrimSpace(option) == "auth" {
			qop = "auth"
			break
		}
	}

	return &tidbDigestChallenge{
		Realm: params["realm"], Nonce: params["nonce"], Qop: qop,
		Opaque: params["opaque"], Algorithm: params["algorithm"],
	}
}

func tidbDigestAuthorization(challenge *tidbDigestChallenge, method, uri, username, password string) (string, error) {
	algorithm := strings.ToUpper(challenge.Algorithm)
	if algorithm != "" && algorithm != "MD5" {
		return "", contract.Errorf(contract.ErrProviderRequest, "TiDB Cloud digest algorithm is not supported.")
	}
	nc := "00000001"
	var cnonceBytes [8]byte
	if _, err := rand.Read(cnonceBytes[:]); err != nil {
		return "", contract.Errorf(contract.ErrProviderRequest, "TiDB Cloud could not prepare digest authentication.")
	}
	cnonce := hex.EncodeToString(cnonceBytes[:])
	ha1 := tidbMD5(username + ":" + challenge.Realm + ":" + password)
	ha2 := tidbMD5(method + ":" + uri)
	response := tidbMD5(ha1 + ":" + challenge.Nonce + ":" + ha2)
	pairs := []string{
		`username="` + tidbEscapeDigest(username) + `"`,
		`realm="` + tidbEscapeDigest(challenge.Realm) + `"`,
		`nonce="` + tidbEscapeDigest(challenge.Nonce) + `"`,
		`uri="` + tidbEscapeDigest(uri) + `"`,
	}
	if challenge.Qop != "" {
		response = tidbMD5(ha1 + ":" + challenge.Nonce + ":" + nc + ":" + cnonce + ":" + challenge.Qop + ":" + ha2)
	}
	pairs = append(pairs, `response="`+response+`"`)
	if challenge.Opaque != "" {
		pairs = append(pairs, `opaque="`+tidbEscapeDigest(challenge.Opaque)+`"`)
	}
	if challenge.Qop != "" {
		pairs = append(pairs, "qop="+challenge.Qop, "nc="+nc, `cnonce="`+cnonce+`"`)
	}
	if challenge.Algorithm != "" {
		pairs = append(pairs, "algorithm="+challenge.Algorithm)
	}

	return "Digest " + strings.Join(pairs, ", "), nil
}

func tidbMD5(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func tidbEscapeDigest(value string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value)
}
