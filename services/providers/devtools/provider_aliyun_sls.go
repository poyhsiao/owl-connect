package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

type aliyunSLSExecutor struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
}

func NewAliyunSLSExecutor() *aliyunSLSExecutor {
	return &aliyunSLSExecutor{client: http.DefaultClient, now: time.Now}
}

type aliyunSLSScopeEntry struct {
	Endpoint  string   `json:"endpoint"`
	Project   string   `json:"project"`
	Logstores []string `json:"logstores"`
}

func (e *aliyunSLSExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := parseAliyunCustomCredential(req.Credentials, "Alibaba Cloud SLS", "accessKeyId", "accessKeySecret", "endpoint")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	scope, err := aliyunSLSParseScope(cred.values["resourceScope"])
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "aliyun_sls.list_projects":
		endpoint := aliyunSLSEndpoint(input, cred.values["endpoint"])
		projects, total, err := e.fetchProjects(ctx, cred, endpoint, input)
		if err != nil {
			return nil, cred.redact(err)
		}
		projects = aliyunSLSFilterProjects(projects, scope, endpoint)
		offset, size, err := aliyunSLSPaging(input, "offset", 0, "size", 100, 500)
		if err != nil {
			return nil, err
		}
		page := aliyunSLSPageSlice(projects, offset, size)
		return map[string]any{
			"endpoint": endpoint, "count": len(page), "total": len(projects), "projects": page,
		}, nil
	case "aliyun_sls.list_projects_across_regions":
		endpoints, err := providers.ProviderInputStrings(input, "endpoints")
		if err != nil || len(endpoints) == 0 || len(endpoints) > 50 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "endpoints must contain 1 to 50 non-empty strings.")
		}
		allowPartial, _, err := providers.ProviderOptionalBool(input, "allowPartial")
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		unique := []string{}
		for _, endpoint := range endpoints {
			if !seen[endpoint] {
				seen[endpoint] = true
				unique = append(unique, endpoint)
			}
		}
		projects := []any{}
		regions := []any{}
		failures := []any{}
		for _, endpoint := range unique {
			found, _, err := e.fetchProjects(ctx, cred, endpoint, input)
			if err != nil {
				if !allowPartial {
					return nil, cred.redact(err)
				}
				failures = append(failures, map[string]any{"endpoint": endpoint, "status": aliyunSLSFailureStatus(err), "message": err.Error()})
				continue
			}
			found = aliyunSLSFilterProjects(found, scope, endpoint)
			projects = append(projects, found...)
			regions = append(regions, map[string]any{"endpoint": endpoint, "count": len(found)})
		}
		dedup := map[string]any{}
		for _, project := range projects {
			record := project.(map[string]any)
			dedup[fmt.Sprint(record["endpoint"], "\x00", record["projectName"])] = record
		}
		keys := make([]string, 0, len(dedup))
		for key := range dedup {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		uniqueProjects := make([]any, 0, len(keys))
		for _, key := range keys {
			uniqueProjects = append(uniqueProjects, dedup[key])
		}
		return map[string]any{
			"projects": uniqueProjects, "total": len(uniqueProjects), "regions": regions,
			"failures": failures, "complete": len(failures) == 0,
		}, nil
	case "aliyun_sls.list_logstores":
		endpoint := aliyunSLSEndpoint(input, cred.values["endpoint"])
		project, err := aliyunSLSResolveProject(input, scope, endpoint)
		if err != nil {
			return nil, err
		}
		query := url.Values{"offset": {"0"}, "size": {"500"}}
		if name := aliyunOptionalString(input, "logstoreName"); name != "" {
			query.Set("logstoreName", name)
		}
		var names []string
		total := 0
		for {
			query.Set("offset", strconv.Itoa(len(names)))
			raw, _, err := e.slsRequest(ctx, cred, endpoint, "/"+aliyunPercentEncode(project)+"/logstores", http.MethodGet, query, nil)
			if err != nil {
				return nil, cred.redact(err)
			}
			var payload struct {
				Logstores []string `json:"logstores"`
				Count     int      `json:"count"`
				Total     int      `json:"total"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Alibaba Cloud SLS ListLogStores returned invalid JSON.")
			}
			names = append(names, payload.Logstores...)
			total = payload.Total
			if len(payload.Logstores) < 500 || len(names) >= total || payload.Count < 500 {
				break
			}
		}
		if scopeEntry, ok := aliyunSLSScopeFor(scope, endpoint, project); ok && scopeEntry.Logstores != nil {
			allowed := map[string]bool{}
			for _, name := range scopeEntry.Logstores {
				allowed[name] = true
			}
			filtered := make([]string, 0, len(names))
			for _, name := range names {
				if allowed[name] {
					filtered = append(filtered, name)
				}
			}
			names, total = filtered, len(filtered)
		}
		offset, size, err := aliyunSLSPaging(input, "offset", 0, "size", 200, 500)
		if err != nil {
			return nil, err
		}
		page := aliyunSLSPageSlice(names, offset, size)
		return map[string]any{
			"endpoint": endpoint, "project": project, "count": len(page), "total": total, "logstores": page,
		}, nil
	case "aliyun_sls.query_logs", "aliyun_sls.get_histograms":
		endpoint := aliyunSLSEndpoint(input, cred.values["endpoint"])
		project, err := aliyunSLSResolveProject(input, scope, endpoint)
		if err != nil {
			return nil, err
		}
		logstore, err := aliyunSLSResolveLogstore(input, scope, endpoint, project)
		if err != nil {
			return nil, err
		}
		from, to, err := aliyunSLSTimeRange(input)
		if err != nil {
			return nil, err
		}
		query := url.Values{"from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(to, 10)}}
		if statement := aliyunOptionalString(input, "query"); statement != "" {
			query.Set("query", statement)
		}
		path := "/" + aliyunPercentEncode(project) + "/logstores/" + aliyunPercentEncode(logstore)
		if req.ActionID == "aliyun_sls.query_logs" {
			query.Set("type", "log")
			offset, err := aliyunSLSOptionalNonNegative(input, "offset", 0)
			if err != nil {
				return nil, err
			}
			line, err := aliyunSLSOptionalBounded(input, "line", 100, 0, 100)
			if err != nil {
				return nil, err
			}
			reverse, _, err := providers.ProviderOptionalBool(input, "reverse")
			if err != nil {
				return nil, err
			}
			powerSQL, _, err := providers.ProviderOptionalBool(input, "powerSql")
			if err != nil {
				return nil, err
			}
			query.Set("offset", strconv.Itoa(offset))
			query.Set("line", strconv.Itoa(line))
			query.Set("reverse", strconv.FormatBool(reverse))
			query.Set("powerSql", strconv.FormatBool(powerSQL))
			raw, headers, err := e.slsRequest(ctx, cred, endpoint, path, http.MethodGet, query, nil)
			if err != nil {
				return nil, cred.redact(err)
			}
			var payload struct {
				Logs                []any  `json:"logs"`
				Progress            string `json:"progress"`
				ProcessedRows       *int   `json:"processedRows"`
				ElapsedMilliseconds *int   `json:"elapsedMilliseconds"`
				HasSQL              *bool  `json:"hasSql"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Alibaba Cloud SLS GetLogs returned invalid JSON.")
			}
			logs := payload.Logs
			if logs == nil {
				logs = []any{}
			}
			return map[string]any{
				"endpoint": endpoint, "project": project, "logstore": logstore,
				"progress": aliyunSLSValue(payload.Progress, headers.Get("x-log-progress")),
				"count":    len(logs), "processedRows": payload.ProcessedRows,
				"elapsedMilliseconds": payload.ElapsedMilliseconds, "hasSql": payload.HasSQL, "logs": logs,
			}, nil
		}
		query.Set("type", "histogram")
		raw, headers, err := e.slsRequest(ctx, cred, endpoint, path, http.MethodGet, query, nil)
		if err != nil {
			return nil, cred.redact(err)
		}
		var payload struct {
			Histograms []struct {
				From     int    `json:"from"`
				To       int    `json:"to"`
				Count    int    `json:"count"`
				Progress string `json:"progress"`
			} `json:"histograms"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Alibaba Cloud SLS GetHistograms returned invalid JSON.")
		}
		histograms := make([]any, 0, len(payload.Histograms))
		count := 0
		for _, h := range payload.Histograms {
			histograms = append(histograms, map[string]any{
				"from": h.From, "to": h.To, "count": h.Count, "progress": h.Progress,
			})
			count += h.Count
		}
		return map[string]any{
			"endpoint": endpoint, "project": project, "logstore": logstore,
			"progress": headers.Get("x-log-progress"), "count": count, "histograms": histograms,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *aliyunSLSExecutor) slsRequest(ctx context.Context, cred *aliyunCustomCredential, endpoint, path, method string, query url.Values, body []byte) ([]byte, http.Header, error) {
	now := time.Now().UTC()
	if e.now != nil {
		now = e.now().UTC()
	}
	host := endpoint
	base := strings.TrimRight(e.baseURL, "/")
	if base != "" {
		parsed, err := url.Parse(base)
		if err != nil {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "invalid endpoint.")
		}
		host = parsed.Host
	} else {
		base = "https://" + endpoint
	}
	signed := aliyunSLSAuthorization(method, path, query, body,
		cred.values["accessKeyId"], cred.values["accessKeySecret"], cred.values["securityToken"], now)
	headers := map[string]string{
		"accept": "application/json",
		"host":   host,
	}
	for key, value := range signed.Headers {
		headers[key] = value
	}
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	responseHeader := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, responseHeader, err
	}
	if status < 200 || status >= 300 {
		return nil, responseHeader, aliyunJSONError(raw, status, "Alibaba Cloud SLS", cred.values["accessKeySecret"])
	}
	return raw, responseHeader, nil
}

func (e *aliyunSLSExecutor) fetchProjects(ctx context.Context, cred *aliyunCustomCredential, endpoint string, input map[string]any) ([]any, int, error) {
	query := url.Values{}
	if name := aliyunOptionalString(input, "projectName"); name != "" {
		query.Set("projectName", name)
	}
	if group := aliyunOptionalString(input, "resourceGroupId"); group != "" {
		query.Set("resourceGroupId", group)
	}
	projects := []any{}
	total := 0
	for offset := 0; ; {
		pageQuery := url.Values{}
		for key, values := range query {
			pageQuery[key] = values
		}
		pageQuery.Set("offset", strconv.Itoa(offset))
		pageQuery.Set("size", "500")
		raw, _, err := e.slsRequest(ctx, cred, endpoint, "/", http.MethodGet, pageQuery, nil)
		if err != nil {
			return nil, 0, err
		}
		var payload struct {
			Projects []map[string]any `json:"projects"`
			Count    int              `json:"count"`
			Total    int              `json:"total"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, 0, contract.Errorf(contract.ErrProviderRequest, "Alibaba Cloud SLS ListProject returned invalid JSON.")
		}
		total = payload.Total
		for _, project := range payload.Projects {
			projects = append(projects, aliyunSLSNormalizeProject(project, endpoint))
		}
		offset += len(payload.Projects)
		if len(payload.Projects) < 500 || offset >= total {
			break
		}
	}
	return projects, total, nil
}

