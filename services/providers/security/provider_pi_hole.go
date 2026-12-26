package security

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	piHoleDefaultAPIPath         = "api"
	piHoleTeleporterMaxBytes     = 50 << 20
	piHoleGravityOutputTailChars = 2000
)

type piHoleExecutor struct {
	client      *http.Client
	upload      providers.TransitUploader
	readTransit providers.TransitReader
	mu          sync.Mutex
	sid         string
	expires     time.Time
}

func NewPiHoleExecutor(upload providers.TransitUploader, readTransit providers.TransitReader) *piHoleExecutor {
	return &piHoleExecutor{client: http.DefaultClient, upload: upload, readTransit: readTransit}
}

type piHoleCredential struct {
	APIKey   string `json:"apiKey"`
	BaseURL  string `json:"baseUrl"`
	APIPath  string `json:"apiPath"`
	Metadata struct {
		BaseURL string `json:"baseUrl"`
		APIPath string `json:"apiPath"`
	} `json:"metadata"`
}

type piHoleContext struct {
	appPassword string
	baseURL     string
	apiPath     string
}

func piHoleResolveCredential(req contract.ExecuteRequest) (piHoleContext, string, error) {
	var credential piHoleCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return piHoleContext{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Pi-hole Connection credential must be JSON with an apiKey and baseUrl.")
	}
	password := strings.TrimSpace(credential.APIKey)
	baseRaw := strings.TrimSpace(credential.Metadata.BaseURL)
	if baseRaw == "" {
		baseRaw = strings.TrimSpace(credential.BaseURL)
	}
	apiPath := strings.TrimSpace(credential.Metadata.APIPath)
	if apiPath == "" {
		apiPath = strings.TrimSpace(credential.APIPath)
	}
	if password == "" || baseRaw == "" {
		return piHoleContext{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Pi-hole Connection credential needs an apiKey and baseUrl.")
	}
	base, err := piHoleNormalizeBaseURL(baseRaw)
	if err != nil {
		return piHoleContext{}, "", contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	apiPath, err = piHoleNormalizeAPIPath(apiPath)
	if err != nil {
		return piHoleContext{}, "", contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	return piHoleContext{appPassword: password, baseURL: base, apiPath: apiPath}, password, nil
}

func piHoleNormalizeBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a clean HTTP instance root URL.")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(strings.ToLower(path), "/api") {
		path = path[:len(path)-4]
	}
	base := parsed.Scheme + "://" + parsed.Host + path
	return base, nil
}

func piHoleNormalizeAPIPath(raw string) (string, error) {
	clean := strings.Trim(raw, "/")
	if clean == "" {
		return piHoleDefaultAPIPath, nil
	}
	if strings.ContainsAny(clean, " ?#") || strings.Contains(clean, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiPath must be a URL path segment such as api.")
	}
	return clean, nil
}

func (e *piHoleExecutor) apiURL(ctx piHoleContext, path string, query url.Values) string {
	target := ctx.baseURL + "/" + ctx.apiPath + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return target
}

func (e *piHoleExecutor) login(ctx context.Context, pc piHoleContext, secret string) (string, error) {
	e.mu.Lock()
	if e.sid != "" && time.Now().Before(e.expires) {
		sid := e.sid
		e.mu.Unlock()
		return sid, nil
	}
	noAuth := e.expires.After(time.Now()) && e.sid == ""
	e.mu.Unlock()
	if noAuth {
		return "", nil
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.apiURL(pc, "auth", nil),
		Body:   map[string]any{"password": pc.appPassword},
	})
	if err != nil {
		return "", providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status >= 300 {
		return "", providers.ProviderRedactError(providers.ProviderStatusError(status, piHoleErrorMessage(payload, status)), secret)
	}
	record, _ := payload.(map[string]any)
	session, _ := record["session"].(map[string]any)
	if valid, _ := session["valid"].(bool); !valid {
		if totp, _ := session["totp"].(bool); totp {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Pi-hole login failed: two-factor authentication is enabled, so use an application password instead of your account password.")
		}
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Invalid Pi-hole application password.")
	}
	sid, _ := session["sid"].(string)
	validity, _ := session["validity"].(float64)
	e.mu.Lock()
	e.sid = sid
	e.expires = time.Now().Add(time.Duration(int64(validity*1000)-5000) * time.Millisecond)
	if sid == "" {
		e.expires = time.Now().Add(5 * time.Minute)
	}
	e.mu.Unlock()
	return sid, nil
}

func (e *piHoleExecutor) clearSession() {
	e.mu.Lock()
	e.sid = ""
	e.expires = time.Time{}
	e.mu.Unlock()
}

func (e *piHoleExecutor) request(ctx context.Context, pc piHoleContext, secret, method, path string, query url.Values, body any) ([]byte, int, http.Header, error) {
	for attempt := 0; attempt < 2; attempt++ {
		sid, err := e.login(ctx, pc, secret)
		if err != nil {
			return nil, 0, nil, err
		}
		headers := map[string]string{}
		if sid != "" {
			headers["x-ftl-sid"] = sid
		}
		responseHeader := http.Header{}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:           method,
			URL:              e.apiURL(pc, path, query),
			Body:             body,
			Headers:          headers,
			ResponseHeader:   &responseHeader,
			MaxResponseBytes: piHoleTeleporterMaxBytes,
		})
		if err != nil {
			return nil, 0, nil, providers.ProviderRedactAll(err, secret)
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			e.clearSession()
			continue
		}
		if status < 200 || status >= 300 {
			payload, _ := providers.ProviderJSONValue(raw)
			message := providers.ProviderRedactKey(piHoleErrorMessage(payload, status), secret)
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return nil, status, responseHeader, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity || status == http.StatusTooManyRequests {
				return nil, status, responseHeader, contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return nil, status, responseHeader, providers.ProviderStatusError(status, message)
		}
		return raw, status, responseHeader, nil
	}
	return nil, http.StatusUnauthorized, nil, contract.Errorf(contract.ErrCredentialInvalid, "Pi-hole rejected the session after re-authentication.")
}

