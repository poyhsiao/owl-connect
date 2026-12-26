package devtools

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mongoDbAtlasAPIBaseURL = "https://cloud.mongodb.com/api/atlas/v2"

const mongoDbAtlasAccept = "application/vnd.atlas.2024-08-05+json"

type mongoDbAtlasExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMongoDbAtlasAdministrationExecutor() *mongoDbAtlasExecutor {
	return &mongoDbAtlasExecutor{client: http.DefaultClient, baseURL: mongoDbAtlasAPIBaseURL}
}

func (e *mongoDbAtlasExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MongoDB Atlas Administration", providers.APIKeyHeader("X-Public-Key", ""))
	if err != nil {
		return nil, err
	}
	privateKey, err := mongoDbAtlasPrivateKey(req.Credentials)
	if err != nil {
		return nil, err
	}

	path, query, field, err := mongoDbAtlasBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}

	headers := map[string]string{
		"Accept":       mongoDbAtlasAccept,
		"Content-Type": "application/json",
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            requestURL,
		Headers:        headers,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, privateKey)
	}
	if status == http.StatusUnauthorized {
		challenge := responseHeader.Get("WWW-Authenticate")
		if mongoDbAtlasWantsDigest(challenge) {
			authorization, err := mongoDbAtlasDigestHeader(challenge, auth.HeaderValue, privateKey, http.MethodGet, requestURL)
			if err != nil {
				return nil, providers.ProviderRedactAll(err, secret, privateKey)
			}
			headers["Authorization"] = authorization
			raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
				Method:  http.MethodGet,
				URL:     requestURL,
				Headers: headers,
			})
			if err != nil {
				return nil, providers.ProviderRedactAll(err, secret, privateKey)
			}
		}
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, privateKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, mongoDbAtlasErrorMessage(payload)), secret, privateKey)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MongoDB Atlas returned an invalid response.")
	}
	if field == "projects" || field == "clusters" {
		results, _ := record["results"].([]any)
		return map[string]any{
			field: results,
			"meta": map[string]any{
				"totalCount":   record["totalCount"],
				"pageNum":      record["pageNum"],
				"itemsPerPage": record["itemsPerPage"],
			},
		}, nil
	}
	return map[string]any{field: record}, nil
}

func mongoDbAtlasWantsDigest(challenge string) bool {
	return strings.HasPrefix(strings.ToLower(challenge), "digest ")
}

func mongoDbAtlasPrivateKey(credentials string) (string, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(credentials), &fields); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "MongoDB Atlas credential must be a JSON object.")
	}
	key, _ := fields["privateKey"].(string)
	if strings.TrimSpace(key) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "MongoDB Atlas privateKey is required.")
	}
	return key, nil
}

func mongoDbAtlasBuildRequest(action string, input map[string]any) (string, url.Values, string, error) {
	query := url.Values{}
	addPagination := func() error {
		for _, pair := range [][2]string{{"pageNum", "pageNum"}, {"itemsPerPage", "itemsPerPage"}} {
			if n, ok, err := providers.ProviderOptionalInt(input, pair[0]); err != nil {
				return err
			} else if ok {
				query.Set(pair[1], strconv.Itoa(n))
			}
		}
		if include, ok := input["includeCount"].(bool); ok {
			query.Set("includeCount", strconv.FormatBool(include))
		}
		return nil
	}

	switch action {
	case "mongo_db_atlas_administration.list_projects":
		if err := addPagination(); err != nil {
			return "", nil, "", err
		}
		return "/groups", query, "projects", nil
	case "mongo_db_atlas_administration.get_project":
		id, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return "", nil, "", err
		}
		return "/groups/" + providers.JSEncode(id), query, "project", nil
	case "mongo_db_atlas_administration.list_clusters":
		if err := addPagination(); err != nil {
			return "", nil, "", err
		}
		id, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return "", nil, "", err
		}
		return "/groups/" + providers.JSEncode(id) + "/clusters", query, "clusters", nil
	case "mongo_db_atlas_administration.get_cluster":
		id, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return "", nil, "", err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return "", nil, "", err
		}
		return "/groups/" + providers.JSEncode(id) + "/clusters/" + providers.JSEncode(name), query, "cluster", nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mongoDbAtlasErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"detail", "error", "message", "errorCode"} {
		if value := providers.ProviderStringValue(record[key]); value != "" {
			return value
		}
	}
	return ""
}

func mongoDbAtlasDigestHeader(challenge, publicKey, privateKey, method, requestURL string) (string, error) {
	parts := strings.SplitN(challenge, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Digest") {
		return "", contract.Errorf(contract.ErrProviderRequest, "MongoDB Atlas did not return a Digest challenge.")
	}
	params := parseDigestParams(parts[1])
	realm, nonce := params["realm"], params["nonce"]
	if realm == "" || nonce == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "MongoDB Atlas Digest challenge is incomplete.")
	}
	if alg := strings.ToUpper(params["algorithm"]); alg != "" && alg != "MD5" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Unsupported MongoDB Atlas Digest algorithm: %s", alg)
	}
	qop := ""
	for _, option := range strings.Split(params["qop"], ",") {
		if strings.EqualFold(strings.TrimSpace(option), "auth") {
			qop = "auth"
			break
		}
	}
	parsed, err := url.Parse(requestURL)
	if err != nil {
		return "", err
	}
	uri := parsed.RequestURI()
	cnonceSum := sha256.Sum256([]byte(publicKey + ":" + nonce + ":" + requestURL))
	cnonce := hex.EncodeToString(cnonceSum[:])[:16]
	nc := "00000001"
	ha1 := md5Hex(publicKey + ":" + realm + ":" + privateKey)
	ha2 := md5Hex(strings.ToUpper(method) + ":" + uri)
	response := md5Hex(ha1 + ":" + nonce + ":" + ha2)
	if qop != "" {
		response = md5Hex(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qop + ":" + ha2)
	}

	segments := []string{
		`username="` + escapeDigestValue(publicKey) + `"`,
		`realm="` + escapeDigestValue(realm) + `"`,
		`nonce="` + escapeDigestValue(nonce) + `"`,
		`uri="` + escapeDigestValue(uri) + `"`,
		`response="` + response + `"`,
		"algorithm=MD5",
	}
	if opaque := params["opaque"]; opaque != "" {
		segments = append(segments, `opaque="`+escapeDigestValue(opaque)+`"`)
	}
	if qop != "" {
		segments = append(segments, "qop=auth", "nc="+nc, `cnonce="`+cnonce+`"`)
	}
	return "Digest " + strings.Join(segments, ", "), nil
}

func parseDigestParams(value string) map[string]string {
	params := map[string]string{}
	var current strings.Builder
	inQuotes := false
	parts := []string{}
	for i := range len(value) {
		ch := value[i]
		if ch == '"' && (i == 0 || value[i-1] != '\\') {
			inQuotes = !inQuotes
		}
		if ch == ',' && !inQuotes {
			parts = append(parts, strings.TrimSpace(current.String()))
			current.Reset()
			continue
		}
		current.WriteByte(ch)
	}
	if strings.TrimSpace(current.String()) != "" {
		parts = append(parts, strings.TrimSpace(current.String()))
	}
	for _, part := range parts {
		idx := strings.Index(part, "=")
		if idx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(part[:idx]))
		raw := strings.TrimSpace(part[idx+1:])
		if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
			raw = strings.ReplaceAll(raw[1:len(raw)-1], `\"`, `"`)
		}
		params[key] = raw
	}
	return params
}

func escapeDigestValue(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}
