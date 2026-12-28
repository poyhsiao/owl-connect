package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	weixinOAAPIURL = "https://api.weixin.qq.com"
	weixinOAIPHint = "Add this runtime's public egress IP to the official account's API IP whitelist in the 微信开发者平台 console (公众号 → 基础信息 → 开发密钥 → API IP白名单) and try again."
)

type weixinOACredential struct {
	AppID     string `json:"appId"`
	AppSecret string `json:"appSecret"`
}

type weixinOARoute struct {
	Method  string
	Path    string
	Query   map[string]string
	Body    string
	MaxDays int
	Upload  bool
	Media   bool
}

var weixinOARoutes = map[string]weixinOARoute{
	"weixin_official_account.get_api_domain_ip":        {Method: http.MethodGet, Path: "/cgi-bin/get_api_domain_ip"},
	"weixin_official_account.get_callback_ip":          {Method: http.MethodGet, Path: "/cgi-bin/getcallbackip"},
	"weixin_official_account.callback_check":           {Method: http.MethodPost, Path: "/cgi-bin/callback/check", Body: "callback_check"},
	"weixin_official_account.clear_quota":              {Method: http.MethodPost, Path: "/cgi-bin/clear_quota", Body: "clear_quota"},
	"weixin_official_account.upload_temp_media":        {Method: http.MethodPost, Path: "/cgi-bin/media/upload", Query: map[string]string{"type": "type"}, Upload: true},
	"weixin_official_account.get_temp_media":           {Method: http.MethodGet, Path: "/cgi-bin/media/get", Query: map[string]string{"media_id": "mediaId"}, Media: true},
	"weixin_official_account.upload_article_image":     {Method: http.MethodPost, Path: "/cgi-bin/media/uploadimg", Upload: true},
	"weixin_official_account.add_material":             {Method: http.MethodPost, Path: "/cgi-bin/material/add_material", Query: map[string]string{"type": "type"}, Upload: true},
	"weixin_official_account.get_material":             {Method: http.MethodPost, Path: "/cgi-bin/material/get_material", Body: "media_id", Media: true},
	"weixin_official_account.delete_material":          {Method: http.MethodPost, Path: "/cgi-bin/material/del_material", Body: "media_id"},
	"weixin_official_account.get_material_count":       {Method: http.MethodGet, Path: "/cgi-bin/material/get_materialcount"},
	"weixin_official_account.batch_get_material":       {Method: http.MethodPost, Path: "/cgi-bin/material/batchget_material", Body: "batch_material"},
	"weixin_official_account.add_draft":                {Method: http.MethodPost, Path: "/cgi-bin/draft/add", Body: "add_draft"},
	"weixin_official_account.get_draft":                {Method: http.MethodPost, Path: "/cgi-bin/draft/get", Body: "media_id"},
	"weixin_official_account.delete_draft":             {Method: http.MethodPost, Path: "/cgi-bin/draft/delete", Body: "media_id"},
	"weixin_official_account.update_draft":             {Method: http.MethodPost, Path: "/cgi-bin/draft/update", Body: "update_draft"},
	"weixin_official_account.get_draft_count":          {Method: http.MethodGet, Path: "/cgi-bin/draft/count"},
	"weixin_official_account.batch_get_draft":          {Method: http.MethodPost, Path: "/cgi-bin/draft/batchget", Body: "page"},
	"weixin_official_account.publish_draft":            {Method: http.MethodPost, Path: "/cgi-bin/freepublish/submit", Body: "media_id"},
	"weixin_official_account.get_publish_status":       {Method: http.MethodPost, Path: "/cgi-bin/freepublish/get", Body: "publish_id"},
	"weixin_official_account.delete_publish":           {Method: http.MethodPost, Path: "/cgi-bin/freepublish/delete", Body: "delete_publish"},
	"weixin_official_account.get_published_article":    {Method: http.MethodPost, Path: "/cgi-bin/freepublish/getarticle", Body: "article_id"},
	"weixin_official_account.batch_get_published":      {Method: http.MethodPost, Path: "/cgi-bin/freepublish/batchget", Body: "page"},
	"weixin_official_account.send_custom_message":      {Method: http.MethodPost, Path: "/cgi-bin/message/custom/send", Body: "custom_message"},
	"weixin_official_account.set_typing_status":        {Method: http.MethodPost, Path: "/cgi-bin/message/custom/typing", Body: "typing"},
	"weixin_official_account.send_mass_message":        {Method: http.MethodPost, Path: "/cgi-bin/message/mass/send", Body: "mass_message"},
	"weixin_official_account.send_mass_message_by_tag": {Method: http.MethodPost, Path: "/cgi-bin/message/mass/sendall", Body: "mass_message_by_tag"},
	"weixin_official_account.preview_mass_message":     {Method: http.MethodPost, Path: "/cgi-bin/message/mass/preview", Body: "preview_mass"},
	"weixin_official_account.get_mass_message_status":  {Method: http.MethodPost, Path: "/cgi-bin/message/mass/get", Body: "msg_id"},
	"weixin_official_account.delete_mass_message":      {Method: http.MethodPost, Path: "/cgi-bin/message/mass/delete", Body: "delete_mass"},
	"weixin_official_account.send_template_message":    {Method: http.MethodPost, Path: "/cgi-bin/message/template/send", Body: "template_message"},
	"weixin_official_account.add_template":             {Method: http.MethodPost, Path: "/cgi-bin/template/api_add_template", Body: "template_id_short"},
	"weixin_official_account.get_all_templates":        {Method: http.MethodGet, Path: "/cgi-bin/template/get_all_private_template"},
	"weixin_official_account.delete_template":          {Method: http.MethodPost, Path: "/cgi-bin/template/del_private_template", Body: "template_id"},
	"weixin_official_account.set_template_industry":    {Method: http.MethodPost, Path: "/cgi-bin/template/api_set_industry", Body: "template_industry"},
	"weixin_official_account.get_template_industry":    {Method: http.MethodGet, Path: "/cgi-bin/template/get_industry"},
	"weixin_official_account.get_user_summary":         {Method: http.MethodPost, Path: "/datacube/getusersummary", Body: "date_range", MaxDays: 7},
	"weixin_official_account.get_user_cumulate":        {Method: http.MethodPost, Path: "/datacube/getusercumulate", Body: "date_range", MaxDays: 7},
	"weixin_official_account.get_article_read":         {Method: http.MethodPost, Path: "/datacube/getarticleread", Body: "date_range", MaxDays: 1},
	"weixin_official_account.get_article_share":        {Method: http.MethodPost, Path: "/datacube/getarticleshare", Body: "date_range", MaxDays: 1},
	"weixin_official_account.get_biz_summary":          {Method: http.MethodPost, Path: "/datacube/getbizsummary", Body: "date_range", MaxDays: 30},
	"weixin_official_account.get_article_total_detail": {Method: http.MethodPost, Path: "/datacube/getarticletotaldetail", Body: "date_range", MaxDays: 1},
}

