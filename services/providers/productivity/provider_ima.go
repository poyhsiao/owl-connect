package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const (
	imaAPIBaseURL   = "https://ima.qq.com"
	imaDefaultLimit = 20
	imaMaxBytes     = 200 << 20
)

type imaCredential struct {
	ClientID string `json:"clientId"`
	APIKey   string `json:"apiKey"`
}

type imaExecutor struct {
	client        *http.Client
	baseURL       string
	cosHost       string
	uploadTransit providers.TransitUploader
}

func NewImaExecutor(uploadTransit providers.TransitUploader) *imaExecutor {
	return &imaExecutor{client: http.DefaultClient, baseURL: imaAPIBaseURL, uploadTransit: uploadTransit}
}

func (e *imaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var cred imaCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ima Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ima Connection credential must be a JSON object.")
	}
	cred.ClientID = strings.TrimSpace(cred.ClientID)
	cred.APIKey = strings.TrimSpace(cred.APIKey)
	if cred.ClientID == "" || cred.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "ima needs clientId and apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	result, err := e.execute(ctx, cred, req.ActionID, input, req.Token)
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.APIKey)
	}
	return result, nil
}

func (e *imaExecutor) request(ctx context.Context, cred imaCredential, apiPath string, body map[string]any) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(apiPath, "/")
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    target,
		Headers: map[string]string{
			"ima-openapi-clientid": cred.ClientID,
			"ima-openapi-apikey":   cred.APIKey,
		},
		Body: body,
	})
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Code json.RawMessage `json:"code"`
		Msg  string          `json:"msg"`
		Data map[string]any  `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IMA returned invalid JSON.")
	}
	code, _ := strconv.Atoi(strings.Trim(string(envelope.Code), `"`))
	if code != 0 {
		message := envelope.Msg
		if message == "" {
			message = fmt.Sprintf("IMA request failed with code %d", code)
		}
		switch {
		case code == 20002 || code == 110021:
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		case code == 20004:
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		case imaInvalidCode(code):
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}
	if envelope.Data == nil {
		return map[string]any{}, nil
	}
	return envelope.Data, nil
}

func imaInvalidCode(code int) bool {
	switch code {
	case 100001, 100002, 100004, 100005, 100006, 100008, 100009, 310001,
		110001, 110011, 110012, 110020, 110030, 210001, 210035:
		return true
	}
	return false
}

func imaString(input map[string]any, key string) string {
	return providers.ProviderOptionalString(input, key)
}

func imaRequired(input map[string]any, key string) (string, error) {
	return providers.ProviderInputString(input, key)
}

func imaInt(input map[string]any, key string, fallback int) int {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok {
		return fallback
	}
	return value
}

func imaNoteSort(value string) int {
	switch value {
	case "create_time":
		return 1
	case "title":
		return 2
	case "size":
		return 3
	default:
		return 0
	}
}

func imaStringArray(input map[string]any, key string) ([]string, error) {
	items, _, err := providers.ProviderStringList(input, key)
	return items, err
}

