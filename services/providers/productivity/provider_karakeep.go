package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const karakeepDefaultInstanceURL = "https://cloud.karakeep.app"

type karakeepRoute struct {
	method   string
	path     string
	ids      []string
	query    []string
	body     []string
	success  string
	kind     string
	expected []string
}

var karakeepEnums = map[string][]string{
	"assetType":     {"image", "pdf", "screenshot", "assetScreenshot", "precrawledArchive", "bannerImage", "video", "userUploaded"},
	"crawlPriority": {"low", "normal"}, "source": {"api", "web", "cli", "mobile", "extension", "singlefile", "rss", "import"},
	"role": {"user", "admin"}, "crawlStatus": {"success", "failure", "pending", "all"}, "status": {"success", "failure", "pending", "all"},
	"color": {"yellow", "red", "green", "blue"}, "format": {"markdown", "text"}, "sortOrder": {"asc", "desc", "relevance"},
	"sort": {"name", "usage", "relevance"}, "attachedBy": {"ai", "human", "none"}, "searchMode": {"fts", "semantic", "hybrid"},
}

var karakeepBookmarkUpdatableFields = []string{
	"archived", "favourited", "summary", "note", "title", "createdAt", "url", "description",
	"author", "publisher", "datePublished", "dateModified", "text", "assetContent",
}