var weixinOADraftFields = map[string]string{
	"articleType": "article_type", "contentSourceUrl": "content_source_url",
	"thumbMediaId": "thumb_media_id", "thumbUrl": "thumb_url",
	"needOpenComment": "need_open_comment", "onlyFansCanComment": "only_fans_can_comment",
	"imageInfo": "image_info", "coverInfo": "cover_info", "productInfo": "product_info",
}

type weixinOAExecutor struct {
	client      *http.Client
	baseURL     string
	upload      providers.TransitUploader
	readTransit providers.TransitReader
	token       string
}

func NewWeixinOfficialAccountExecutor(upload providers.TransitUploader, readTransit providers.TransitReader) *weixinOAExecutor {
	return &weixinOAExecutor{client: http.DefaultClient, upload: upload, readTransit: readTransit}
}

func (e *weixinOAExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := weixinOARoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := weixinOAReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	base := e.baseURL
	if base == "" {
		base = weixinOAAPIURL
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}

	var body any
	var multipart *providers.MultipartBody
	if route.Upload {
		multipart, err = e.uploadBody(ctx, req, credential)
		if err != nil {
			return nil, err
		}
	} else if route.Body != "" {
		body, err = weixinOABuildBody(route, req.Input, credential)
		if err != nil {
			return nil, err
		}
	}

	query := url.Values{}
	for queryKey, inputKey := range route.Query {
		value, err := providers.ProviderInputString(req.Input, inputKey)
		if err != nil {
			return nil, err
		}
		query.Set(queryKey, value)
	}

	// Mint a token, call once, then force-refresh and retry exactly once on a
	// token-invalid errcode (40001, 40014, 42001).
	token, err := e.tokenFor(ctx, client, base, credential, false)
	if err != nil {
		return nil, err
	}
	raw, status, err := weixinOACall(ctx, client, base, route, token, query, body, multipart)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppSecret, token)
	}
	record, err, tokenInvalid := weixinOAResolve(raw, status)
	if tokenInvalid {
		token, err = e.tokenFor(ctx, client, base, credential, true)
		if err != nil {
			return nil, err
		}
		raw, status, err = weixinOACall(ctx, client, base, route, token, query, body, multipart)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, credential.AppSecret, token)
		}
		record, err, _ = weixinOAResolve(raw, status)
	}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppSecret, token)
	}
	if route.Media {
		mediaID, _ := req.Input["mediaId"].(string)
		if mediaID == "" {
			mediaID, _ = req.Input["media_id"].(string)
		}
		return e.mediaOutput(ctx, req, mediaID, raw), nil
	}
	delete(record, "errcode")
	delete(record, "errmsg")
	return record, nil
}