func imaMap(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func imaList(value any) []any {
	items, _ := value.([]any)
	return items
}

func imaNullableString(value any) any {
	if text := providers.ProviderStringOrEmpty(value); text != "" {
		return text
	}
	return nil
}

func imaNullableInt(value any) any {
	num, ok := providers.ProviderInteger(value)
	if !ok {
		return nil
	}
	return num
}

func imaNullableBool(value any) any {
	flag, ok := value.(bool)
	if !ok {
		return nil
	}
	return flag
}

func imaIntOr(value any, fallback int) int {
	num, ok := providers.ProviderInteger(value)
	if !ok {
		return fallback
	}
	return num
}

func imaStringMap(value any) map[string]string {
	record := imaMap(value)
	out := map[string]string{}
	for key, item := range record {
		out[key] = providers.ProviderStringValue(item)
	}
	return out
}

func imaNormalizeNote(value any, highlight map[string]string) map[string]any {
	raw := imaMap(value)
	noteID := providers.ProviderStringOrEmpty(raw["note_id"])
	if noteID == "" {
		return nil
	}
	ext := imaMap(raw["note_ext_info"])
	return map[string]any{
		"noteId":        noteID,
		"title":         imaNullableString(raw["title"]),
		"summary":       imaNullableString(raw["summary"]),
		"createTime":    imaNullableInt(raw["create_time"]),
		"modifyTime":    imaNullableInt(raw["modify_time"]),
		"folderId":      imaNullableString(ext["folder_id"]),
		"folderName":    imaNullableString(ext["folder_name"]),
		"highlightInfo": highlight,
	}
}

func imaNormalizeNotebook(value any) map[string]any {
	raw := imaMap(value)
	folderID := providers.ProviderStringOrEmpty(raw["folder_id"])
	if folderID == "" {
		return nil
	}
	var folderType any
	switch imaNullableInt(raw["folder_type"]) {
	case 0:
		folderType = "user_created"
	case 1:
		folderType = "all_notes"
	case 2:
		folderType = "uncategorized"
	}
	return map[string]any{
		"folderId":       folderID,
		"name":           imaNullableString(raw["name"]),
		"noteCount":      imaNullableInt(raw["note_number"]),
		"createTime":     imaNullableInt(raw["create_time"]),
		"modifyTime":     imaNullableInt(raw["modify_time"]),
		"parentFolderId": imaNullableString(raw["parent_folder_id"]),
		"folderType":     folderType,
	}
}

func imaNormalizeKnowledgeBase(value any, fallbackID string) map[string]any {
	raw := imaMap(value)
	id := providers.ProviderStringOrEmpty(raw["id"])
	if id == "" {
		id = fallbackID
	}
	if id == "" {
		return nil
	}
	questions := make([]string, 0)
	for _, item := range imaList(raw["recommended_questions"]) {
		questions = append(questions, providers.ProviderStringValue(item))
	}
	return map[string]any{
		"id":                   id,
		"name":                 imaNullableString(raw["name"]),
		"coverUrl":             imaNullableString(raw["cover_url"]),
		"description":          imaNullableString(raw["description"]),
		"recommendedQuestions": questions,
	}
}

func imaNormalizeKnowledgeFolder(raw map[string]any) map[string]any {
	folderID := providers.ProviderStringOrEmpty(raw["folder_id"])
	if folderID == "" {
		return nil
	}
	return map[string]any{
		"itemType":         "folder",
		"mediaId":          nil,
		"folderId":         folderID,
		"title":            nil,
		"name":             imaNullableString(raw["name"]),
		"parentFolderId":   imaNullableString(raw["parent_folder_id"]),
		"fileCount":        imaNullableInt(raw["file_number"]),
		"folderCount":      imaNullableInt(raw["folder_number"]),
		"isTop":            imaNullableBool(raw["is_top"]),
		"highlightContent": imaNullableString(raw["highlight_content"]),
	}
}

func imaNormalizeKnowledgeItem(value any) map[string]any {
	raw := imaMap(value)
	if raw == nil {
		return nil
	}
	folderID := providers.ProviderStringOrEmpty(raw["folder_id"])
	mediaID := providers.ProviderStringOrEmpty(raw["media_id"])
	if folderID != "" || (mediaID == "" && providers.ProviderStringOrEmpty(raw["name"]) != "") {
		return imaNormalizeKnowledgeFolder(raw)
	}
	if mediaID == "" {
		return nil
	}
	return map[string]any{
		"itemType":         "knowledge",
		"mediaId":          mediaID,
		"folderId":         nil,
		"title":            imaNullableString(raw["title"]),
		"name":             nil,
		"parentFolderId":   imaNullableString(raw["parent_folder_id"]),
		"fileCount":        nil,
		"folderCount":      nil,
		"isTop":            nil,
		"highlightContent": imaNullableString(raw["highlight_content"]),
	}
}

func imaCleanList(items []any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func (e *imaExecutor) execute(ctx context.Context, cred imaCredential, action string, input map[string]any, token *models.RuntimeToken) (any, error) {
	switch action {
	case "ima.search_notes":
		query, err := imaRequired(input, "query")
		if err != nil {
			return nil, err
		}
		searchType := imaString(input, "searchType")
		start := imaInt(input, "start", 0)
		limit := imaInt(input, "limit", imaDefaultLimit)
		queryInfo := map[string]any{"title": query}
		searchTypeCode := 0
		if searchType == "content" {
			searchTypeCode = 1
			queryInfo = map[string]any{"content": query}
		}
		data, err := e.request(ctx, cred, "openapi/note/v1/search_note", map[string]any{
			"search_type": searchTypeCode,
			"sort_type":   imaNoteSort(imaString(input, "sortType")),
			"query_info":  queryInfo,
			"start":       start,
			"end":         start + limit,
		})
		if err != nil {
			return nil, err
		}
		notes := make([]map[string]any, 0)
		for _, item := range imaList(data["search_note_infos"]) {
			raw := imaMap(item)
			if note := imaNormalizeNote(raw["note_book_info"], imaStringMap(raw["highlightInfo"])); note != nil {
				notes = append(notes, note)
			}
		}
		isEnd, _ := data["is_end"].(bool)
		nextStart := any(nil)
		if !isEnd {
			nextStart = start + limit
		}
		return map[string]any{
			"notes": notes, "isEnd": isEnd,
			"totalHitCount": imaIntOr(data["total_hit_num"], 0), "nextStart": nextStart,
		}, nil

	case "ima.list_notebooks":
		data, err := e.request(ctx, cred, "openapi/note/v1/list_notebook", map[string]any{
			"cursor": imaStringOr(input, "cursor", "0"),
			"limit":  imaInt(input, "limit", imaDefaultLimit),
		})
		if err != nil {
			return nil, err
		}
		notebooks := make([]map[string]any, 0)
		for _, item := range imaList(data["note_folder_infos"]) {
			if notebook := imaNormalizeNotebook(item); notebook != nil {
				notebooks = append(notebooks, notebook)
			}
		}
		return imaPage(data, "notebooks", notebooks), nil

	case "ima.list_notes":
		body := map[string]any{
			"sort_type": imaNoteSort(imaString(input, "sortType")),
			"cursor":    imaString(input, "cursor"),
			"limit":     imaInt(input, "limit", imaDefaultLimit),
		}
		if folderID := imaString(input, "folderId"); folderID != "" {
			body["folder_id"] = folderID
		}
		data, err := e.request(ctx, cred, "openapi/note/v1/list_note", body)
		if err != nil {
			return nil, err
		}
		notes := make([]map[string]any, 0)
		for _, item := range imaList(data["note_book_list"]) {
			if note := imaNormalizeNote(item, nil); note != nil {
				notes = append(notes, note)
			}
		}
		return imaPage(data, "notes", notes), nil

	case "ima.get_note_content":
		noteID, err := imaRequired(input, "noteId")
		if err != nil {
			return nil, err
		}
		format := imaString(input, "targetContentFormat")
		if format != "json" {
			format = "plain_text"
		}
		code := 0
		if format == "json" {
			code = 2
		}
		data, err := e.request(ctx, cred, "openapi/note/v1/get_doc_content", map[string]any{
			"note_id":               noteID,
			"target_content_format": code,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"content": providers.ProviderStringOrEmpty(data["content"]), "targetContentFormat": format}, nil

	case "ima.create_note":
		content, err := imaRequired(input, "content")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"content_format": 1, "content": content}
		if folderID := imaString(input, "folderId"); folderID != "" {
			body["folder_id"] = folderID
		}
		if folderName := imaString(input, "folderName"); folderName != "" {
			body["folder_name"] = folderName
		}
		data, err := e.request(ctx, cred, "openapi/note/v1/import_doc", body)
		if err != nil {
			return nil, err
		}
		noteID := providers.ProviderStringOrEmpty(data["note_id"])
		if noteID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IMA did not return a noteId.")
		}
		return map[string]any{"noteId": noteID}, nil

	case "ima.append_note":
		noteID, err := imaRequired(input, "noteId")
		if err != nil {
			return nil, err
		}
		content, err := imaRequired(input, "content")
		if err != nil {
			return nil, err
		}
		data, err := e.request(ctx, cred, "openapi/note/v1/append_doc", map[string]any{
			"note_id": noteID, "content_format": 1, "content": content,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"noteId": imaStringDefault(data["note_id"], noteID)}, nil

	case "ima.search_knowledge_bases":
		data, err := e.request(ctx, cred, "openapi/wiki/v1/search_knowledge_base", map[string]any{
			"query":  imaString(input, "query"),
			"cursor": imaString(input, "cursor"),
			"limit":  imaInt(input, "limit", imaDefaultLimit),
		})
		if err != nil {
			return nil, err
		}
		bases := make([]map[string]any, 0)
		for _, item := range imaList(data["info_list"]) {
			if base := imaNormalizeKnowledgeBase(item, ""); base != nil {
				bases = append(bases, base)
			}
		}
		return imaPage(data, "knowledgeBases", bases), nil

	case "ima.get_knowledge_bases":
		ids, err := imaStringArray(input, "knowledgeBaseIds")
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "knowledgeBaseIds must not contain duplicate IDs.")
			}
			seen[id] = true
		}
		data, err := e.request(ctx, cred, "openapi/wiki/v1/get_knowledge_base", map[string]any{"ids": ids})
		if err != nil {
			return nil, err
		}
		infos := imaMap(data["infos"])
		bases := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			if base := imaNormalizeKnowledgeBase(infos[id], id); base != nil {
				bases = append(bases, base)
			}
		}
		return map[string]any{"knowledgeBases": bases}, nil

	case "ima.list_addable_knowledge_bases":
		data, err := e.request(ctx, cred, "openapi/wiki/v1/get_addable_knowledge_base_list", map[string]any{
			"cursor": imaString(input, "cursor"),
			"limit":  imaInt(input, "limit", imaDefaultLimit),
		})
		if err != nil {
			return nil, err
		}
		bases := make([]map[string]any, 0)
		for _, item := range imaList(data["addable_knowledge_base_list"]) {
			if base := imaNormalizeKnowledgeBase(item, ""); base != nil {
				bases = append(bases, base)
			}
		}
		return imaPage(data, "knowledgeBases", bases), nil

	case "ima.list_knowledge_items":
		knowledgeBaseID, err := imaRequired(input, "knowledgeBaseId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"knowledge_base_id": knowledgeBaseID,
			"cursor":            imaString(input, "cursor"),
			"limit":             imaInt(input, "limit", imaDefaultLimit),
		}
		if folderID := imaString(input, "folderId"); folderID != "" {
			body["folder_id"] = folderID
		}
		data, err := e.request(ctx, cred, "openapi/wiki/v1/get_knowledge_list", body)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0)
		for _, item := range imaList(data["knowledge_list"]) {
			if normalized := imaNormalizeKnowledgeItem(item); normalized != nil {
				items = append(items, normalized)
			}
		}
		currentPath := make([]map[string]any, 0)
		for _, folder := range imaList(data["current_path"]) {
			if normalized := imaNormalizeKnowledgeFolder(imaMap(folder)); normalized != nil {
				currentPath = append(currentPath, normalized)
			}
		}
		result := imaPage(data, "items", items)
		result["currentPath"] = currentPath
		return result, nil

	case "ima.search_knowledge_items":
		knowledgeBaseID, err := imaRequired(input, "knowledgeBaseId")
		if err != nil {
			return nil, err
		}
		query, err := imaRequired(input, "query")
		if err != nil {
			return nil, err
		}
		data, err := e.request(ctx, cred, "openapi/wiki/v1/search_knowledge", map[string]any{
			"query": query, "cursor": imaString(input, "cursor"), "knowledge_base_id": knowledgeBaseID,
		})
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0)
		for _, item := range imaList(data["info_list"]) {
			if normalized := imaNormalizeKnowledgeItem(item); normalized != nil {
				items = append(items, normalized)
			}
		}
		return imaPage(data, "items", items), nil

	case "ima.import_urls":
		knowledgeBaseID, err := imaRequired(input, "knowledgeBaseId")
		if err != nil {
			return nil, err
		}
		urls, err := imaStringArray(input, "urls")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"knowledge_base_id": knowledgeBaseID, "urls": urls}
		if folderID := imaString(input, "folderId"); folderID != "" {
			body["folder_id"] = folderID
		}
		data, err := e.request(ctx, cred, "openapi/wiki/v1/import_urls", body)
		if err != nil {
			return nil, err
		}
		results := make([]map[string]any, 0)
		for source, value := range imaMap(data["results"]) {
			record := imaMap(value)
			results = append(results, map[string]any{
				"url": source, "retCode": imaIntOr(record["ret_code"], -1),
				"mediaId": imaNullableString(record["media_id"]),
			})
		}
		sort.Slice(results, func(i, j int) bool { return results[i]["url"].(string) < results[j]["url"].(string) })
		return map[string]any{"results": results}, nil

	case "ima.add_note_to_knowledge_base":
		knowledgeBaseID, err := imaRequired(input, "knowledgeBaseId")
		if err != nil {
			return nil, err
		}
		noteID, err := imaRequired(input, "noteId")
		if err != nil {
			return nil, err
		}
		title, err := imaRequired(input, "title")
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"media_type": 11, "title": title, "knowledge_base_id": knowledgeBaseID,
			"note_info": map[string]any{"content_id": noteID},
		}
		if folderID := imaString(input, "folderId"); folderID != "" {
			body["folder_id"] = folderID
		}
		data, err := e.request(ctx, cred, "openapi/wiki/v1/add_knowledge", body)
		if err != nil {
			return nil, err
		}
		mediaID := providers.ProviderStringOrEmpty(data["media_id"])
		if mediaID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IMA did not return a mediaId.")
		}
		return map[string]any{"mediaId": mediaID}, nil

	case "ima.check_repeated_names":
		knowledgeBaseID, err := imaRequired(input, "knowledgeBaseId")
		if err != nil {
			return nil, err
		}
		files, err := imaCheckFiles(input["files"])
		if err != nil {
			return nil, err
		}
		results, err := e.checkRepeatedNames(ctx, cred, knowledgeBaseID, imaString(input, "folderId"), files)
		if err != nil {
			return nil, err
		}
		return map[string]any{"results": results}, nil

	case "ima.upload_file_to_knowledge_base":
		return e.uploadFile(ctx, cred, input)

	case "ima.get_media_info":
		mediaID, err := imaRequired(input, "mediaId")
		if err != nil {
			return nil, err
		}
		return e.mediaInfo(ctx, cred, mediaID)

	case "ima.get_knowledge_item_original":
		mediaID, err := imaRequired(input, "mediaId")
		if err != nil {
			return nil, err
		}
		info, err := e.mediaInfo(ctx, cred, mediaID)
		if err != nil {
			return nil, err
		}
		noteID := providers.ProviderStringOrEmpty(info["notebookId"])
		if noteID != "" {
			data, err := e.request(ctx, cred, "openapi/note/v1/get_doc_content", map[string]any{
				"note_id": noteID, "target_content_format": 0,
			})
			if err != nil {
				return nil, err
			}
			return map[string]any{"mediaInfo": info, "content": providers.ProviderStringOrEmpty(data["content"]), "file": nil}, nil
		}
		mediaURL := providers.ProviderStringOrEmpty(info["url"])
		if mediaURL == "" {
			return map[string]any{"mediaInfo": info, "content": nil, "file": nil}, nil
		}
		if e.uploadTransit == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		headers := map[string]string{}
		for key, value := range imaMap(info["headers"]) {
			headers[key] = providers.ProviderStringValue(value)
		}
		raw, err := e.download(ctx, mediaURL, headers)
		if err != nil {
			return nil, err
		}
		responseType := http.DetectContentType(raw)
		name := imaString(input, "fileName")
		if name == "" {
			name = path.Base(mediaURL)
			if name == "" || name == "." || name == "/" {
				name = "ima-media"
			}
		}
		record, err := e.uploadTransit(ctx, token, name, raw, responseType)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"mediaInfo": info, "content": nil,
			"file": map[string]any{
				"fileId":      strconv.FormatInt(record.ID, 10),
				"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
				"sizeBytes":   record.Size, "name": record.Filename, "mimeType": responseType,
			},
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func imaStringOr(input map[string]any, key, fallback string) string {
	if value := imaString(input, key); value != "" {
		return value
	}
	return fallback
}