var karakeepRoutes = map[string]karakeepRoute{
	"admin_update_user": {method: "PUT", path: "/admin/users/{userId}", ids: []string{"userId"},
		body: []string{"role", "bookmarkQuota", "storageQuota", "browserCrawlingEnabled"}, kind: "update"},
	"admin_trigger_recrawl": {method: "POST", path: "/admin/jobs/trigger/recrawl",
		body: []string{"crawlStatus", "runInference", "modifiedWithinSeconds"}, expected: []string{"crawlStatus"}},
	"admin_trigger_reindex": {method: "POST", path: "/admin/jobs/trigger/reindex", body: []string{"modifiedWithinSeconds"}},
	"admin_trigger_inference": {method: "POST", path: "/admin/jobs/trigger/inference",
		body: []string{"type", "crawlStatus", "modifiedWithinSeconds"}, expected: []string{"type"}},
	"get_asset_signed_url":       {path: "/assets/{assetId}/signed-url", ids: []string{"assetId"}},
	"list_backups":               {path: "/backups"},
	"create_backup":              {method: "POST", path: "/backups"},
	"get_backup":                 {path: "/backups/{backupId}", ids: []string{"backupId"}},
	"delete_backup":              {method: "DELETE", path: "/backups/{backupId}", ids: []string{"backupId"}, success: "backupId"},
	"list_bookmarks":             {path: "/bookmarks", query: []string{"archived", "favourited", "sortOrder", "limit", "cursor", "includeContent"}, expected: []string{"sortOrder"}},
	"create_bookmark":            {method: "POST", path: "/bookmarks", kind: "createBookmark", expected: []string{"type", "assetType", "crawlPriority", "source"}},
	"search_bookmarks":           {path: "/bookmarks/search", query: []string{"q", "searchMode", "sortOrder", "limit", "cursor", "includeContent"}, expected: []string{"q", "searchMode", "sortOrder"}},
	"check_bookmark_url":         {path: "/bookmarks/check-url", query: []string{"url"}, kind: "checkURL", expected: []string{"url"}},
	"get_bookmark":               {path: "/bookmarks/{bookmarkId}", ids: []string{"bookmarkId"}, query: []string{"includeContent"}},
	"update_bookmark":            {method: "PATCH", path: "/bookmarks/{bookmarkId}", ids: []string{"bookmarkId"}, body: karakeepBookmarkUpdatableFields, kind: "update"},
	"delete_bookmark":            {method: "DELETE", path: "/bookmarks/{bookmarkId}", ids: []string{"bookmarkId"}, success: "bookmarkId"},
	"get_bookmark_content":       {path: "/bookmarks/{bookmarkId}/content", ids: []string{"bookmarkId"}, query: []string{"format", "maxChars", "cursor"}, kind: "page", expected: []string{"format"}},
	"summarize_bookmark":         {method: "POST", path: "/bookmarks/{bookmarkId}/summarize", ids: []string{"bookmarkId"}, kind: "summarize"},
	"attach_tags_to_bookmark":    {method: "POST", path: "/bookmarks/{bookmarkId}/tags", ids: []string{"bookmarkId"}, kind: "attachTags"},
	"detach_tags_to_bookmark":    {method: "DELETE", path: "/bookmarks/{bookmarkId}/tags", ids: []string{"bookmarkId"}, kind: "detachTags"},
	"get_bookmark_lists":         {path: "/bookmarks/{bookmarkId}/lists", ids: []string{"bookmarkId"}},
	"get_bookmark_highlights":    {path: "/bookmarks/{bookmarkId}/highlights", ids: []string{"bookmarkId"}},
	"attach_asset_to_bookmark":   {method: "POST", path: "/bookmarks/{bookmarkId}/assets", ids: []string{"bookmarkId"}, kind: "attachAsset", expected: []string{"assetType"}},
	"replace_asset_on_bookmark":  {method: "PUT", path: "/bookmarks/{bookmarkId}/assets/{assetId}", ids: []string{"bookmarkId", "assetId"}, kind: "replaceAsset"},
	"detach_asset_from_bookmark": {method: "DELETE", path: "/bookmarks/{bookmarkId}/assets/{assetId}", ids: []string{"bookmarkId", "assetId"}, kind: "detachAsset"},
	"list_feeds":                 {path: "/feeds"},
	"create_feed":                {method: "POST", path: "/feeds", body: []string{"name", "url", "enabled", "importTags"}},
	"get_feed":                   {path: "/feeds/{feedId}", ids: []string{"feedId"}},
	"update_feed":                {method: "PATCH", path: "/feeds/{feedId}", ids: []string{"feedId"}, body: []string{"name", "url", "enabled", "importTags"}, kind: "update"},
	"delete_feed":                {method: "DELETE", path: "/feeds/{feedId}", ids: []string{"feedId"}, success: "feedId"},
	"fetch_feed_now":             {method: "POST", path: "/feeds/{feedId}/fetch", ids: []string{"feedId"}, success: "feedId"},
	"list_highlights":            {path: "/highlights", query: []string{"limit", "cursor"}, kind: "page"},
	"create_highlight":           {method: "POST", path: "/highlights", kind: "createHighlight", expected: []string{"color"}},
	"get_highlight":              {path: "/highlights/{highlightId}", ids: []string{"highlightId"}},
	"update_highlight":           {method: "PATCH", path: "/highlights/{highlightId}", ids: []string{"highlightId"}, body: []string{"color", "note"}, kind: "update", expected: []string{"color"}},
	"delete_highlight":           {method: "DELETE", path: "/highlights/{highlightId}", ids: []string{"highlightId"}},
	"list_lists":                 {path: "/lists"},
	"create_list":                {method: "POST", path: "/lists", body: []string{"name", "description", "icon", "type", "query", "parentId"}, expected: []string{"type"}},
	"get_list":                   {path: "/lists/{listId}", ids: []string{"listId"}},
	"update_list":                {method: "PATCH", path: "/lists/{listId}", ids: []string{"listId"}, body: []string{"name", "description", "icon", "parentId", "query", "public"}, kind: "update"},
	"delete_list":                {method: "DELETE", path: "/lists/{listId}", ids: []string{"listId"}, success: "listId"},
	"get_list_bookmarks":         {path: "/lists/{listId}/bookmarks", ids: []string{"listId"}, query: []string{"sortOrder", "limit", "cursor", "includeContent"}, kind: "page", expected: []string{"sortOrder"}},
	"add_bookmark_to_list":       {method: "PUT", path: "/lists/{listId}/bookmarks/{bookmarkId}", ids: []string{"listId", "bookmarkId"}, success: "listId"},
	"remove_bookmark_from_list":  {method: "DELETE", path: "/lists/{listId}/bookmarks/{bookmarkId}", ids: []string{"listId", "bookmarkId"}, success: "listId"},
	"list_tags":                  {path: "/tags", query: []string{"nameContains", "sort", "attachedBy", "cursor", "limit"}, kind: "page", expected: []string{"sort", "attachedBy"}},
	"create_tag":                 {method: "POST", path: "/tags", body: []string{"name"}},
	"get_tag":                    {path: "/tags/{tagId}", ids: []string{"tagId"}},
	"update_tag":                 {method: "PATCH", path: "/tags/{tagId}", ids: []string{"tagId"}, body: []string{"name"}, kind: "update"},
	"delete_tag":                 {method: "DELETE", path: "/tags/{tagId}", ids: []string{"tagId"}, success: "tagId"},
	"get_tag_bookmarks":          {path: "/tags/{tagId}/bookmarks", ids: []string{"tagId"}, query: []string{"sortOrder", "limit", "cursor", "includeContent"}, kind: "page", expected: []string{"sortOrder"}},
	"get_current_user":           {path: "/users/me"},
	"get_current_user_stats":     {path: "/users/me/stats"},
}