func (e *piHoleExecutor) requestJSON(ctx context.Context, pc piHoleContext, secret, method, path string, query url.Values, body any) (map[string]any, error) {
	raw, _, _, err := e.request(ctx, pc, secret, method, path, query, body)
	if err != nil {
		return nil, err
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}, nil
	}
	return record, nil
}

type piHoleRoute struct {
	method   string
	path     string
	query    map[string]string
	required []string
	wrap     string
}

var piHoleRoutes = map[string]piHoleRoute{
	"pi_hole.get_overview":        {path: "stats/summary", wrap: "summary"},
	"pi_hole.get_query_types":     {path: "stats/query_types", wrap: "types"},
	"pi_hole.get_upstreams":       {path: "stats/upstreams", wrap: "upstreams"},
	"pi_hole.get_history":         {path: "history", wrap: "history"},
	"pi_hole.get_config":          {path: "config", wrap: "config"},
	"pi_hole.get_dhcp_leases":     {path: "dhcp/leases", wrap: "leases"},
	"pi_hole.get_network_devices": {path: "network/devices", wrap: "devices"},
	"pi_hole.list_groups":         {path: "groups", wrap: "groups"},
	"pi_hole.list_clients":        {path: "clients", wrap: "clients"},
	"pi_hole.list_lists":          {path: "lists", wrap: "lists", query: map[string]string{"type": "type"}},
	"pi_hole.list_domains":        {path: "domains", wrap: "domains", query: map[string]string{"type": "type", "kind": "kind"}},
	"pi_hole.restart_dns":         {method: http.MethodPost, path: "action/restartdns"},
	"pi_hole.flush_dns_logs":      {method: http.MethodPost, path: "action/flush/logs"},
	"pi_hole.get_recent_blocked":  {path: "stats/recent_blocked", query: map[string]string{"count": "count"}},
	"pi_hole.get_top_domains":     {path: "stats/top_domains", query: map[string]string{"count": "count", "blocked": "blocked"}},
	"pi_hole.get_top_clients":     {path: "stats/top_clients", query: map[string]string{"count": "count", "blocked": "blocked"}},
	"pi_hole.search_domain":       {path: "search/", query: map[string]string{"partial": "partial", "N": "maxResults"}, required: []string{"domain"}},
	"pi_hole.get_queries": {
		path: "queries",
		query: map[string]string{
			"from": "from", "until": "until", "length": "length", "start": "start", "cursor": "cursor",
			"domain": "domain", "client_ip": "clientIp", "client_name": "clientName", "upstream": "upstream",
			"type": "type", "status": "status", "reply": "reply", "dnssec": "dnssec", "disk": "disk",
		},
	},
	"pi_hole.delete_group":  {method: http.MethodDelete, path: "groups/", required: []string{"name"}},
	"pi_hole.delete_client": {method: http.MethodDelete, path: "clients/", required: []string{"client"}},
}