func imaStringDefault(value any, fallback string) string {
	if text := providers.ProviderStringOrEmpty(value); text != "" {
		return text
	}
	return fallback
}

func imaPage(data map[string]any, key string, items []map[string]any) map[string]any {
	isEnd, _ := data["is_end"].(bool)
	next := any(nil)
	if !isEnd {
		next = imaNullableString(data["next_cursor"])
	}
	return map[string]any{key: items, "nextCursor": next, "isEnd": isEnd}
}

func imaCheckFiles(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "files is required.")
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record := imaMap(item)
		name, err := imaRequired(record, "name")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "files.name is required.")
		}
		mediaType, ok, err := providers.ProviderOptionalInt(record, "mediaType")
		if err != nil || !ok || mediaType <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "files.mediaType must be a positive integer.")
		}
		out = append(out, map[string]any{"name": name, "mediaType": mediaType})
	}
	return out, nil
}

func (e *imaExecutor) checkRepeatedNames(ctx context.Context, cred imaCredential, knowledgeBaseID, folderID string, files []map[string]any) ([]map[string]any, error) {
	params := make([]map[string]any, 0, len(files))
	for _, file := range files {
		params = append(params, map[string]any{"name": file["name"], "media_type": file["mediaType"]})
	}
	body := map[string]any{"knowledge_base_id": knowledgeBaseID, "params": params}
	if folderID != "" {
		body["folder_id"] = folderID
	}
	data, err := e.request(ctx, cred, "openapi/wiki/v1/check_repeated_names", body)
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0)
	for _, item := range imaList(data["results"]) {
		record := imaMap(item)
		repeated, _ := record["is_repeated"].(bool)
		results = append(results, map[string]any{"name": providers.ProviderStringOrEmpty(record["name"]), "isRepeated": repeated})
	}
	return results, nil
}