// KarakeepExecutor implements the Karakeep bookmark, asset and admin API actions.
type KarakeepExecutor struct {
	Client  *http.Client
	BaseURL string
	upload  providers.TransitUploader
}

func NewKarakeepExecutor(upload providers.TransitUploader) *KarakeepExecutor {
	return &KarakeepExecutor{Client: http.DefaultClient, BaseURL: karakeepDefaultInstanceURL, upload: upload}
}

func (e *KarakeepExecutor) baseURL(credentials string) (string, error) {
	if strings.TrimSpace(e.BaseURL) != "" {
		return strings.TrimRight(e.BaseURL, "/") + "/", nil
	}
	var credential struct {
		InstanceURL string `json:"instanceUrl"`
	}
	_ = json.Unmarshal([]byte(credentials), &credential)
	raw := strings.TrimSpace(credential.InstanceURL)
	if raw == "" {
		return karakeepDefaultInstanceURL + "/api/v1/", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "instanceUrl must be a valid http(s) URL without credentials, query or fragment.")
	}
	if parsed.Scheme == "http" || (parsed.Hostname() == "localhost" || strings.HasPrefix(parsed.Hostname(), "127.")) ||
		!providers.AllowPrivateNetwork() {
		if parsed.Scheme != "https" && parsed.Scheme != "http" {
			return "", contract.Errorf(contract.ErrInvalidInput, "instanceUrl must be a valid http(s) URL.")
		}
		if parsed.Hostname() == "localhost" || strings.HasPrefix(parsed.Hostname(), "127.") {
			return "", contract.Errorf(contract.ErrInvalidInput, "instanceUrl must be a public HTTP endpoint.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api/v1") {
		path += "/api/v1"
	}
	return parsed.Scheme + "://" + parsed.Host + path + "/", nil
}

func (e *KarakeepExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Karakeep", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.baseURL(req.Credentials)
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "karakeep.")
	switch action {
	case "upload_asset", "get_asset", "download_backup":
		out, err := e.fileAction(ctx, auth.HeaderValue, baseURL, action, req.Input)
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		return out, nil
	}
	route, ok := karakeepRoutes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err := karakeepValidate(route, req.Input); err != nil {
		return nil, err
	}
	path := route.path
	for _, field := range route.ids {
		value, err := providers.ProviderInputString(req.Input, field)
		if err != nil {
			return nil, err
		}
		if value == "." || value == ".." || strings.ContainsAny(value, "/\\?#") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s contains invalid path characters.", field)
		}
		path = strings.Replace(path, "{"+field+"}", url.PathEscape(value), 1)
	}
	query, body, err := karakeepBuild(route, action, req.Input)
	if err != nil {
		return nil, err
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}
	call := providers.ProviderCall{Method: method, URL: baseURL + strings.TrimLeft(path, "/"), Headers: headers}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if body != nil {
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, karakeepErrorMessage(raw)), apiKey)
	}
	out, err := karakeepResult(action, route, req.Input, payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	return out, nil
}

func karakeepValidate(route karakeepRoute, input map[string]any) error {
	if actionType, ok := input["type"].(string); ok && actionType != "" {
		allowed := []string{"link", "text", "asset", "manual", "smart", "tag", "summarize"}
		found := false
		for _, candidate := range allowed {
			if actionType == candidate {
				found = true
				break
			}
		}
		if !found {
			return contract.Errorf(contract.ErrInvalidInput, "type must be one of %s.", strings.Join(allowed, ", "))
		}
	}
	for field, allowed := range karakeepEnums {
		value, ok := input[field].(string)
		if !ok || value == "" {
			continue
		}
		found := false
		for _, candidate := range allowed {
			if value == candidate {
				found = true
				break
			}
		}
		if !found {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", field, strings.Join(allowed, ", "))
		}
	}
	for _, field := range route.expected {
		if field == "sortOrder" || field == "sort" || field == "attachedBy" || field == "searchMode" ||
			field == "crawlPriority" || field == "source" || field == "color" || field == "assetType" {
			continue
		}
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return err
		}
	}
	if route.kind == "createBookmark" {
		kind, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return err
		}
		switch kind {
		case "link":
			_, err = providers.ProviderInputString(input, "url")
		case "text":
			if _, ok := input["text"].(string); !ok {
				err = contract.Errorf(contract.ErrInvalidInput, "text is required when type is text.")
			}
		case "asset":
			if _, err = providers.ProviderInputString(input, "assetType"); err == nil {
				_, err = providers.ProviderInputString(input, "assetId")
			}
		default:
			err = contract.Errorf(contract.ErrInvalidInput, "type must be link, text, or asset.")
		}
		return err
	}
	return nil
}