func (e *piHoleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	pc, secret, err := piHoleResolveCredential(req)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if route, ok := piHoleRoutes[req.ActionID]; ok {
		return e.executeRoute(ctx, pc, secret, route, input)
	}
	switch req.ActionID {
	case "pi_hole.get_dns_blocking_status":
		record, err := e.requestJSON(ctx, pc, secret, http.MethodGet, "dns/blocking", nil, nil)
		if err != nil {
			return nil, err
		}
		return piHoleBlockingStatus(record), nil
	case "pi_hole.set_dns_blocking":
		blocking, ok := input["blocking"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "blocking must be a boolean.")
		}
		body := map[string]any{"blocking": blocking}
		if value, present := input["timer"]; present {
			if value == nil {
				body["timer"] = nil
			} else if number, ok := value.(float64); ok {
				body["timer"] = number
			} else if number, ok := value.(int); ok {
				body["timer"] = number
			} else {
				return nil, contract.Errorf(contract.ErrInvalidInput, "timer must be a number or null.")
			}
		}
		record, err := e.requestJSON(ctx, pc, secret, http.MethodPost, "dns/blocking", nil, body)
		if err != nil {
			return nil, err
		}
		return piHoleBlockingStatus(record), nil
	case "pi_hole.update_config":
		config, ok := input["config"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "config must be an object.")
		}
		query := url.Values{}
		if value, present := input["restart"]; present {
			flag, err := piHoleBoolFlag(value)
			if err != nil {
				return nil, err
			}
			query.Set("restart", strconv.FormatBool(flag))
		}
		record, err := e.requestJSON(ctx, pc, secret, http.MethodPatch, "config", query, map[string]any{"config": config})
		if err != nil {
			return nil, err
		}
		return map[string]any{"config": providers.ProviderNullableObject(record["config"])}, nil
	case "pi_hole.run_gravity":
		return e.runGravity(ctx, pc, secret)
	case "pi_hole.export_backup":
		return e.exportBackup(ctx, pc, secret, req)
	case "pi_hole.import_backup":
		return e.importBackup(ctx, pc, secret, req)
	case "pi_hole.create_group", "pi_hole.create_list", "pi_hole.create_client", "pi_hole.add_domain":
		return e.createResource(ctx, pc, secret, req.ActionID, input)
	case "pi_hole.update_group", "pi_hole.update_list", "pi_hole.update_domain", "pi_hole.update_client":
		return e.updateResource(ctx, pc, secret, req.ActionID, input)
	case "pi_hole.delete_list", "pi_hole.delete_domain":
		return e.deleteTypedResource(ctx, pc, secret, req.ActionID, input)
	case "pi_hole.batch_delete_groups", "pi_hole.batch_delete_lists", "pi_hole.batch_delete_domains", "pi_hole.batch_delete_clients":
		return e.batchDelete(ctx, pc, secret, req.ActionID, input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *piHoleExecutor) executeRoute(ctx context.Context, pc piHoleContext, secret string, route piHoleRoute, input map[string]any) (any, error) {
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	query := url.Values{}
	for target, source := range route.query {
		if value := input[source]; value != nil {
			query.Set(target, providers.ProviderStringValue(value))
		}
	}
	switch reqActionPath(route.path) {
	case "groups/":
		path += providers.JSEncode(strings.TrimSpace(input["name"].(string)))
	case "clients/":
		path += providers.JSEncode(strings.TrimSpace(input["client"].(string)))
	case "search/":
		path += providers.JSEncode(strings.TrimSpace(input["domain"].(string)))
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	record, err := e.requestJSON(ctx, pc, secret, method, path, query, nil)
	if err != nil {
		return nil, err
	}
	switch reqActionPath(route.path) {
	case "stats/summary":
		delete(record, "took")
		return map[string]any{"summary": record}, nil
	case "stats/query_types":
		return map[string]any{"types": providers.ProviderNullableObject(record["types"])}, nil
	case "stats/upstreams":
		return map[string]any{
			"upstreams":        providers.ProviderNullableArray(record["upstreams"]),
			"forwardedQueries": piHoleInt(record["forwarded_queries"]),
			"totalQueries":     piHoleInt(record["total_queries"]),
		}, nil
	case "history":
		return map[string]any{"history": providers.ProviderNullableArray(record["history"])}, nil
	case "config":
		return map[string]any{"config": providers.ProviderNullableObject(record["config"])}, nil
	case "dhcp/leases":
		return map[string]any{"leases": providers.ProviderNullableArray(record["leases"])}, nil
	case "network/devices":
		return map[string]any{"devices": providers.ProviderNullableArray(record["devices"])}, nil
	case "groups", "clients":
		if method == http.MethodDelete {
			return map[string]any{"deleted": true}, nil
		}
		return map[string]any{route.wrap: providers.ProviderNullableArray(record[route.wrap])}, nil
	case "lists":
		return map[string]any{"lists": providers.ProviderNullableArray(record["lists"])}, nil
	case "domains":
		return map[string]any{"domains": providers.ProviderNullableArray(record["domains"])}, nil
	case "stats/recent_blocked":
		blocked, _ := record["blocked"].([]any)
		if blocked == nil {
			blocked = []any{}
		}
		return map[string]any{"blocked": blocked}, nil
	case "stats/top_domains":
		return map[string]any{
			"domains":        providers.ProviderNullableArray(record["domains"]),
			"totalQueries":   piHoleInt(record["total_queries"]),
			"blockedQueries": piHoleInt(record["blocked_queries"]),
		}, nil
	case "stats/top_clients":
		return map[string]any{
			"clients":        providers.ProviderNullableArray(record["clients"]),
			"totalQueries":   piHoleInt(record["total_queries"]),
			"blockedQueries": piHoleInt(record["blocked_queries"]),
		}, nil
	case "search/":
		return map[string]any{"search": providers.ProviderNullableObject(record["search"])}, nil
	case "queries":
		return map[string]any{
			"queries":               providers.ProviderNullableArray(record["queries"]),
			"cursor":                piHoleNullableInt(record["cursor"]),
			"recordsTotal":          piHoleInt(record["recordsTotal"]),
			"recordsFiltered":       piHoleInt(record["recordsFiltered"]),
			"earliestTimestamp":     providers.ProviderNullableNumber(record["earliest_timestamp"]),
			"earliestTimestampDisk": providers.ProviderNullableNumber(record["earliest_timestamp_disk"]),
		}, nil
	default:
		return map[string]any{"status": providers.ProviderNullableString(record["status"])}, nil
	}
}

func reqActionPath(path string) string {
	if strings.HasPrefix(path, "search/") {
		return "search/"
	}
	if path == "groups/" || path == "clients/" {
		return path
	}
	return path
}

func (e *piHoleExecutor) createResource(ctx context.Context, pc piHoleContext, secret, action string, input map[string]any) (any, error) {
	var path string
	var query url.Values
	var body map[string]any
	switch action {
	case "pi_hole.create_group":
		name, err := piHoleStringOrArray(input, "name")
		if err != nil {
			return nil, err
		}
		path, body = "groups", map[string]any{"name": name}
		if value, ok := input["comment"]; ok {
			body["comment"] = providers.ProviderNullableString(value)
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "enabled"); err != nil {
			return nil, err
		} else if ok {
			body["enabled"] = value
		}
	case "pi_hole.create_client":
		client, err := piHoleStringOrArray(input, "client")
		if err != nil {
			return nil, err
		}
		path, body = "clients", map[string]any{"client": client}
		if value, ok := input["comment"]; ok {
			body["comment"] = providers.ProviderNullableString(value)
		}
		if _, ok := input["groups"]; ok {
			groups, err := piHoleGroups(input["groups"])
			if err != nil {
				return nil, err
			}
			body["groups"] = groups
		}
	case "pi_hole.create_list":
		listType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		address, err := piHoleStringOrArray(input, "address")
		if err != nil {
			return nil, err
		}
		path, query, body = "lists", url.Values{"type": {strings.ToLower(listType)}}, map[string]any{"address": address}
		if value, ok := input["comment"]; ok {
			body["comment"] = providers.ProviderNullableString(value)
		}
		if _, ok := input["groups"]; ok {
			groups, err := piHoleGroups(input["groups"])
			if err != nil {
				return nil, err
			}
			body["groups"] = groups
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "enabled"); err != nil {
			return nil, err
		} else if ok {
			body["enabled"] = value
		}
	case "pi_hole.add_domain":
		listType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		kind, err := providers.ProviderInputString(input, "kind")
		if err != nil {
			return nil, err
		}
		domain, err := piHoleStringOrArray(input, "domain")
		if err != nil {
			return nil, err
		}
		path = "domains/" + strings.ToLower(listType) + "/" + strings.ToLower(kind)
		body = map[string]any{"domain": domain}
		if value, ok := input["comment"]; ok {
			body["comment"] = providers.ProviderNullableString(value)
		}
		if _, ok := input["groups"]; ok {
			groups, err := piHoleGroups(input["groups"])
			if err != nil {
				return nil, err
			}
			body["groups"] = groups
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "enabled"); err != nil {
			return nil, err
		} else if ok {
			body["enabled"] = value
		}
	}
	record, err := e.requestJSON(ctx, pc, secret, http.MethodPost, path, query, body)
	if err != nil {
		return nil, err
	}
	return piHoleProcessed(record), nil
}

func (e *piHoleExecutor) updateResource(ctx context.Context, pc piHoleContext, secret, action string, input map[string]any) (any, error) {
	var listPath, itemKey, path string
	var query url.Values
	var match func(map[string]any) bool
	switch action {
	case "pi_hole.update_group":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		listPath, itemKey, path = "groups", "groups", "groups/"+providers.JSEncode(name)
		match = func(entry map[string]any) bool { return providers.ProviderOptionalString(entry, "name") == name }
	case "pi_hole.update_client":
		client, err := providers.ProviderInputString(input, "client")
		if err != nil {
			return nil, err
		}
		listPath, itemKey = "clients", "clients"
		match = func(entry map[string]any) bool {
			return providers.ProviderOptionalString(entry, "client") == client || providers.ProviderOptionalString(entry, "name") == client
		}
	case "pi_hole.update_list":
		listType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		address, err := providers.ProviderInputString(input, "address")
		if err != nil {
			return nil, err
		}
		normalized := strings.ToLower(listType)
		listPath, itemKey, path = "lists", "lists", "lists/"+providers.JSEncode(address)
		query = url.Values{"type": {normalized}}
		match = func(entry map[string]any) bool {
			return providers.ProviderOptionalString(entry, "address") == address && providers.ProviderOptionalString(entry, "type") == normalized
		}
	case "pi_hole.update_domain":
		listType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		kind, err := providers.ProviderInputString(input, "kind")
		if err != nil {
			return nil, err
		}
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		normalizedType, normalizedKind := strings.ToLower(listType), strings.ToLower(kind)
		listPath = "domains/" + normalizedType + "/" + normalizedKind
		itemKey = "domains"
		path = listPath + "/" + providers.JSEncode(domain)
		match = func(entry map[string]any) bool {
			return strings.EqualFold(providers.ProviderOptionalString(entry, "domain"), domain)
		}
	}
	list, err := e.requestJSON(ctx, pc, secret, http.MethodGet, listPath, nil, nil)
	if err != nil {
		return nil, err
	}
	items, _ := list[itemKey].([]any)
	var current map[string]any
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if ok && match(entry) {
			current = entry
			break
		}
	}
	if current == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Pi-hole item not found.")
	}
	if action == "pi_hole.update_group" {
		if value := input["name"]; value != nil {
			path = "groups/" + providers.JSEncode(providers.ProviderOptionalString(current, "name"))
		}
	}
	if action == "pi_hole.update_client" {
		path = "clients/" + providers.JSEncode(providers.ProviderOptionalString(current, "client"))
	}
	body := map[string]any{}
	if action == "pi_hole.update_group" {
		if newName, ok := input["newName"]; ok {
			body["name"] = providers.ProviderNullableString(newName)
		} else {
			body["name"] = providers.ProviderNullableString(current["name"])
		}
	}
	if value, ok := input["comment"]; ok {
		body["comment"] = providers.ProviderNullableString(value)
	} else {
		body["comment"] = providers.ProviderNullableString(current["comment"])
	}
	if _, ok := input["groups"]; ok {
		groups, err := piHoleGroups(input["groups"])
		if err != nil {
			return nil, err
		}
		body["groups"] = groups
	} else if current["groups"] != nil {
		body["groups"] = current["groups"]
	}
	if action == "pi_hole.update_group" || action == "pi_hole.update_list" || action == "pi_hole.update_domain" {
		if value, ok, err := providers.ProviderOptionalBool(input, "enabled"); err != nil {
			return nil, err
		} else if ok {
			body["enabled"] = value
		} else if flag, ok := current["enabled"].(bool); ok {
			body["enabled"] = flag
		} else {
			body["enabled"] = true
		}
	}
	record, err := e.requestJSON(ctx, pc, secret, http.MethodPut, path, query, body)
	if err != nil {
		return nil, err
	}
	return piHoleProcessed(record), nil
}