func weixinOAReadCredential(raw string) (weixinOACredential, error) {
	var credential weixinOACredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The WeChat Official Account Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The WeChat Official Account Connection credential must be a JSON object.")
	}
	credential.AppID = strings.TrimSpace(credential.AppID)
	credential.AppSecret = strings.TrimSpace(credential.AppSecret)
	if credential.AppID == "" || credential.AppSecret == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "appId and appSecret are required.")
	}
	return credential, nil
}

func (e *weixinOAExecutor) tokenFor(ctx context.Context, client *http.Client, base string, credential weixinOACredential, forceRefresh bool) (string, error) {
	if e.token != "" && !forceRefresh {
		return e.token, nil
	}
	token, err := weixinOAToken(ctx, client, base, credential, forceRefresh)
	if err != nil {
		return "", err
	}
	e.token = token
	return token, nil
}

func weixinOAToken(ctx context.Context, client *http.Client, base string, credential weixinOACredential, forceRefresh bool) (string, error) {
	body := map[string]any{
		"grant_type":    "client_credential",
		"appid":         credential.AppID,
		"secret":        credential.AppSecret,
		"force_refresh": forceRefresh,
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: base + "/cgi-bin/stable_token", RawBody: string(encoded),
		Headers: map[string]string{"content-type": "application/json"},
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, credential.AppSecret)
	}
	record, _ := providers.ProviderJSONValue(raw)
	object, _ := record.(map[string]any)
	if status >= 400 || weixinOAErrorCode(object) != 0 {
		msg := weixinOAStatusError(status, object)
		return "", providers.ProviderRedactError(msg, credential.AppSecret)
	}
	token, _ := object["access_token"].(string)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "WeChat stable_token response is missing access_token.")
	}
	return token, nil
}

func weixinOACall(ctx context.Context, client *http.Client, base string, route weixinOARoute, token string, query url.Values, body any, multipart *providers.MultipartBody) ([]byte, int, error) {
	requestURL := base + route.Path
	query.Set("access_token", token)
	requestURL += "?" + query.Encode()
	return providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: route.Method, URL: requestURL, Body: body, Multipart: multipart,
		MaxResponseBytes: 10 << 20,
		Timeout:          120 * time.Second,
	})
}

func weixinOAErrorCode(object map[string]any) int {
	if object == nil {
		return 0
	}
	code, ok := providers.ProviderInteger(object["errcode"])
	if !ok {
		return 0
	}
	return code
}

func weixinOAResolve(raw []byte, status int) (map[string]any, error, bool) {
	object, _ := providers.ProviderJSONValue(raw)
	record, _ := object.(map[string]any)
	code := weixinOAErrorCode(record)
	if code == 40001 || code == 40014 || code == 42001 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeChat access token expired."), true
	}
	if status >= 400 || (record != nil && code != 0) {
		return nil, weixinOAStatusError(status, record), false
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeChat returned an invalid JSON response."), false
	}
	return record, nil, false
}

