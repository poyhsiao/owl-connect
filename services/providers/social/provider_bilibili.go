package social

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

const (
	bilibiliAPIBaseURL  = "https://member.bilibili.com"
	bilibiliAPIBasePath = "/arcopen/fn"
)

var bilibiliCredentialCodes = map[int64]bool{-101: true, 127000: true, 127001: true, 127002: true, 127004: true}
var bilibiliPermissionCodes = map[int64]bool{123001: true, 127005: true, 127006: true, 127007: true, 127011: true, 127304: true, 127305: true}
var bilibiliRateLimitCodes = map[int64]bool{127009: true, 127306: true}
var bilibiliInputCodes = map[int64]bool{
	4000: true, 123003: true, 123004: true, 123005: true, 123008: true, 123009: true, 123010: true,
	123012: true, 123013: true, 123014: true, 123015: true, 123016: true, 123017: true, 123018: true,
	123024: true, 123029: true, 123030: true, 123038: true, 123040: true, 123041: true, 129000: true,
	129001: true, 129002: true, 129003: true, 129004: true, 129005: true, 129006: true, 129009: true,
	129010: true, 129012: true, 129015: true, 129018: true,
}

var bilibiliRequired = map[string][]string{
	"bilibili.create_anthology":         {"name"},
	"bilibili.delete_anthology":         {"anthologyId"},
	"bilibili.delete_archive":           {"resourceId"},
	"bilibili.edit_anthology":           {"anthologyId"},
	"bilibili.edit_archive":             {"resourceId"},
	"bilibili.edit_article":             {"articleId"},
	"bilibili.get_anthology":            {"anthologyId"},
	"bilibili.get_archive":              {"resourceId"},
	"bilibili.get_archive_stat":         {"resourceId"},
	"bilibili.get_article":              {"articleId"},
	"bilibili.get_article_card_snippet": {"resourceId"},
	"bilibili.submit_article":           {"title", "categoryId", "templateId", "summary", "content"},
	"bilibili.upload_article_image":     {"file"},
	"bilibili.upload_video":             {"file", "title", "tid", "tag", "copyright"},
}

type bilibiliRoute struct {
	Method     string
	Path       string
	Query      []string
	QueryMap   map[string]string
	FixedQuery map[string]string
	Body       []string
	BodyMap    map[string]string
	FixedBody  map[string]any
}

var bilibiliRoutes = map[string]bilibiliRoute{
	"bilibili.get_user_info":            {Method: "GET", Path: "/user/account/info"},
	"bilibili.get_user_union_id":        {Method: "POST_FORM", Path: "/user/account/union_id"},
	"bilibili.get_user_scopes":          {Method: "GET", Path: "/user/account/scopes"},
	"bilibili.get_user_stat":            {Method: "GET", Path: "/data/user/stat"},
	"bilibili.list_archive_types":       {Method: "GET", Path: "/archive/type/list"},
	"bilibili.list_archives":            {Method: "GET", Path: "/archive/viewlist", Query: []string{"pn", "ps", "status"}},
	"bilibili.get_archive":              {Method: "GET", Path: "/archive/view", QueryMap: map[string]string{"resource_id": "resourceId"}},
	"bilibili.delete_archive":           {Method: "POST", Path: "/archive/delete", BodyMap: map[string]string{"resource_id": "resourceId"}},
	"bilibili.get_archive_stat":         {Method: "GET", Path: "/data/arc/stat", QueryMap: map[string]string{"resource_id": "resourceId"}},
	"bilibili.get_archive_inc_stats":    {Method: "GET", Path: "/data/arc/inc-stats"},
	"bilibili.list_article_categories":  {Method: "GET", Path: "/article/categories"},
	"bilibili.delete_articles":          {Method: "POST_FORM", Path: "/article/delete"},
	"bilibili.get_article":              {Method: "GET", Path: "/article/detail", QueryMap: map[string]string{"id": "articleId"}},
	"bilibili.list_articles":            {Method: "GET", Path: "/article/list", Query: []string{"pn", "ps", "sort", "group"}, QueryMap: map[string]string{"category": "categoryId"}},
	"bilibili.get_article_card_snippet": {Method: "GET", Path: "/article/card", QueryMap: map[string]string{"resource_id": "resourceId"}},
	"bilibili.create_anthology":         {Method: "POST_FORM", Path: "/article/anthology/add"},
	"bilibili.delete_anthology":         {Method: "POST_FORM", Path: "/article/anthology/delete"},
	"bilibili.list_anthologies":         {Method: "GET", Path: "/article/anthology/list"},
	"bilibili.get_anthology":            {Method: "GET", Path: "/article/anthology/detail", QueryMap: map[string]string{"id": "anthologyId"}},
	"bilibili.set_anthology_articles":   {Method: "POST_FORM", Path: "/article/belong"},
	"bilibili.get_article_stats":        {Method: "GET", Path: "/data/art/stat", QueryMap: map[string]string{"ids": "articleIds"}},
	"bilibili.get_article_inc_stats":    {Method: "GET", Path: "/data/art/inc-stats"},
}

type bilibiliExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBilibiliExecutor() *bilibiliExecutor {
	return &bilibiliExecutor{client: http.DefaultClient, baseURL: bilibiliAPIBaseURL}
}

func (e *bilibiliExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	token, clientID, appSecret, err := bilibiliCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range bilibiliRequired[req.ActionID] {
		value, ok := input[field]
		if !ok || value == nil || strings.TrimSpace(bilibiliString(value)) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}
	if err := bilibiliValidate(req.ActionID, input); err != nil {
		return nil, err
	}

	var out any
	switch req.ActionID {
	case "bilibili.upload_video", "bilibili.upload_article_image":
		return nil, contract.Errorf(contract.ErrProviderRequest, "bilibili media upload actions require local transit file storage")
	case "bilibili.edit_archive":
		out, err = e.editArchive(ctx, token, clientID, appSecret, input)
	case "bilibili.submit_article":
		out, err = e.submitArticle(ctx, token, clientID, appSecret, input)
	case "bilibili.edit_article":
		out, err = e.editArticle(ctx, token, clientID, appSecret, input)
	case "bilibili.edit_anthology":
		out, err = e.editAnthology(ctx, token, clientID, appSecret, input)
	default:
		route, known := bilibiliRoutes[req.ActionID]
		if !known {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		out, err = e.callRoute(ctx, token, clientID, appSecret, route, input)
	}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, appSecret)
	}

	return out, nil
}

func bilibiliCredential(credentials string) (token, clientID, appSecret string, err error) {
	var record struct {
		AccessToken      string         `json:"accessToken"`
		AccessTokenSnake string         `json:"access_token"`
		Metadata         map[string]any `json:"metadata"`
		Values           map[string]any `json:"values"`
	}
	if strings.TrimSpace(credentials) == "" {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "Connect Bilibili with OAuth first.")
	}
	if err := json.Unmarshal([]byte(credentials), &record); err != nil {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Bilibili Connection credential must be a JSON object.")
	}
	token = strings.TrimSpace(record.AccessToken)
	if token == "" {
		token = strings.TrimSpace(record.AccessTokenSnake)
	}
	if token == "" {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Bilibili Connection credential needs an accessToken.")
	}
	merged := map[string]any{}
	for key, value := range record.Metadata {
		merged[key] = value
	}
	for key, value := range record.Values {
		merged[key] = value
	}
	clientID, _ = merged["oauthClientId"].(string)
	secretExtra := bilibiliObject(merged["oauthClientSecretExtra"])
	if secretExtra != nil {
		appSecret, _ = secretExtra["appSecret"].(string)
	}
	if text, ok := merged["oauthClientSecretExtra"].(string); ok && appSecret == "" {
		var decoded map[string]any
		if json.Unmarshal([]byte(text), &decoded) == nil {
			appSecret, _ = decoded["appSecret"].(string)
		}
	}
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(appSecret) == "" {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "Bilibili OAuth client is missing clientId or appSecret.")
	}
	return token, clientID, appSecret, nil
}