func (e *piHoleExecutor) deleteTypedResource(ctx context.Context, pc piHoleContext, secret, action string, input map[string]any) (any, error) {
	listType, err := providers.ProviderInputString(input, "type")
	if err != nil {
		return nil, err
	}
	normalized := strings.ToLower(listType)
	var path string
	var query url.Values
	if action == "pi_hole.delete_list" {
		address, err := providers.ProviderInputString(input, "address")
		if err != nil {
			return nil, err
		}
		path, query = "lists/"+providers.JSEncode(address), url.Values{"type": {normalized}}
	} else {
		kind, err := providers.ProviderInputString(input, "kind")
		if err != nil {
			return nil, err
		}
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		path = "domains/" + normalized + "/" + strings.ToLower(kind) + "/" + providers.JSEncode(domain)
	}
	_, err = e.requestJSON(ctx, pc, secret, http.MethodDelete, path, query, nil)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}

func (e *piHoleExecutor) batchDelete(ctx context.Context, pc piHoleContext, secret, action string, input map[string]any) (any, error) {
	items, ok := input["items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "items must be an array.")
	}
	path := ""
	body := make([]any, 0, len(items))
	switch action {
	case "pi_hole.batch_delete_groups":
		path = "groups:batchDelete"
		for _, item := range items {
			text, valid := item.(string)
			if !valid || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "items must contain non-empty strings.")
			}
			body = append(body, map[string]any{"item": text})
		}
	case "pi_hole.batch_delete_clients":
		path = "clients:batchDelete"
		for _, item := range items {
			text, valid := item.(string)
			if !valid || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "items must contain non-empty strings.")
			}
			body = append(body, map[string]any{"item": text})
		}
	case "pi_hole.batch_delete_lists":
		path = "lists:batchDelete"
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "items entries must be objects.")
			}
			address, err := providers.ProviderInputString(entry, "address")
			if err != nil {
				return nil, err
			}
			listType, err := providers.ProviderInputString(entry, "type")
			if err != nil {
				return nil, err
			}
			normalized := strings.ToLower(listType)
			if normalized != "allow" && normalized != "block" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type must be either allow or block.")
			}
			body = append(body, map[string]any{"item": address, "type": normalized})
		}
	case "pi_hole.batch_delete_domains":
		path = "domains:batchDelete"
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "items entries must be objects.")
			}
			domain, err := providers.ProviderInputString(entry, "domain")
			if err != nil {
				return nil, err
			}
			listType, err := providers.ProviderInputString(entry, "type")
			if err != nil {
				return nil, err
			}
			kind, err := providers.ProviderInputString(entry, "kind")
			if err != nil {
				return nil, err
			}
			normalizedType, normalizedKind := strings.ToLower(listType), strings.ToLower(kind)
			if normalizedType != "allow" && normalizedType != "deny" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type must be either allow or deny.")
			}
			if normalizedKind != "exact" && normalizedKind != "regex" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "kind must be either exact or regex.")
			}
			body = append(body, map[string]any{"item": domain, "type": normalizedType, "kind": normalizedKind})
		}
	}
	_, err := e.requestJSON(ctx, pc, secret, http.MethodPost, path, nil, body)
	if err != nil {
		if runtimeErr, ok := err.(*contract.RuntimeError); ok && runtimeErr.Status == http.StatusNotFound {
			return map[string]any{"deleted": false}, nil
		}
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}

