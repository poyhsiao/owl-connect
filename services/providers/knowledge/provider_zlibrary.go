package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var zlibraryDefaultDomains = []string{"z-library.ec", "z-library.sk", "1lib.sk"}

type zlibraryCredential struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	EAPIDomain string `json:"eapiDomain"`
}

type zlibrarySession struct {
	UserID  string
	UserKey string
	Origin  string
}

type zlibraryExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewZLibraryExecutor(upload providers.TransitUploader) *zlibraryExecutor {
	return &zlibraryExecutor{client: http.DefaultClient, upload: upload}
}

func (e *zlibraryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "zlibrary.search_books", "zlibrary.get_book_metadata", "zlibrary.download_book_to_file",
		"zlibrary.get_download_limits", "zlibrary.get_recent_books":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential zlibraryCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Z-Library Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Z-Library Connection credential must be a JSON object.")
	}
	credential.Email = strings.TrimSpace(credential.Email)
	credential.Password = strings.TrimSpace(credential.Password)
	credential.EAPIDomain = strings.TrimSpace(credential.EAPIDomain)
	if credential.Email == "" || credential.Password == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "email and password are required.")
	}
	if credential.EAPIDomain != "" {
		if _, err := zlibraryNormalizeDomain(credential.EAPIDomain); err != nil {
			return nil, err
		}
	}

	if err := zlibraryValidateInput(req); err != nil {
		return nil, err
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	var lastErr error
	for _, domain := range zlibraryDomains(credential.EAPIDomain) {
		origin := e.baseURL
		if origin == "" {
			origin = "https://" + domain
		}
		session, err := zlibraryLogin(ctx, client, origin, credential)
		if err != nil {
			lastErr = err
			if zlibraryIsAntiBot(err) {
				continue
			}
			return nil, providers.ProviderRedactAll(err, credential.Password)
		}
		session.Origin = origin
		out, err := e.runAction(ctx, client, session, req)
		if err != nil {
			lastErr = err
			if zlibraryIsAntiBot(err) {
				continue
			}
			return nil, providers.ProviderRedactAll(err, credential.Password, session.UserKey)
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = contract.Errorf(contract.ErrProviderRequest, "Z-Library has no configured EAPI domain.")
	}

	return nil, providers.ProviderRedactAll(lastErr, credential.Password)
}

func (e *zlibraryExecutor) runAction(ctx context.Context, client *http.Client, session zlibrarySession, req contract.ExecuteRequest) (any, error) {
	origin := session.Origin
	switch req.ActionID {
	case "zlibrary.search_books":
		message, err := providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		values := url.Values{}
		values.Set("message", message)
		values.Set("limit", zlibraryStringValue(req.Input["limit"], "10"))
		values.Set("page", zlibraryStringValue(req.Input["page"], "1"))
		for _, field := range []string{"yearFrom", "yearTo", "order"} {
			if req.Input[field] != nil {
				values.Set(field, providers.ProviderStringValue(req.Input[field]))
			}
		}
		for _, field := range []string{"languages", "extensions"} {
			if items, ok := req.Input[field].([]any); ok && len(items) > 0 {
				for _, item := range items {
					values.Add(field+"[]", providers.ProviderStringValue(item))
				}
			}
		}
		if req.Input["exact"] == true {
			values.Set("e", "1")
		}
		payload, err := zlibraryCall(ctx, client, http.MethodPost, origin+"/eapi/book/search", session, values.Encode())
		if err != nil {
			return nil, err
		}
		books := zlibraryBooks(payload["books"])
		total := len(books)
		if parsed, ok := providers.ProviderInteger(payload["total"]); ok {
			total = parsed
		}
		return map[string]any{"books": books, "total": total}, nil

	case "zlibrary.get_book_metadata":
		bookID, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		bookHash, err := providers.ProviderInputString(req.Input, "hash")
		if err != nil {
			return nil, err
		}
		payload, err := zlibraryCall(ctx, client, http.MethodGet, origin+zlibraryBookPath(bookID, bookHash, ""), session, "")
		if err != nil {
			return nil, err
		}
		raw, _ := payload["book"].(map[string]any)
		if raw == nil {
			raw = payload
		}
		return map[string]any{"book": zlibraryNormalizeBook(raw)}, nil

	case "zlibrary.get_download_limits":
		payload, err := zlibraryCall(ctx, client, http.MethodGet, origin+"/eapi/user/profile", session, "")
		if err != nil {
			return nil, err
		}
		user, _ := payload["user"].(map[string]any)
		if user == nil {
			user = map[string]any{}
		}
		used := zlibraryInt(user, "downloads_today", "dailyDownloadsCount")
		allowed := zlibraryInt(user, "downloads_limit", "dailyDownloadLimit")
		remaining := allowed - used
		if remaining < 0 {
			remaining = 0
		}
		return map[string]any{"limits": map[string]any{
			"daily_amount": used, "daily_allowed": allowed, "daily_remaining": remaining,
		}}, nil

	case "zlibrary.get_recent_books":
		payload, err := zlibraryCall(ctx, client, http.MethodGet, origin+"/eapi/book/recently", session, "")
		if err != nil {
			return nil, err
		}
		return map[string]any{"books": zlibraryBooks(payload["books"])}, nil

	case "zlibrary.download_book_to_file":
		bookID, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		bookHash, err := providers.ProviderInputString(req.Input, "hash")
		if err != nil {
			return nil, err
		}
		if e.upload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Z-Library file output requires transit file storage.")
		}
		linkPayload, err := zlibraryCall(ctx, client, http.MethodGet, origin+zlibraryBookPath(bookID, bookHash, "/file"), session, "")
		if err != nil {
			return nil, err
		}
		fileInfo, _ := linkPayload["file"].(map[string]any)
		if fileInfo == nil {
			fileInfo = linkPayload
		}
		downloadLink := providers.ProviderStringOrEmpty(fileInfo["downloadLink"])
		if downloadLink == "" {
			downloadLink = providers.ProviderStringOrEmpty(fileInfo["url"])
		}
		if downloadLink == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Z-Library returned no download link for book %s.", bookID)
		}
		if strings.HasPrefix(downloadLink, "/") {
			downloadLink = origin + downloadLink
		}
		raw, _, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method: http.MethodGet,
			URL:    downloadLink,
			Headers: map[string]string{
				"accept": "application/octet-stream",
				"cookie": zlibraryCookie(session),
			},
		})
		if err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Z-Library download produced an empty file for book %s.", bookID)
		}
		contentType := http.DetectContentType(raw)
		name := zlibraryFilename(bookID)
		record, err := e.upload(ctx, req.Token, name, raw, contentType)
		if err != nil {
			return nil, err
		}
		return map[string]any{"file": map[string]any{
			"name":        record.Filename,
			"mimetype":    contentType,
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"fileId":      strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
		}}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func zlibraryLogin(ctx context.Context, client *http.Client, origin string, credential zlibraryCredential) (zlibrarySession, error) {
	body := url.Values{"email": {credential.Email}, "password": {credential.Password}}.Encode()
	payload, err := zlibraryCall(ctx, client, http.MethodPost, origin+"/eapi/user/login", zlibrarySession{}, body)
	if err != nil {
		return zlibrarySession{}, err
	}
	user, _ := payload["user"].(map[string]any)
	key := providers.ProviderStringOrEmpty(user["remix_userkey"])
	if key == "" {
		return zlibrarySession{}, providers.ProviderStatusError(http.StatusUnauthorized, "Z-Library login failed: check the email and password")
	}

	return zlibrarySession{UserID: providers.ProviderStringValue(user["id"]), UserKey: key}, nil
}