func (e *bilibiliExecutor) callRoute(
	ctx context.Context, token, clientID, appSecret string, route bilibiliRoute, input map[string]any,
) (any, error) {
	var body any
	var bodyString, contentType string
	if route.Method == "POST_FORM" {
		form := map[string]string{}
		switch route.Path {
		case "/article/delete":
			ids, err := bilibiliArticleIDs(input["articleIds"], false)
			if err != nil {
				return nil, err
			}
			form["ids"] = strings.Join(ids, ",")
		case "/article/anthology/add":
			form["name"] = bilibiliInputStringValue(input, "name")
			form["summary"] = bilibiliInputStringValue(input, "summary")
			form["image_url"] = bilibiliInputStringValue(input, "imageUrl")
		case "/article/anthology/delete":
			form["id"] = bilibiliInputStringValue(input, "anthologyId")
		case "/article/belong":
			ids, err := bilibiliArticleIDs(input["articleIds"], true)
			if err != nil {
				return nil, err
			}
			form["list_id"] = bilibiliInputStringValue(input, "anthologyId")
			form["article_ids"] = strings.Join(ids, ",")
		}
		values := url.Values{}
		for key, value := range form {
			if value != "" {
				values.Set(key, value)
			}
		}
		bodyString = values.Encode()
		contentType = "application/x-www-form-urlencoded"
	} else if route.Method == "POST" {
		payload := map[string]any{}
		for key, value := range route.FixedBody {
			payload[key] = value
		}
		for _, key := range route.Body {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		for key, field := range route.BodyMap {
			if value, ok := input[field]; ok && value != nil {
				payload[key] = value
			}
		}
		if len(payload) > 0 {
			encoded, err := json.Marshal(payload)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "input must be JSON-serializable.")
			}
			bodyString = string(encoded)
			body = payload
			contentType = "application/json"
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + bilibiliAPIBasePath + route.Path
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, field := range route.Query {
		if value, ok := input[field]; ok && value != nil {
			query.Set(field, bilibiliString(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, bilibiliString(value))
		}
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "POST_FORM" {
		method = http.MethodPost
	} else if method == "" {
		method = http.MethodGet
	}
	headers := bilibiliSignedHeaders(clientID, appSecret, token, bodyString)
	if contentType != "" {
		headers["content-type"] = contentType
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, RawBody: bodyString, Body: body,
	})
	if err != nil {
		return nil, err
	}
	return bilibiliEnvelope(raw, status, route.Path)
}

func (e *bilibiliExecutor) editArchive(
	ctx context.Context, token, clientID, appSecret string, input map[string]any,
) (any, error) {
	if !bilibiliHasAny(input, "title", "tid", "coverUrl", "desc", "noReprint") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one field to edit: title, tid, coverUrl, desc, noReprint.")
	}
	resourceID := bilibiliInputStringValue(input, "resourceId")
	current, err := e.callRoute(ctx, token, clientID, appSecret, bilibiliRoutes["bilibili.get_archive"], input)
	if err != nil {
		return nil, err
	}
	currentRecord := bilibiliObject(current)
	if currentRecord == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bilibili archive view returned invalid JSON.")
	}
	title := bilibiliStringOr(input["title"], currentRecord["title"])
	tid := bilibiliNumberOr(input["tid"], currentRecord["tid"])
	if title == "" || tid == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "title and tid are required when the current archive does not provide them.")
	}
	noReprint := bilibiliBoolValue(input["noReprint"])
	body := map[string]any{
		"resource_id": resourceID,
		"title":       title,
		"tid":         tid,
		"cover":       bilibiliStringOr(input["coverUrl"], currentRecord["cover"]),
		"desc":        bilibiliStringOr(input["desc"], currentRecord["desc"]),
	}
	if noReprint != nil {
		if *noReprint {
			body["no_reprint"] = 1
		} else {
			body["no_reprint"] = 0
		}
	} else if currentRecord["no_reprint"] != nil {
		body["no_reprint"] = currentRecord["no_reprint"]
	}
	encoded, _ := json.Marshal(body)
	_, _, err = e.signedJSON(ctx, token, clientID, appSecret, "/archive/edit", nil, string(encoded))
	if err != nil {
		return nil, err
	}
	return map[string]any{"resourceId": resourceID}, nil
}