func karakeepBuild(route karakeepRoute, action string, input map[string]any) (url.Values, map[string]any, error) {
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := karakeepScalar(input[key]); ok {
			query.Set(key, value)
		}
	}
	if action == "list_tags" {
		if query.Get("sort") == "relevance" && query.Get("nameContains") == "" {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "Relevance sorting requires a nameContains filter.")
		}
		if query.Has("cursor") && !query.Has("limit") {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "list_tags cursor requires the same limit that produced it.")
		}
	}
	if action == "create_list" {
		listType := providers.ProviderOptionalString(input, "type")
		if listType == "" {
			listType = "manual"
		}
		q := strings.TrimSpace(providers.ProviderOptionalString(input, "query"))
		if listType == "smart" && q == "" {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "A smart list requires a query.")
		}
		if listType == "manual" && q != "" {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "A manual list cannot have a query.")
		}
	}
	body := map[string]any{}
	switch route.kind {
	case "createBookmark":
		kind := input["type"].(string)
		variant := []string{}
		switch kind {
		case "link":
			variant = []string{"url", "precrawledArchiveId"}
		case "text":
			variant = []string{"text", "sourceUrl"}
		case "asset":
			variant = []string{"assetType", "assetId", "fileName", "sourceUrl"}
		}
		body = karakeepPick(input, append(variant, []string{
			"title", "archived", "favourited", "note", "summary", "createdAt", "crawlPriority", "source",
		}...))
		body["type"] = kind
	case "attachTags", "detachTags":
		tags, err := karakeepTagList(input["tags"])
		if err != nil {
			return nil, nil, err
		}
		body["tags"] = tags
	case "attachAsset":
		assetID, err := providers.ProviderInputString(input, "assetId")
		if err != nil {
			return nil, nil, err
		}
		assetType, err := providers.ProviderInputString(input, "assetType")
		if err != nil {
			return nil, nil, err
		}
		body = map[string]any{"id": assetID, "assetType": assetType}
	case "replaceAsset":
		assetID := providers.ProviderOptionalString(input, "assetId")
		newAssetID, err := providers.ProviderInputString(input, "newAssetId")
		if err != nil {
			return nil, nil, err
		}
		if assetID == newAssetID {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "newAssetId must be different from assetId.")
		}
		body["assetId"] = newAssetID
	case "createHighlight":
		body = karakeepPick(input, []string{"bookmarkId", "startOffset", "endOffset", "text", "note"})
		if _, ok := body["color"]; !ok {
			body["color"] = "yellow"
		}
		if input["color"] != nil {
			body["color"] = input["color"]
		}
		return query, body, nil
	default:
		body = karakeepPick(input, route.body)
		if route.kind == "update" && len(body) == 0 {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one field to update.")
		}
	}
	if len(body) == 0 {
		body = nil
	}
	return query, body, nil
}

func karakeepResult(action string, route karakeepRoute, input map[string]any, payload any) (any, error) {
	record, _ := payload.(map[string]any)
	switch route.kind {
	case "page":
		if record == nil {
			record = map[string]any{}
		}
		if _, ok := record["nextCursor"]; !ok {
			record["nextCursor"] = nil
		}
		return record, nil
	case "checkURL":
		if record == nil {
			return map[string]any{"bookmarkId": nil}, nil
		}
		return map[string]any{"bookmarkId": record["bookmarkId"]}, nil
	case "summarize":
		if record == nil {
			return map[string]any{"summary": nil, "summarizationStatus": nil}, nil
		}
		status := record["summarizationStatus"]
		if summary, ok := record["summary"].(string); ok {
			return map[string]any{"summary": summary, "summarizationStatus": status}, nil
		}
		if _, ok := record["id"].(string); ok {
			return map[string]any{"summary": nil, "summarizationStatus": status}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Karakeep summarize response missing summary.")
	case "attachTags", "detachTags":
		key := "attached"
		if route.kind == "detachTags" {
			key = "detached"
		}
		items := []any{}
		if record != nil {
			if values, ok := record[key].([]any); ok {
				items = values
			}
		}
		return map[string]any{key: items}, nil
	}
	if route.success != "" {
		if record == nil {
			record = map[string]any{}
		}
		record["success"] = true
		id := providers.ProviderOptionalString(input, route.success)
		if _, ok := record[route.success]; !ok && id != "" {
			record[route.success] = id
		}
		return record, nil
	}
	if action == "create_bookmark" {
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Karakeep response is not an object.")
		}
		record["alreadyExists"] = record["alreadyExists"] == true
		return record, nil
	}
	if record == nil {
		return map[string]any{}, nil
	}
	return record, nil
}