func zlibraryCall(ctx context.Context, client *http.Client, method, endpoint string, session zlibrarySession, body string) (map[string]any, error) {
	headers := map[string]string{
		"accept":       "application/json, text/plain, */*",
		"content-type": "application/x-www-form-urlencoded",
	}
	if session.UserKey != "" {
		headers["cookie"] = zlibraryCookie(session)
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: endpoint, Headers: headers, RawBody: body,
	})
	if err != nil {
		return nil, zlibraryError(status, err)
	}
	payload, err := providers.ProviderJSONObject(raw, "Z-Library")
	if err != nil {
		return nil, zlibraryAntiBotError(status)
	}
	if success, ok := providers.ProviderInteger(payload["success"]); !ok || success != 1 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = fmt.Sprintf("Z-Library request to %s failed", endpoint)
		}
		httpStatus := status
		if httpStatus < 400 {
			httpStatus = http.StatusBadGateway
		}
		if strings.Contains(endpoint, "/eapi/user/login") {
			httpStatus = http.StatusUnauthorized
		}
		return nil, providers.ProviderStatusError(httpStatus, message)
	}

	return payload, nil
}

func zlibraryValidateInput(req contract.ExecuteRequest) error {
	switch req.ActionID {
	case "zlibrary.search_books":
		_, err := providers.ProviderInputString(req.Input, "message")
		return err
	case "zlibrary.get_book_metadata", "zlibrary.download_book_to_file":
		if _, err := providers.ProviderInputString(req.Input, "id"); err != nil {
			return err
		}
		_, err := providers.ProviderInputString(req.Input, "hash")
		return err
	}

	return nil
}