func (e *bilibiliExecutor) submitArticle(
	ctx context.Context, token, clientID, appSecret string, input map[string]any,
) (any, error) {
	fields, err := bilibiliArticleForm(input, nil)
	if err != nil {
		return nil, err
	}
	data, err := e.signedForm(ctx, token, clientID, appSecret, "/article/add", fields)
	if err != nil {
		return nil, err
	}
	record := bilibiliObject(data)
	if record == nil || bilibiliNumber(record["id"]) == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bilibili article submit returned invalid JSON.")
	}
	return map[string]any{"articleId": bilibiliJSONNumber(record["id"])}, nil
}

func (e *bilibiliExecutor) editArticle(
	ctx context.Context, token, clientID, appSecret string, input map[string]any,
) (any, error) {
	if !bilibiliHasAny(input, "title", "categoryId", "templateId", "summary", "content",
		"bannerUrl", "original", "imageUrls", "tags", "anthologyId", "upClosedReply", "topVideoBvid") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one field to edit.")
	}
	if bilibiliInputStringValue(input, "bannerUrl") != "" && bilibiliInputStringValue(input, "topVideoBvid") != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "bannerUrl and topVideoBvid are mutually exclusive.")
	}
	articleID := bilibiliInputStringValue(input, "articleId")
	current, err := e.callRoute(ctx, token, clientID, appSecret, bilibiliRoutes["bilibili.get_article"], input)
	if err != nil {
		return nil, err
	}
	fields, err := bilibiliArticleForm(input, bilibiliObject(current))
	if err != nil {
		return nil, err
	}
	fields["id"] = articleID
	if _, err := e.signedForm(ctx, token, clientID, appSecret, "/article/edit", fields); err != nil {
		return nil, err
	}
	return map[string]any{"articleId": bilibiliJSONNumber(input["articleId"])}, nil
}

func (e *bilibiliExecutor) editAnthology(
	ctx context.Context, token, clientID, appSecret string, input map[string]any,
) (any, error) {
	if !bilibiliHasAny(input, "name", "summary", "imageUrl") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one field to edit: name, summary, imageUrl.")
	}
	anthologyID := bilibiliInputStringValue(input, "anthologyId")
	current, err := e.callRoute(ctx, token, clientID, appSecret, bilibiliRoutes["bilibili.get_anthology"], input)
	if err != nil {
		return nil, err
	}
	currentRecord := bilibiliObject(current)
	anthology := bilibiliObject(currentRecord["list"])
	if anthology == nil {
		anthology = currentRecord
	}
	name := bilibiliStringOr(input["name"], anthology["name"])
	if name == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "name is required when the current anthology does not provide it.")
	}
	fields := map[string]string{
		"list_id":   anthologyID,
		"name":      name,
		"summary":   bilibiliStringOr(input["summary"], anthology["summary"]),
		"image_url": bilibiliStringOr(input["imageUrl"], anthology["image_url"]),
	}
	if _, err := e.signedForm(ctx, token, clientID, appSecret, "/article/anthology/edit", fields); err != nil {
		return nil, err
	}
	return map[string]any{"anthologyId": bilibiliNumber(input["anthologyId"])}, nil
}

func (e *bilibiliExecutor) signedJSON(
	ctx context.Context, token, clientID, appSecret, apiPath string, query url.Values, bodyString string,
) (any, int, error) {
	target := strings.TrimRight(e.baseURL, "/") + bilibiliAPIBasePath + apiPath
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := bilibiliSignedHeaders(clientID, appSecret, token, bodyString)
	headers["content-type"] = "application/json"
	method := http.MethodGet
	var body any
	if bodyString != "" {
		method = http.MethodPost
		body = json.RawMessage(bodyString)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, RawBody: bodyString, Body: body,
	})
	if err != nil {
		return nil, status, err
	}
	data, err := bilibiliEnvelope(raw, status, apiPath)
	return data, status, err
}

func (e *bilibiliExecutor) signedForm(
	ctx context.Context, token, clientID, appSecret, apiPath string, fields map[string]string,
) (any, error) {
	values := url.Values{}
	for key, value := range fields {
		if value != "" {
			values.Set(key, value)
		}
	}
	// Per Bilibili's signing rules, form bodies sign the MD5 of the empty string.
	headers := bilibiliSignedHeaders(clientID, appSecret, token, "")
	headers["content-type"] = "application/x-www-form-urlencoded"
	target := strings.TrimRight(e.baseURL, "/") + bilibiliAPIBasePath + apiPath
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: target, Headers: headers, RawBody: values.Encode(), Form: values,
	})
	if err != nil {
		return nil, err
	}
	return bilibiliEnvelope(raw, status, apiPath)
}