func weixinOAStatusError(status int, record map[string]any) error {
	code := weixinOAErrorCode(record)
	errmsg, _ := record["errmsg"].(string)
	message := fmt.Sprintf("WeChat API error %d: %s", code, errmsg)
	if code == 0 {
		message = http.StatusText(status)
		if errmsg != "" {
			message = errmsg
		}
	}
	if code == 40164 {
		message += ". " + weixinOAIPHint
	}
	if status == http.StatusTooManyRequests || code == 45009 || code == 45011 {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if code >= 40000 && code < 50000 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func (e *weixinOAExecutor) uploadBody(ctx context.Context, req contract.ExecuteRequest, credential weixinOACredential) (*providers.MultipartBody, error) {
	if e.readTransit == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads are not configured.")
	}
	file, ok := req.Input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
	}
	id, err := strconv.ParseInt(providers.ProviderOptionalString(file, "fileId"), 10, 64)
	if err != nil || id < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileId must be a positive integer.")
	}
	if req.Token == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads require an execution token.")
	}
	record, content, err := e.readTransit(ctx, req.Token, id)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AppSecret)
	}
	name := providers.ProviderOptionalString(file, "name")
	if name == "" && record != nil {
		name = record.Filename
	}
	if name == "" {
		name = "media"
	}
	mime := providers.ProviderOptionalString(file, "mimeType")
	if mime == "" && record != nil && record.Mime != nil {
		mime = *record.Mime
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	parts := []providers.MultipartPart{{Name: "media", FileName: name, ContentType: mime, Content: content}}
	if req.ActionID == "weixin_official_account.add_material" {
		typ := providers.ProviderOptionalString(req.Input, "type")
		if typ == "video" {
			title, err := providers.ProviderInputString(req.Input, "title")
			if err != nil {
				return nil, err
			}
			introduction, err := providers.ProviderInputString(req.Input, "introduction")
			if err != nil {
				return nil, err
			}
			encoded, _ := json.Marshal(map[string]any{"title": title, "introduction": introduction})
			parts = append([]providers.MultipartPart{{Name: "description", Content: encoded}}, parts...)
		}
	}
	return &providers.MultipartBody{Parts: parts}, nil
}

func (e *weixinOAExecutor) mediaOutput(ctx context.Context, req contract.ExecuteRequest, mediaID string, raw []byte) map[string]any {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") {
		object, _ := providers.ProviderJSONValue(raw)
		record, _ := object.(map[string]any)
		return record
	}
	if e.upload == nil || req.Token == nil {
		return map[string]any{"mediaId": mediaID, "contentType": "application/octet-stream"}
	}
	name := providers.ProviderOptionalString(req.Input, "fileName")
	if name == "" {
		name = "wechat-" + mediaID
	}
	contentType := "application/octet-stream"
	switch {
	case len(raw) >= 8 && raw[4] == 'f' && raw[5] == 't' && raw[6] == 'y' && raw[7] == 'p':
		contentType = "video/mp4"
	case len(raw) >= 2 && raw[0] == 0x89 && raw[1] == 'P':
		contentType = "image/png"
	case len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xd8:
		contentType = "image/jpeg"
	case len(raw) >= 3 && string(raw[:3]) == "GIF":
		contentType = "image/gif"
	}
	record, err := e.upload(ctx, req.Token, name, raw, contentType)
	if err != nil {
		return map[string]any{"mediaId": mediaID, "contentType": contentType, "error": err.Error()}
	}
	return map[string]any{"mediaId": mediaID, "contentType": contentType, "file": map[string]any{
		"name": record.Filename, "mimetype": contentType,
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		"fileId":      strconv.FormatInt(record.ID, 10), "sizeBytes": record.Size,
	}}
}