func (e *imaExecutor) mediaInfo(ctx context.Context, cred imaCredential, mediaID string) (map[string]any, error) {
	data, err := e.request(ctx, cred, "openapi/wiki/v1/get_media_info", map[string]any{"media_id": mediaID})
	if err != nil {
		return nil, err
	}
	urlInfo := imaMap(data["url_info"])
	extInfo := imaMap(data["notebook_ext_info"])
	mediaURL := imaNullableString(urlInfo["url"])
	notebookID := imaNullableString(extInfo["notebook_id"])
	headers := any(nil)
	if len(imaMap(urlInfo["headers"])) > 0 {
		headers = imaStringMap(urlInfo["headers"])
	}
	accessible := mediaURL != nil || notebookID != nil
	mediaType, _ := providers.ProviderInteger(data["media_type"])
	return map[string]any{
		"mediaType": mediaType, "url": mediaURL, "headers": headers,
		"notebookId": notebookID, "accessible": accessible,
	}, nil
}

func (e *imaExecutor) download(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL.")
	}
	call := providers.ProviderCall{Method: http.MethodGet, URL: parsed.String(), Headers: headers, MaxResponseBytes: imaMaxBytes}
	raw, _, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IMA download failed: %s.", err)
	}
	return raw, nil
}

type imaFileInfo struct {
	mediaType   int
	contentType string
}