func aliyunSLSNormalizeProject(project map[string]any, endpoint string) map[string]any {
	return map[string]any{
		"endpoint":           endpoint,
		"projectName":        providers.ProviderStringValue(project["projectName"]),
		"region":             providers.ProviderStringValue(project["region"]),
		"description":        providers.ProviderStringValue(project["description"]),
		"status":             providers.ProviderStringValue(project["status"]),
		"createTime":         providers.ProviderStringValue(project["createTime"]),
		"lastModifyTime":     providers.ProviderStringValue(project["lastModifyTime"]),
		"resourceGroupId":    providers.ProviderNullableString(project["resourceGroupId"]),
		"dataRedundancyType": providers.ProviderNullableString(project["dataRedundancyType"]),
		"recycleBinEnabled":  providers.ProviderNullableBool(project["recycleBinEnabled"]),
		"internetEndpoint":   providers.ProviderNullableString(project["internetEndpoint"]),
		"internalEndpoint":   providers.ProviderNullableString(project["internalEndpoint"]),
	}
}

func aliyunSLSParseScope(raw string) ([]aliyunSLSScopeEntry, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var entries []aliyunSLSScopeEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Alibaba Cloud SLS resourceScope must be a JSON array.")
	}
	for _, entry := range entries {
		if strings.TrimSpace(entry.Project) == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Alibaba Cloud SLS resourceScope entries need project.")
		}
	}
	return entries, nil
}