func weixinOABuildBody(route weixinOARoute, input map[string]any, credential weixinOACredential) (any, error) {
	compact := func(values map[string]any) map[string]any {
		out := make(map[string]any, len(values))
		for k, v := range values {
			if v != nil {
				out[k] = v
			}
		}
		return out
	}
	requiredObject := func(name string) (map[string]any, error) {
		value, ok := input[name].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
		}
		return value, nil
	}
	offset, err := weixinOAOffset(input)
	if err != nil {
		return nil, err
	}
	count, err := weixinOACount(input)
	if err != nil {
		return nil, err
	}
	switch route.Body {
	case "callback_check":
		action := providers.ProviderOptionalString(input, "action")
		if action == "" {
			action = "all"
		}
		operator := providers.ProviderOptionalString(input, "checkOperator")
		if operator == "" {
			operator = "DEFAULT"
		}
		return map[string]any{"action": action, "check_operator": operator}, nil
	case "clear_quota":
		return map[string]any{"appid": credential.AppID}, nil
	case "media_id":
		id, err := providers.ProviderInputString(input, "mediaId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"media_id": id}, nil
	case "publish_id":
		id, err := providers.ProviderInputString(input, "publishId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"publish_id": id}, nil
	case "article_id":
		id, err := providers.ProviderInputString(input, "articleId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"article_id": id}, nil
	case "template_id":
		id, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"template_id": id}, nil
	case "template_id_short":
		id, err := providers.ProviderInputString(input, "templateIdShort")
		if err != nil {
			return nil, err
		}
		return map[string]any{"template_id_short": id}, nil
	case "batch_material":
		typ, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": typ, "offset": offset, "count": count}, nil
	case "page":
		out := map[string]any{"offset": offset, "count": count}
		if b, ok := input["noContent"].(bool); ok {
			out["no_content"] = 1
			if !b {
				out["no_content"] = 0
			}
		}
		return out, nil
	case "add_draft":
		articles, ok := input["articles"].([]any)
		if !ok || len(articles) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "articles must be a non-empty array.")
		}
		mapped := make([]any, 0, len(articles))
		for _, article := range articles {
			record, ok := article.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "articles must contain objects.")
			}
			mapped = append(mapped, weixinOAMapDraftArticle(record))
		}
		return map[string]any{"articles": mapped}, nil
	case "update_draft":
		id, err := providers.ProviderInputString(input, "mediaId")
		if err != nil {
			return nil, err
		}
		index, ok, err := providers.ProviderOptionalInt(input, "index")
		if err != nil || !ok || index < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "index must be a non-negative integer.")
		}
		article, err := requiredObject("article")
		if err != nil {
			return nil, err
		}
		return map[string]any{"media_id": id, "index": index, "articles": weixinOAMapDraftArticle(article)}, nil
	case "delete_publish":
		articleID, err := providers.ProviderInputString(input, "articleId")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"article_id": articleID}
		if idx, ok, err := providers.ProviderOptionalInt(input, "index"); err != nil {
			return nil, err
		} else if ok {
			if idx < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "index must be a positive integer.")
			}
			out["index"] = idx
		}
		return out, nil
	case "custom_message":
		toUser, err := providers.ProviderInputString(input, "toUser")
		if err != nil {
			return nil, err
		}
		msgType, err := providers.ProviderInputString(input, "msgType")
		if err != nil {
			return nil, err
		}
		content, err := requiredObject("content")
		if err != nil {
			return nil, err
		}
		return map[string]any{"touser": toUser, "msgtype": msgType, msgType: content}, nil
	case "typing":
		toUser, err := providers.ProviderInputString(input, "toUser")
		if err != nil {
			return nil, err
		}
		command := providers.ProviderOptionalString(input, "command")
		if command == "" {
			command = "Typing"
		}
		return map[string]any{"touser": toUser, "command": command}, nil
	case "mass_message":
		msgType, err := providers.ProviderInputString(input, "msgType")
		if err != nil {
			return nil, err
		}
		toUsers, err := weixinOAStringSlice(input, "toUsers")
		if err != nil {
			return nil, err
		}
		if len(toUsers) < 2 || len(toUsers) > 10000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "toUsers must contain between 2 and 10000 OpenIDs.")
		}
		content, err := requiredObject("content")
		if err != nil {
			return nil, err
		}
		contentKey := msgType
		if msgType == "image" {
			contentKey = "images"
		}
		out := map[string]any{"touser": toUsers, "msgtype": msgType, contentKey: content}
		if msgType == "mpnews" {
			if b, ok := input["sendIgnoreReprint"].(bool); ok {
				if b {
					out["send_ignore_reprint"] = 1
				} else {
					out["send_ignore_reprint"] = 0
				}
			}
		}
		return out, nil
	case "mass_message_by_tag":
		msgType, err := providers.ProviderInputString(input, "msgType")
		if err != nil {
			return nil, err
		}
		isToAll := false
		if b, ok := input["isToAll"].(bool); ok {
			isToAll = b
		}
		content, err := requiredObject("content")
		if err != nil {
			return nil, err
		}
		contentKey := msgType
		if msgType == "image" {
			contentKey = "images"
		}
		filter := map[string]any{"is_to_all": isToAll}
		if !isToAll {
			tagID, ok, err := providers.ProviderOptionalInt(input, "tagId")
			if err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tagId is required when isToAll is false.")
			}
			filter["tag_id"] = tagID
		}
		return map[string]any{"filter": filter, "msgtype": msgType, contentKey: content}, nil
	case "preview_mass":
		msgType, err := providers.ProviderInputString(input, "msgType")
		if err != nil {
			return nil, err
		}
		toUser := providers.ProviderOptionalString(input, "toUser")
		toWxName := providers.ProviderOptionalString(input, "toWxName")
		if (toUser == "") == (toWxName == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of toUser and toWxName is required.")
		}
		content, err := requiredObject("content")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"touser": toUser, "towxname": toWxName, "msgtype": msgType, msgType: content}), nil
	case "msg_id":
		msgID := input["msgId"]
		if msgID == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "msgId is required.")
		}
		if _, ok := msgID.(string); !ok {
			if _, ok := providers.ProviderInteger(msgID); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "msgId must be a string or integer.")
			}
		}
		return map[string]any{"msg_id": msgID}, nil
	case "delete_mass":
		msgID := input["msgId"]
		if msgID == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "msgId is required.")
		}
		out := map[string]any{"msg_id": msgID}
		if idx, ok, err := providers.ProviderOptionalInt(input, "articleIdx"); err != nil {
			return nil, err
		} else if ok {
			if idx < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "articleIdx must be a positive integer.")
			}
			out["article_idx"] = idx
		}
		return out, nil
	case "template_message":
		toUser, err := providers.ProviderInputString(input, "toUser")
		if err != nil {
			return nil, err
		}
		templateID, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		data, err := requiredObject("data")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{
			"touser": toUser, "template_id": templateID, "data": data,
			"url": input["url"], "miniprogram": input["miniprogram"], "client_msg_id": input["clientMsgId"],
		}), nil
	case "template_industry":
		first, err := providers.ProviderInputString(input, "industryId1")
		if err != nil {
			return nil, err
		}
		second, err := providers.ProviderInputString(input, "industryId2")
		if err != nil {
			return nil, err
		}
		return map[string]any{"industry_id1": first, "industry_id2": second}, nil
	case "date_range":
		return weixinOAReadDateRange(input, route.MaxDays)
	}
	return map[string]any{}, nil
}