func bilibiliSignedHeaders(clientID, appSecret, accessToken, body string) map[string]string {
	sum := md5.Sum([]byte(body))
	contentMD5 := hex.EncodeToString(sum[:])
	nonceBytes := make([]byte, 16)
	_, _ = rand.Read(nonceBytes)
	nonceBytes[6] = (nonceBytes[6] & 0x0f) | 0x40
	nonceBytes[8] = (nonceBytes[8] & 0x3f) | 0x80
	nonce := fmt.Sprintf("%x-%x-%x-%x-%x", nonceBytes[0:4], nonceBytes[4:6], nonceBytes[6:8], nonceBytes[8:10], nonceBytes[10:16])
	lines := []string{
		"x-bili-accesskeyid:" + clientID,
		"x-bili-content-md5:" + contentMD5,
		"x-bili-signature-method:HMAC-SHA256",
		"x-bili-signature-nonce:" + nonce,
		"x-bili-signature-version:2.0",
		"x-bili-timestamp:" + strconv.FormatInt(time.Now().Unix(), 10),
	}
	sort.Strings(lines)
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write([]byte(strings.Join(lines, "\n")))
	return map[string]string{
		"accept":                   "application/json",
		"access-token":             accessToken,
		"authorization":            hex.EncodeToString(mac.Sum(nil)),
		"x-bili-accesskeyid":       clientID,
		"x-bili-content-md5":       contentMD5,
		"x-bili-signature-method":  "HMAC-SHA256",
		"x-bili-signature-nonce":   nonce,
		"x-bili-signature-version": "2.0",
		"x-bili-timestamp":         lines[len(lines)-1][strings.Index(lines[len(lines)-1], ":")+1:],
	}
}

func bilibiliEnvelope(raw []byte, status int, label string) (any, error) {
	payload, err := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error_description", "detail")
		if status >= 500 {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bilibili %s returned invalid JSON.", label)
	}
	envelope := bilibiliObject(payload)
	if envelope == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bilibili %s returned invalid JSON.", label)
	}
	code := bilibiliNumber(envelope["code"])
	message, _ := envelope["message"].(string)
	if code != nil && *code == 0 {
		return envelope["data"], nil
	}
	codeValue := int64(0)
	if code != nil {
		codeValue = int64(*code)
	}
	if message == "" {
		message = "bilibili request failed"
	}
	if bilibiliCredentialCodes[codeValue] {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Bilibili credential expired or invalid (code %d): %s", codeValue, message)
	}
	if bilibiliRateLimitCodes[codeValue] {
		return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if bilibiliPermissionCodes[codeValue] {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if bilibiliInputCodes[codeValue] {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
}

func bilibiliValidate(action string, input map[string]any) error {
	switch action {
	case "bilibili.delete_articles", "bilibili.get_article_stats":
		if _, err := bilibiliArticleIDs(input["articleIds"], false); err != nil {
			return err
		}
	case "bilibili.set_anthology_articles":
		if _, err := bilibiliArticleIDs(input["articleIds"], true); err != nil {
			return err
		}
	case "bilibili.submit_article", "bilibili.edit_article":
		if bilibiliInputStringValue(input, "bannerUrl") != "" && bilibiliInputStringValue(input, "topVideoBvid") != "" {
			return contract.Errorf(contract.ErrInvalidInput, "bannerUrl and topVideoBvid are mutually exclusive.")
		}
		if urls, ok := input["imageUrls"].([]any); ok && len(urls) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "imageUrls must be a non-empty array of Bilibili-hosted image URLs.")
		}
	}
	return nil
}