func aliyunSLSScopeFor(scope []aliyunSLSScopeEntry, endpoint, project string) (aliyunSLSScopeEntry, bool) {
	for _, entry := range scope {
		if entry.Project == project && (entry.Endpoint == "" || entry.Endpoint == endpoint) {
			return entry, true
		}
	}
	return aliyunSLSScopeEntry{}, false
}

func aliyunSLSFilterProjects(projects []any, scope []aliyunSLSScopeEntry, endpoint string) []any {
	if len(scope) == 0 {
		return projects
	}
	out := []any{}
	for _, item := range projects {
		record := item.(map[string]any)
		if _, ok := aliyunSLSScopeFor(scope, endpoint, fmt.Sprint(record["projectName"])); ok {
			out = append(out, item)
		}
	}
	return out
}

func aliyunSLSResolveProject(input map[string]any, scope []aliyunSLSScopeEntry, endpoint string) (string, error) {
	project := aliyunOptionalString(input, "project")
	if project != "" {
		if len(scope) > 0 {
			if _, ok := aliyunSLSScopeFor(scope, endpoint, project); !ok {
				return "", contract.Errorf(contract.ErrInvalidInput, "project is not allowed by the connection resourceScope.")
			}
		}
		return project, nil
	}
	if len(scope) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "project is required.")
	}
	candidates := []string{}
	for _, entry := range scope {
		if entry.Endpoint == "" || entry.Endpoint == endpoint {
			candidates = append(candidates, entry.Project)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "project is required when resourceScope has multiple candidate Projects.")
}