var imaFileTypes = map[string]imaFileInfo{
	"pdf": {1, "application/pdf"}, "doc": {3, "application/msword"},
	"docx": {3, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	"ppt":  {4, "application/vnd.ms-powerpoint"},
	"pptx": {4, "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
	"xls":  {5, "application/vnd.ms-excel"}, "xlsx": {5, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	"csv": {5, "text/csv"}, "md": {7, "text/markdown"}, "markdown": {7, "text/markdown"},
	"png": {9, "image/png"}, "jpg": {9, "image/jpeg"}, "jpeg": {9, "image/jpeg"}, "webp": {9, "image/webp"},
	"txt": {13, "text/plain"}, "xmind": {14, "application/x-xmind"},
	"mp3": {15, "audio/mpeg"}, "m4a": {15, "audio/x-m4a"}, "wav": {15, "audio/wav"}, "aac": {15, "audio/aac"},
}

func (e *imaExecutor) uploadFile(ctx context.Context, cred imaCredential, input map[string]any) (any, error) {
	knowledgeBaseID, err := imaRequired(input, "knowledgeBaseId")
	if err != nil {
		return nil, err
	}
	fileName, err := imaRequired(input, "fileName")
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(path.Base(fileName), `/\`) || path.Base(fileName) == "." {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileName is invalid.")
	}
	fileURL, err := imaRequired(input, "fileUrl")
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(fileURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an absolute http(s) URL.")
	}
	folderID := imaString(input, "folderId")
	duplicatePolicy := imaStringOr(input, "duplicatePolicy", "fail")
	if duplicatePolicy != "fail" && duplicatePolicy != "keep_both" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "duplicatePolicy must be fail or keep_both.")
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(fileName), "."))
	info, ok := imaFileTypes[ext]
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileName extension is not supported by IMA.")
	}
	if contentType := imaString(input, "contentType"); contentType != "" {
		info.contentType = contentType
	}
	raw, err := e.download(ctx, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	files := []map[string]any{{"name": fileName, "mediaType": info.mediaType}}
	results, err := e.checkRepeatedNames(ctx, cred, knowledgeBaseID, folderID, files)
	if err != nil {
		return nil, err
	}
	duplicate := false
	for _, result := range results {
		if result["name"] == fileName && result["isRepeated"] == true {
			duplicate = true
		}
	}
	finalName := fileName
	if duplicate {
		if duplicatePolicy == "fail" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "A file named %s already exists in the knowledge base.", fileName)
		}
		stem := strings.TrimSuffix(fileName, path.Ext(fileName))
		finalName = fmt.Sprintf("%s_%s%s", stem, time.Now().UTC().Format("20060102150405"), path.Ext(fileName))
	}
	data, err := e.request(ctx, cred, "openapi/wiki/v1/create_media", map[string]any{
		"file_name": finalName, "file_size": len(raw), "content_type": info.contentType,
		"knowledge_base_id": knowledgeBaseID, "file_ext": ext,
	})
	if err != nil {
		return nil, err
	}
	mediaID := providers.ProviderStringOrEmpty(data["media_id"])
	cos := imaMap(data["cos_credential"])
	if mediaID == "" || len(cos) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IMA create_media response is missing media_id or cos_credential.")
	}
	secretKey := providers.ProviderStringOrEmpty(cos["secret_key"])
	token := providers.ProviderStringOrEmpty(cos["token"])
	if err := e.uploadCOS(ctx, cos, finalName, info.contentType, raw); err != nil {
		return nil, providers.ProviderRedactAll(err, secretKey, token)
	}
	body := map[string]any{
		"media_type": info.mediaType, "media_id": mediaID, "title": finalName,
		"knowledge_base_id": knowledgeBaseID,
		"file_info": map[string]any{
			"cos_key":   providers.ProviderStringOrEmpty(cos["cos_key"]),
			"file_size": len(raw), "file_name": finalName,
		},
	}
	if folderID != "" {
		body["folder_id"] = folderID
	}
	added, err := e.request(ctx, cred, "openapi/wiki/v1/add_knowledge", body)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"mediaId":  imaStringDefault(added["media_id"], mediaID),
		"fileName": finalName, "mediaType": info.mediaType,
		"contentType": info.contentType, "fileSize": len(raw), "duplicate": duplicate,
	}, nil
}

type imaCosInfo struct {
	token       string
	secretID    string
	secretKey   string
	startTime   string
	expiredTime string
	bucket      string
	region      string
	cosKey      string
}

func (e *imaExecutor) uploadCOS(ctx context.Context, cos map[string]any, fileName, contentType string, raw []byte) error {
	info := imaCosInfo{
		token:       providers.ProviderStringOrEmpty(cos["token"]),
		secretID:    providers.ProviderStringOrEmpty(cos["secret_id"]),
		secretKey:   providers.ProviderStringOrEmpty(cos["secret_key"]),
		startTime:   providers.ProviderStringValue(cos["start_time"]),
		expiredTime: providers.ProviderStringValue(cos["expired_time"]),
		bucket:      providers.ProviderStringOrEmpty(cos["bucket_name"]),
		region:      providers.ProviderStringOrEmpty(cos["region"]),
		cosKey:      providers.ProviderStringOrEmpty(cos["cos_key"]),
	}
	if info.token == "" || info.secretID == "" || info.secretKey == "" || info.bucket == "" || info.region == "" || info.cosKey == "" {
		return contract.Errorf(contract.ErrProviderRequest, "IMA create_media response has invalid cos_credential.")
	}
	hostname := e.cosHost
	if hostname == "" {
		hostname = fmt.Sprintf("%s.cos.%s.myqcloud.com", info.bucket, info.region)
	}
	pathname := "/" + strings.TrimLeft(info.cosKey, "/")
	keyTime := info.startTime + ";" + info.expiredTime
	signKey := imaHMACSHA1Hex(info.secretKey, keyTime)
	headers := map[string]string{"content-length": strconv.Itoa(len(raw)), "host": hostname}
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var httpHeaders strings.Builder
	for _, key := range keys {
		httpHeaders.WriteString(key)
		httpHeaders.WriteString("=")
		httpHeaders.WriteString(url.QueryEscape(headers[key]))
		httpHeaders.WriteString("&")
	}
	httpString := fmt.Sprintf("put\n%s\n\n%s\n", pathname, strings.TrimSuffix(httpHeaders.String(), "&"))
	stringToSign := fmt.Sprintf("sha1\n%s\n%s\n", keyTime, imaSHA1Hex(httpString))
	signature := imaHMACSHA1Hex(signKey, stringToSign)
	authorization := strings.Join([]string{
		"q-sign-algorithm=sha1", "q-ak=" + info.secretID, "q-sign-time=" + keyTime,
		"q-key-time=" + keyTime, "q-header-list=" + strings.Join(keys, ";"),
		"q-url-param-list=", "q-signature=" + signature,
	}, "&")
	target := "https://" + hostname + pathname
	if strings.HasPrefix(hostname, "http://") || strings.HasPrefix(hostname, "https://") {
		target = hostname + pathname
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, target, strings.NewReader(string(raw)))
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "IMA COS upload URL is invalid.")
	}
	request.Header.Set("content-type", contentType)
	request.Header.Set("content-length", strconv.Itoa(len(raw)))
	request.Header.Set("authorization", authorization)
	request.Header.Set("x-cos-security-token", info.token)
	response, err := providers.ProviderHTTPClient(ctx, e.client).Do(request)
	if err != nil {
		return contract.Errorf(contract.ErrProviderRequest, "IMA COS upload failed: %s.", err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return providers.ProviderStatusError(response.StatusCode, fmt.Sprintf("IMA COS upload failed with status %d", response.StatusCode))
	}
	return nil
}

func imaHMACSHA1Hex(key, value string) string {
	mac := hmac.New(sha1.New, []byte(key))
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func imaSHA1Hex(value string) string {
	sum := sha1.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}