func bilibiliArticleForm(input map[string]any, current map[string]any) (map[string]string, error) {
	fields := map[string]string{}
	if current != nil {
		for _, key := range []string{"title", "category", "template_id", "summary", "content", "banner_url",
			"original", "image_urls", "tags", "list_id", "top_video_bvid"} {
			fields[key] = bilibiliString(current[key])
		}
	}
	fields["title"] = bilibiliStringOr(input["title"], fields["title"])
	if fields["title"] == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "title is required.")
	}
	for target, source := range map[string]string{
		"category": "categoryId", "template_id": "templateId", "summary": "summary", "content": "content",
	} {
		if value, ok := input[source]; ok && value != nil {
			fields[target] = bilibiliString(value)
		}
	}
	if fields["category"] == "" || fields["template_id"] == "" || fields["summary"] == "" || fields["content"] == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "categoryId, templateId, summary and content are required.")
	}
	if value := bilibiliInputStringValue(input, "bannerUrl"); value != "" {
		fields["banner_url"] = value
		fields["top_video_bvid"] = ""
	} else if value := bilibiliInputStringValue(input, "topVideoBvid"); value != "" {
		fields["top_video_bvid"] = value
		fields["banner_url"] = ""
	}
	if original := bilibiliBoolValue(input["original"]); original != nil {
		if *original {
			fields["original"] = "1"
		} else {
			fields["original"] = "0"
		}
	}
	if urls, ok := input["imageUrls"].([]any); ok && len(urls) > 0 {
		parts := make([]string, 0, len(urls))
		for _, item := range urls {
			parts = append(parts, bilibiliString(item))
		}
		fields["image_urls"] = strings.Join(parts, ",")
	}
	if value := bilibiliInputStringValue(input, "tags"); value != "" {
		fields["tags"] = value
	}
	if value, ok := input["anthologyId"]; ok && value != nil {
		fields["list_id"] = bilibiliString(value)
	}
	if closed := bilibiliBoolValue(input["upClosedReply"]); closed != nil {
		if *closed {
			fields["up_closed_reply"] = "1"
		} else {
			fields["up_closed_reply"] = "0"
		}
	}
	return fields, nil
}

func bilibiliArticleIDs(value any, allowEmpty bool) ([]string, error) {
	items, ok := value.([]any)
	if !ok && value != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "articleIds must be an array of article ids.")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		number := bilibiliNumber(item)
		if number == nil || *number <= 0 || *number != float64(int64(*number)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "articleIds must contain positive integers.")
		}
		ids = append(ids, strconv.FormatInt(int64(*number), 10))
	}
	if len(ids) == 0 && !allowEmpty {
		return nil, contract.Errorf(contract.ErrInvalidInput, "articleIds must be a non-empty array of article ids.")
	}
	return ids, nil
}

func bilibiliObject(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func bilibiliNumber(value any) *float64 {
	switch typed := value.(type) {
	case float64:
		return &typed
	case int:
		number := float64(typed)
		return &number
	case int64:
		number := float64(typed)
		return &number
	case json.Number:
		number, err := typed.Float64()
		if err == nil {
			return &number
		}
	case string:
		number, err := strconv.ParseFloat(typed, 64)
		if err == nil {
			return &number
		}
	}
	return nil
}

func bilibiliString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(encoded)
	}
}

func bilibiliStringOr(value, fallback any) string {
	if value == nil {
		return bilibiliString(fallback)
	}
	return bilibiliString(value)
}

func bilibiliNumberOr(value, fallback any) any {
	if value == nil {
		return fallback
	}
	return value
}

func bilibiliJSONNumber(value any) any {
	number := bilibiliNumber(value)
	if number == nil {
		return nil
	}
	if *number == float64(int64(*number)) {
		return int64(*number)
	}
	return *number
}

func bilibiliInputStringValue(input map[string]any, field string) string {
	return bilibiliString(input[field])
}

func bilibiliBoolValue(value any) *bool {
	switch typed := value.(type) {
	case bool:
		return &typed
	case float64:
		yes := typed != 0
		return &yes
	case string:
		if typed == "1" || strings.EqualFold(typed, "true") {
			yes := true
			return &yes
		}
		if typed == "0" || strings.EqualFold(typed, "false") {
			no := false
			return &no
		}
	}
	return nil
}

func bilibiliHasAny(input map[string]any, fields ...string) bool {
	for _, field := range fields {
		if input[field] != nil {
			return true
		}
	}
	return false
}