func (e *piHoleExecutor) runGravity(ctx context.Context, pc piHoleContext, secret string) (any, error) {
	raw, _, _, err := e.request(ctx, pc, secret, http.MethodPost, "action/gravity", nil, nil)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(raw))
	status := piHoleGravityStatus(text)
	if len(text) > piHoleGravityOutputTailChars {
		text = text[len(text)-piHoleGravityOutputTailChars:]
	}
	return map[string]any{"status": status, "output": text}, nil
}

func (e *piHoleExecutor) exportBackup(ctx context.Context, pc piHoleContext, secret string, req contract.ExecuteRequest) (any, error) {
	raw, _, header, err := e.request(ctx, pc, secret, http.MethodGet, "teleporter", nil, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pi-hole returned an empty backup response.")
	}
	mimeType := header.Get("content-type")
	if mimeType == "" {
		mimeType = "application/zip"
	}
	name := "teleporter.zip"
	file := map[string]any{"name": name, "mimeType": mimeType, "sizeBytes": len(raw)}
	if e.upload != nil {
		record, err := e.upload(ctx, req.Token, name, raw, mimeType)
		if err != nil {
			return nil, err
		}
		file["fileId"] = record.ID
		file["downloadUrl"] = "/v1/files/" + strconv.FormatInt(record.ID, 10)
		file["data"] = nil
	} else {
		file["fileId"] = nil
		file["downloadUrl"] = nil
		file["data"] = base64.StdEncoding.EncodeToString(raw)
	}
	return map[string]any{"file": file}, nil
}