func aliyunSLSResolveLogstore(input map[string]any, scope []aliyunSLSScopeEntry, endpoint, project string) (string, error) {
	logstore := aliyunOptionalString(input, "logstore")
	if entry, ok := aliyunSLSScopeFor(scope, endpoint, project); ok && entry.Logstores != nil {
		if logstore != "" {
			for _, candidate := range entry.Logstores {
				if candidate == logstore {
					return logstore, nil
				}
			}
			return "", contract.Errorf(contract.ErrInvalidInput, "logstore is not allowed by the connection resourceScope.")
		}
		if len(entry.Logstores) == 1 {
			return entry.Logstores[0], nil
		}
		return "", contract.Errorf(contract.ErrInvalidInput, "logstore is required when resourceScope allows multiple Logstores.")
	}
	if logstore == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "logstore is required.")
	}
	return logstore, nil
}

func aliyunSLSEndpoint(input map[string]any, fallback string) string {
	if value := aliyunOptionalString(input, "endpoint"); value != "" {
		return value
	}
	return fallback
}

func aliyunSLSPaging(input map[string]any, offsetKey string, offsetDefault int, sizeKey string, sizeDefault, maxSize int) (int, int, error) {
	offset, err := aliyunSLSOptionalNonNegative(input, offsetKey, offsetDefault)
	if err != nil {
		return 0, 0, err
	}
	size, err := aliyunSLSOptionalBounded(input, sizeKey, sizeDefault, 1, maxSize)
	if err != nil {
		return 0, 0, err
	}
	return offset, size, nil
}

func aliyunSLSOptionalNonNegative(input map[string]any, name string, def int) (int, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return def, nil
	}
	n, ok := providers.ProviderInteger(value)
	if !ok || n < 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", name)
	}
	return n, nil
}

func aliyunSLSOptionalBounded(input map[string]any, name string, def, min, max int) (int, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return def, nil
	}
	n, ok := providers.ProviderInteger(value)
	if !ok || n < min || n > max {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer between %d and %d.", name, min, max)
	}
	return n, nil
}

func aliyunSLSTimeRange(input map[string]any) (int64, int64, error) {
	from, ok, err := providers.ProviderOptionalNumber(input, "from")
	if err != nil || !ok || from < 0 || from != float64(int64(from)) {
		return 0, 0, contract.Errorf(contract.ErrInvalidInput, "from must be a non-negative Unix timestamp.")
	}
	to, ok, err := providers.ProviderOptionalNumber(input, "to")
	if err != nil || !ok || to <= from || to != float64(int64(to)) {
		return 0, 0, contract.Errorf(contract.ErrInvalidInput, "to must be a Unix timestamp greater than from.")
	}
	return int64(from), int64(to), nil
}

func aliyunSLSPageSlice[T any](items []T, offset, size int) []T {
	if offset >= len(items) {
		return []T{}
	}
	end := offset + size
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end]
}

func aliyunSLSFailureStatus(err error) int {
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) {
		return runtimeError.Status
	}
	return http.StatusBadGateway
}

func aliyunSLSValue(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}