func (e *KarakeepExecutor) fileAction(ctx context.Context, authorization, baseURL, action string, input map[string]any) (any, error) {
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	switch action {
	case "upload_asset":
		file, ok := input["file"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file must be a base64-encoded file object.")
		}
		content := providers.ProviderOptionalString(file, "content")
		if content == "" {
			if value, ok := file["content"].(string); ok {
				content = value
			}
		}
		if content == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content must be a non-empty string.")
		}
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content must be valid base64.")
		}
		if len(decoded) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file must not be empty.")
		}
		name := providers.ProviderOptionalString(file, "name")
		if name == "" {
			name = "upload.bin"
		}
		mimeType := providers.ProviderOptionalString(file, "mimeType")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method: http.MethodPost, URL: baseURL + "assets",
			Headers: map[string]string{"Authorization": authorization},
			Multipart: &providers.MultipartBody{Parts: []providers.MultipartPart{
				{Name: "file", FileName: name, ContentType: mimeType, Content: decoded},
			}},
		})
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, karakeepErrorMessage(raw))
		}
		payload, err := providers.ProviderJSONObject(raw, "Karakeep")
		if err != nil {
			return nil, err
		}
		return payload, nil
	case "get_asset":
		assetID, err := providers.ProviderInputString(input, "assetId")
		if err != nil {
			return nil, err
		}
		return e.download(ctx, client, authorization, baseURL, "/assets/"+url.PathEscape(assetID), "asset", assetID, "application/octet-stream")
	case "download_backup":
		backupID, err := providers.ProviderInputString(input, "backupId")
		if err != nil {
			return nil, err
		}
		raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method: http.MethodGet, URL: baseURL + "backups/" + url.PathEscape(backupID),
			Headers: map[string]string{"Authorization": authorization},
		})
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, karakeepErrorMessage(raw))
		}
		backup, err := providers.ProviderJSONObject(raw, "Karakeep")
		if err != nil {
			return nil, err
		}
		if statusText := providers.ProviderOptionalString(backup, "status"); statusText == "failure" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Karakeep backup %s failed: %s", backupID, providers.ProviderOptionalString(backup, "errorMessage"))
		} else if statusText != "" && statusText != "success" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Karakeep backup %s is not ready; current status is %s.", backupID, statusText)
		}
		assetID, err := providers.ProviderInputString(backup, "assetId")
		if err != nil {
			return nil, err
		}
		out, err := e.download(ctx, client, authorization, baseURL, "/assets/"+url.PathEscape(assetID), "backup", backupID, "application/zip")
		if err != nil {
			return nil, err
		}
		record, ok := out.(map[string]any)
		if !ok {
			return out, nil
		}
		record["backupId"] = backupID
		record["assetId"] = assetID
		return record, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func (e *KarakeepExecutor) download(ctx context.Context, client *http.Client, authorization, baseURL, path, kind, id, fallbackMIME string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodGet, URL: baseURL + strings.TrimLeft(path, "/"),
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, karakeepErrorMessage(raw))
	}
	out := map[string]any{"mimeType": fallbackMIME, "sizeBytes": len(raw)}
	if e.upload != nil {
		record, err := e.upload(ctx, nil, kind+"-"+id+".bin", raw, fallbackMIME)
		if err != nil {
			return nil, err
		}
		out["file"] = map[string]any{
			"fileId": strconv.FormatInt(record.ID, 10), "downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes": record.Size, "name": record.Filename, "mimeType": fallbackMIME,
		}
	}
	return out, nil
}

func karakeepPick(input map[string]any, fields []string) map[string]any {
	body := map[string]any{}
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}
	return body
}

func karakeepScalar(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, typed != ""
	case int:
		return strconv.Itoa(typed), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(typed), true
	}
	return "", false
}

func karakeepTagList(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case string:
			if strings.TrimSpace(typed) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tags items must be non-empty.")
			}
			out = append(out, strings.TrimSpace(typed))
		case map[string]any:
			if id, ok := typed["tagId"].(string); ok && id != "" {
				out = append(out, id)
				continue
			}
			if id, ok := typed["id"].(string); ok && id != "" {
				out = append(out, id)
				continue
			}
			if name, ok := typed["name"].(string); ok && name != "" {
				out = append(out, name)
				continue
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "tags objects need a tagId, id, or name.")
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "tags items must be strings or objects.")
		}
	}
	return out, nil
}

func karakeepErrorMessage(raw []byte) string {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return ""
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		switch value := record[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return value
			}
		case map[string]any:
			if text, ok := value["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return ""
}