func weixinOAMapDraftArticle(article map[string]any) map[string]any {
	out := make(map[string]any, len(article))
	for key, value := range article {
		if value == nil {
			continue
		}
		name := key
		if mapped, ok := weixinOADraftFields[key]; ok {
			name = mapped
		}
		out[name] = value
	}
	return out
}

func weixinOAOffset(input map[string]any) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "offset")
	if err != nil || !ok {
		return 0, err
	}
	if value < 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
	}
	return value, nil
}

func weixinOACount(input map[string]any) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "count")
	if err != nil || !ok {
		return 20, err
	}
	if value < 1 || value > 20 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "count must be between 1 and 20.")
	}
	return value, nil
}

func weixinOAStringSlice(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		out = append(out, text)
	}
	return out, nil
}

func weixinOAReadDateRange(input map[string]any, maxDays int) (map[string]any, error) {
	begin, err := providers.ProviderInputString(input, "beginDate")
	if err != nil {
		return nil, err
	}
	end, err := providers.ProviderInputString(input, "endDate")
	if err != nil {
		return nil, err
	}
	startDate, err := time.Parse("2006-01-02", begin)
	if err != nil || begin != startDate.Format("2006-01-02") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "beginDate and endDate must use the YYYY-MM-DD format.")
	}
	endDate, err := time.Parse("2006-01-02", end)
	if err != nil || end != endDate.Format("2006-01-02") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "beginDate and endDate must use the YYYY-MM-DD format.")
	}
	span := int(endDate.Sub(startDate).Hours()/24) + 1
	if span < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "endDate must be on or after beginDate.")
	}
	if span > maxDays {
		return nil, contract.Errorf(contract.ErrInvalidInput, "this WeChat statistics API allows a date range of at most %d day(s)", maxDays)
	}
	return map[string]any{"begin_date": begin, "end_date": end}, nil
}