func (e *piHoleExecutor) importBackup(ctx context.Context, pc piHoleContext, secret string, req contract.ExecuteRequest) (any, error) {
	if e.readTransit == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads are not configured.")
	}
	fileRef, ok := req.Input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
	}
	fileID, err := providers.ProviderInputString(fileRef, "fileId")
	if err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(fileID, 10, 64)
	if err != nil || id < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileId must be a positive integer.")
	}
	if req.Token == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads require an execution token.")
	}
	record, content, err := e.readTransit(ctx, req.Token, id)
	if err != nil {
		return nil, err
	}
	filename := providers.ProviderOptionalString(fileRef, "name")
	if filename == "" && record != nil {
		filename = record.Filename
	}
	if filename == "" {
		filename = "teleporter.zip"
	}
	mimeType := providers.ProviderOptionalString(fileRef, "mimeType")
	if mimeType == "" && record != nil && record.Mime != nil {
		mimeType = *record.Mime
	}
	if mimeType == "" {
		mimeType = "application/zip"
	}
	multipart := &providers.MultipartBody{Parts: []providers.MultipartPart{{
		Name: "file", FileName: filename, ContentType: mimeType, Content: content,
	}}}
	raw, _, _, err := e.request(ctx, pc, secret, http.MethodPost, "teleporter", nil, multipart)
	if err != nil {
		return nil, err
	}
	payload, _ := providers.ProviderJSONValue(raw)
	response, _ := payload.(map[string]any)
	files, _ := response["files"].([]any)
	if files == nil {
		files = []any{}
	}
	return map[string]any{"files": files}, nil
}