func zlibraryCookie(session zlibrarySession) string {
	return "remix_userid=" + session.UserID + "; remix_userkey=" + session.UserKey
}

func zlibraryNormalizeDomain(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Z-Library EAPI domain must be an HTTPS domain without a path, query, fragment, or credentials.")
	}

	return parsed.Host, nil
}

func zlibraryDomains(configured string) []string {
	seen := map[string]bool{}
	var domains []string
	for _, candidate := range append([]string{configured}, zlibraryDefaultDomains...) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		domains = append(domains, candidate)
	}

	return domains
}

type zlibraryAntiBot struct {
	err error
}

func (a *zlibraryAntiBot) Error() string { return a.err.Error() }
func (a *zlibraryAntiBot) Unwrap() error { return a.err }

func zlibraryIsAntiBot(err error) bool {
	_, ok := err.(*zlibraryAntiBot)
	return ok
}

func zlibraryAntiBotError(status int) error {
	if status < 400 {
		status = http.StatusBadGateway
	}
	return &zlibraryAntiBot{err: providers.ProviderStatusError(status, "Z-Library returned a non-JSON response (possible anti-bot block page)")}
}

func zlibraryError(status int, err error) error {
	if status < 400 {
		status = http.StatusBadGateway
	}
	return providers.ProviderStatusError(status, err.Error())
}

func zlibraryBookPath(bookID, bookHash, suffix string) string {
	return "/eapi/book/" + url.PathEscape(bookID) + "/" + url.PathEscape(bookHash) + suffix
}

func zlibraryBooks(value any) []map[string]any {
	items, _ := value.([]any)
	books := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		books = append(books, zlibraryNormalizeBook(record))
	}

	return books
}

func zlibraryNormalizeBook(raw map[string]any) map[string]any {
	return map[string]any{
		"id":        providers.ProviderStringValue(raw["id"]),
		"title":     providers.ProviderStringOrEmpty(raw["title"]),
		"author":    providers.ProviderStringOrEmpty(raw["author"]),
		"year":      providers.ProviderStringOrEmpty(raw["year"]),
		"language":  providers.ProviderStringOrEmpty(raw["language"]),
		"extension": providers.ProviderStringOrEmpty(raw["extension"]),
		"size":      providers.ProviderStringOrEmpty(raw["filesize"]),
		"rating":    providers.ProviderStringOrEmpty(raw["rating"]),
		"quality":   providers.ProviderStringOrEmpty(raw["qualityScore"]),
		"hash":      providers.ProviderStringOrEmpty(raw["hash"]),
		"pages":     providers.ProviderStringOrEmpty(raw["pages"]),
		"isbn":      providers.ProviderStringOrEmpty(raw["isbn"]),
		"publisher": providers.ProviderStringOrEmpty(raw["publisher"]),
		"url":       providers.ProviderStringOrEmpty(raw["href"]),
		"cover":     providers.ProviderStringOrEmpty(raw["cover"]),
	}
}

func zlibraryStringValue(value any, fallback string) string {
	if value == nil {
		return fallback
	}

	return providers.ProviderStringValue(value)
}

func zlibraryInt(record map[string]any, keys ...string) int {
	for _, key := range keys {
		if parsed, ok := providers.ProviderInteger(record[key]); ok {
			return parsed
		}
	}

	return 0
}

func zlibraryFilename(bookID string) string {
	name := path.Base(strings.ReplaceAll(bookID, "\\", "/"))
	if name == "" || name == "." || name == ".." {
		return "book.bin"
	}

	return name + ".bin"
}