func piHoleBlockingStatus(record map[string]any) map[string]any {
	return map[string]any{
		"blocking": providers.ProviderNullableString(record["blocking"]),
		"timer":    providers.ProviderNullableNumber(record["timer"]),
	}
}

func piHoleProcessed(record map[string]any) map[string]any {
	processed, ok := record["processed"].(map[string]any)
	if !ok {
		return map[string]any{"processed": nil}
	}
	success := make([]any, 0)
	if list, ok := processed["success"].([]any); ok {
		for _, item := range list {
			if entry, ok := item.(map[string]any); ok {
				success = append(success, providers.ProviderNullableString(entry["item"]))
			}
		}
	}
	errors := make([]any, 0)
	if list, ok := processed["errors"].([]any); ok {
		for _, item := range list {
			if entry, ok := item.(map[string]any); ok {
				errors = append(errors, map[string]any{
					"item":  providers.ProviderNullableString(entry["item"]),
					"error": providers.ProviderNullableString(entry["error"]),
				})
			}
		}
	}
	return map[string]any{"processed": map[string]any{"success": success, "errors": errors}}
}

func piHoleStringOrArray(input map[string]any, key string) (any, error) {
	value := input[key]
	if text, ok := value.(string); ok {
		if strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		return text, nil
	}
	if _, ok := value.([]any); ok {
		return value, nil
	}
	return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string or an array of strings.", key)
}

func piHoleGroups(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "groups must be an array of group IDs.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		number, ok := providers.ProviderInteger(item)
		if !ok {
			if text, isString := item.(string); isString {
				if parsed, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
					out = append(out, parsed)
					continue
				}
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "groups must be an array of group IDs.")
		}
		out = append(out, number)
	}
	return out, nil
}

func piHoleBoolFlag(value any) (bool, error) {
	if flag, ok := value.(bool); ok {
		return flag, nil
	}
	if text, ok := value.(string); ok {
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "true", "1", "yes", "on":
			return true, nil
		case "false", "0", "no", "off":
			return false, nil
		}
	}
	return false, contract.Errorf(contract.ErrInvalidInput, "restart must be a boolean.")
}

func piHoleGravityStatus(text string) any {
	lower := strings.ToLower(text)
	if strings.Contains(text, "✗") || strings.Contains(lower, "error") || strings.Contains(lower, "fatal") || strings.Contains(lower, "failed") {
		return "failed"
	}
	if strings.Contains(text, "✓") && strings.Contains(lower, "done") || strings.HasSuffix(strings.TrimRight(lower, ". \n\t"), "done") {
		return "success"
	}
	return nil
}

func piHoleErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Pi-hole request failed with HTTP " + strconv.Itoa(status) + "."
}

func piHoleInt(value any) int {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return 0
}

func piHoleNullableInt(value any) any {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return nil
}
