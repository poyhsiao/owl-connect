package comms

import (
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"app/services/contract"
	"app/services/providers"
)

const (
	weixinBotBaseURL = "https://ilinkai.weixin.qq.com"
	weixinCDNBaseURL = "https://novac2c.cdn.weixin.qq.com/c2c"
)

type weixinBotCredential struct {
	BotToken  string `json:"botToken"`
	AccountID string `json:"accountId"`
}

type weixinBotExecutor struct {
	client      *http.Client
	baseURL     string
	cdnBaseURL  string
	upload      providers.TransitUploader
	readTransit providers.TransitReader
}

func NewWeixinBotExecutor(upload providers.TransitUploader, readTransit providers.TransitReader) *weixinBotExecutor {
	return &weixinBotExecutor{
		client:      http.DefaultClient,
		baseURL:     weixinBotBaseURL,
		cdnBaseURL:  weixinCDNBaseURL,
		upload:      upload,
		readTransit: readTransit,
	}
}

func (e *weixinBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "weixin_bot.get_updates", "weixin_bot.send_message", "weixin_bot.send_media",
		"weixin_bot.download_media", "weixin_bot.send_typing":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential weixinBotCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Weixin Bot Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Weixin Bot Connection credential must be a JSON object.")
	}
	credential.BotToken = strings.TrimSpace(credential.BotToken)
	credential.AccountID = strings.TrimSpace(credential.AccountID)
	if credential.BotToken == "" || credential.AccountID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "botToken and accountId are required.")
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = weixinBotBaseURL
	}
	cdn := strings.TrimRight(e.cdnBaseURL, "/")
	if cdn == "" {
		cdn = weixinCDNBaseURL
	}

	call := func(path string, body map[string]any) (map[string]any, error) {
		return e.call(ctx, client, base+path, credential.BotToken, body)
	}

	switch req.ActionID {
	case "weixin_bot.get_updates":
		payload, err := call("/ilink/bot/getupdates", map[string]any{
			"get_updates_buf": providers.ProviderOptionalString(req.Input, "cursor"),
			"base_info":       weixinBaseInfo(),
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.BotToken)
		}
		messages := payload["msgs"]
		if messages == nil {
			messages = []any{}
		}
		return map[string]any{
			"messages":             messages,
			"nextCursor":           providers.ProviderNullableString(payload["get_updates_buf"]),
			"longPollingTimeoutMs": payload["longpolling_timeout_ms"],
		}, nil

	case "weixin_bot.send_message":
		toUserID, err := providers.ProviderInputString(req.Input, "toUserId")
		if err != nil {
			return nil, err
		}
		contextToken, err := providers.ProviderInputString(req.Input, "contextToken")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		payload, err := weixinSendItem(call, toUserID, contextToken, map[string]any{
			"type":      1,
			"text_item": map[string]any{"text": text},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.BotToken)
		}

		return map[string]any{"messageId": providers.ProviderNullableString(payload["message_id"])}, nil

	case "weixin_bot.send_typing":
		userID, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		contextToken, err := providers.ProviderInputString(req.Input, "contextToken")
		if err != nil {
			return nil, err
		}
		status, err := providers.ProviderInputString(req.Input, "status")
		if err != nil {
			return nil, err
		}
		if status != "typing" && status != "cancel" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "status must be typing or cancel.")
		}
		config, err := call("/ilink/bot/getconfig", map[string]any{
			"ilink_user_id": userID, "context_token": contextToken, "base_info": weixinBaseInfo(),
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.BotToken)
		}
		ticket := providers.ProviderStringOrEmpty(config["typing_ticket"])
		if ticket == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin get config response is missing typing_ticket.")
		}
		typingStatus := 2
		if status == "typing" {
			typingStatus = 1
		}
		if _, err := call("/ilink/bot/sendtyping", map[string]any{
			"ilink_user_id": userID, "typing_ticket": ticket, "status": typingStatus, "base_info": weixinBaseInfo(),
		}); err != nil {
			return nil, providers.ProviderRedactError(err, credential.BotToken)
		}

		return map[string]any{"status": status}, nil

	case "weixin_bot.send_media":
		return e.sendMedia(ctx, client, base, cdn, credential.BotToken, call, req)

	case "weixin_bot.download_media":
		return e.downloadMedia(ctx, client, cdn, credential.BotToken, req)
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func (e *weixinBotExecutor) call(ctx context.Context, client *http.Client, endpoint, token string, body map[string]any) (map[string]any, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Weixin Bot input could not be encoded.")
	}
	var randomBytes [4]byte
	_, _ = rand.Read(randomBytes[:])
	uin := base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(randomBytes[0])<<24|uint64(randomBytes[1])<<16|uint64(randomBytes[2])<<8|uint64(randomBytes[3]), 10)))
	headers := map[string]string{
		"AuthorizationType":       "ilink_bot_token",
		"authorization":           "Bearer " + token,
		"iLink-App-Id":            "bot",
		"iLink-App-ClientVersion": "65536",
		"X-WECHAT-UIN":            uin,
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: endpoint, Headers: headers, RawBody: string(encoded),
	})
	if err != nil {
		return nil, weixinBotStatusError(status, err)
	}
	payload, err := providers.ProviderJSONObject(raw, "Weixin Bot")
	if err != nil {
		return nil, weixinBotStatusError(status, err)
	}
	ret, retPresent, err := providers.ProviderOptionalInt(payload, "ret")
	if err != nil {
		return nil, err
	}
	errcode, codePresent, err := providers.ProviderOptionalInt(payload, "errcode")
	if err != nil {
		return nil, err
	}
	failure := 0
	if retPresent && ret != 0 {
		failure = ret
	} else if codePresent && errcode != 0 {
		failure = errcode
	}
	if failure != 0 {
		message := providers.ProviderJSONErrorMessage(raw, "errmsg", "message")
		if message == "" {
			message = fmt.Sprintf("Weixin Bot failed with code %d", failure)
		}
		if failure == -14 {
			return nil, providers.ProviderStatusError(http.StatusUnauthorized, message+". Run the QR login example again to reconnect.")
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status < 200 || status >= 300 {
		return nil, weixinBotStatusError(status, fmt.Errorf("Weixin Bot request failed with status %d", status))
	}

	return payload, nil
}

func (e *weixinBotExecutor) sendMedia(ctx context.Context, client *http.Client, base, cdn, token string, call func(string, map[string]any) (map[string]any, error), req contract.ExecuteRequest) (any, error) {
	toUserID, err := providers.ProviderInputString(req.Input, "toUserId")
	if err != nil {
		return nil, err
	}
	contextToken, err := providers.ProviderInputString(req.Input, "contextToken")
	if err != nil {
		return nil, err
	}
	kind, err := providers.ProviderInputString(req.Input, "mediaType")
	if err != nil {
		return nil, err
	}
	if kind != "image" && kind != "video" && kind != "file" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "mediaType must be image, video, or file.")
	}
	name, plaintext, err := e.inputBytes(ctx, req)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin Bot could not generate a media key.")
	}
	ciphertext, err := weixinAESECB(key, plaintext, true)
	if err != nil {
		return nil, err
	}
	filekey := make([]byte, 16)
	if _, err := rand.Read(filekey); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin Bot could not generate a file key.")
	}
	sum := md5.Sum(plaintext)
	mediaType := 3
	if kind == "image" {
		mediaType = 1
	} else if kind == "video" {
		mediaType = 2
	}
	upload, err := call("/ilink/bot/getuploadurl", map[string]any{
		"filekey":       hex.EncodeToString(filekey),
		"media_type":    mediaType,
		"to_user_id":    toUserID,
		"rawsize":       len(plaintext),
		"rawfilemd5":    hex.EncodeToString(sum[:]),
		"filesize":      len(ciphertext),
		"no_need_thumb": true,
		"aeskey":        hex.EncodeToString(key),
		"base_info":     weixinBaseInfo(),
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, hex.EncodeToString(key))
	}
	uploadURL := weixinCDNURL(cdn, "upload", upload["upload_full_url"], upload["upload_param"], hex.EncodeToString(filekey))
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:         http.MethodPost,
		URL:            uploadURL,
		Headers:        map[string]string{"content-type": "application/octet-stream"},
		RawBody:        string(ciphertext),
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, hex.EncodeToString(key))
	}
	encryptedParam := responseHeader.Get("x-encrypted-param")
	if encryptedParam == "" {
		var envelope map[string]any
		if json.Unmarshal(raw, &envelope) == nil {
			encryptedParam = providers.ProviderStringOrEmpty(envelope["encrypted_param"])
		}
	}
	if encryptedParam == "" {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Weixin CDN upload failed with HTTP %d", status), token, hex.EncodeToString(key))
	}
	if caption := providers.ProviderOptionalString(req.Input, "caption"); caption != "" {
		if _, err := weixinSendItem(call, toUserID, contextToken, map[string]any{
			"type": 1, "text_item": map[string]any{"text": caption},
		}); err != nil {
			return nil, providers.ProviderRedactAll(err, token, hex.EncodeToString(key))
		}
	}
	media := map[string]any{
		"encrypt_query_param": encryptedParam,
		"aes_key":             base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(key))),
		"encrypt_type":        1,
	}
	var item map[string]any
	switch kind {
	case "image":
		item = map[string]any{"type": 2, "image_item": map[string]any{"media": media, "mid_size": len(ciphertext)}}
	case "video":
		item = map[string]any{"type": 5, "video_item": map[string]any{"media": media, "video_size": len(ciphertext)}}
	default:
		item = map[string]any{"type": 4, "file_item": map[string]any{"media": media, "file_name": name, "len": strconv.Itoa(len(plaintext))}}
	}
	result, err := weixinSendItem(call, toUserID, contextToken, item)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, hex.EncodeToString(key))
	}

	return map[string]any{"messageId": providers.ProviderNullableString(result["message_id"])}, nil
}

func (e *weixinBotExecutor) downloadMedia(ctx context.Context, client *http.Client, cdn, token string, req contract.ExecuteRequest) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin Bot file output requires transit file storage.")
	}
	item, ok := req.Input["item"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "item must be a Weixin media object.")
	}
	field, name, mimeType := weixinMediaDetails(item)
	if field == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "item must contain image, voice, file, or video media.")
	}
	content, _ := item[field].(map[string]any)
	if content == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "item.%s must be an object.", field)
	}
	media, _ := content["media"].(map[string]any)
	if media == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "item.%s.media is required.", field)
	}
	downloadURL := weixinCDNURL(cdn, "download", media["full_url"], media["encrypt_query_param"], "")
	var key []byte
	if field == "image_item" {
		if text := providers.ProviderStringOrEmpty(content["aeskey"]); text != "" {
			key, _ = hex.DecodeString(text)
		}
	}
	if len(key) != 16 {
		decoded, _ := base64.StdEncoding.DecodeString(providers.ProviderStringOrEmpty(media["aes_key"]))
		if len(decoded) == 32 {
			key, _ = hex.DecodeString(string(decoded))
		} else {
			key = decoded
		}
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodGet, URL: downloadURL, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, token)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Weixin CDN download failed with HTTP %d", status), token)
	}
	contentDisposition := responseHeader.Get("content-disposition")
	if named := weixinFilenameFromDisposition(contentDisposition); named != "" {
		name = named
	}
	bytes := raw
	if len(key) == 16 {
		if len(bytes)%aes.BlockSize != 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin media ciphertext is invalid.")
		}
		bytes, err = weixinAESECB(key, bytes, false)
		if err != nil {
			return nil, providers.ProviderRedactError(err, token)
		}
	} else if key != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin media AES key is invalid.")
	}
	if detected := http.DetectContentType(bytes); strings.HasPrefix(detected, "image/") {
		mimeType = detected
	}
	if requested := providers.ProviderOptionalString(req.Input, "name"); requested != "" {
		name = requested
	}
	limit := int64(25 * 1024 * 1024)
	if int64(len(bytes)) > limit {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Weixin media is too large.")
	}
	record, err := e.upload(ctx, req.Token, name, bytes, mimeType)
	if err != nil {
		return nil, err
	}

	return map[string]any{"file": map[string]any{
		"fileId":      strconv.FormatInt(record.ID, 10),
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		"name":        name,
		"mimeType":    mimeType,
		"sizeBytes":   record.Size,
	}}, nil
}

func (e *weixinBotExecutor) inputBytes(ctx context.Context, req contract.ExecuteRequest) (string, []byte, error) {
	file, ok := req.Input["file"].(map[string]any)
	if !ok {
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "file is required.")
	}
	name := providers.ProviderStringOrEmpty(file["name"])
	if name == "" {
		name = providers.ProviderStringOrEmpty(file["filename"])
	}
	if content := providers.ProviderStringOrEmpty(file["content_base64"]); content != "" {
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "file.content_base64 must be valid base64.")
		}
		if name == "" {
			name = "weixin-file.bin"
		}
		return name, decoded, nil
	}
	if fileID, ok := providers.ProviderInteger(file["fileId"]); ok && e.readTransit != nil {
		record, body, err := e.readTransit(ctx, req.Token, int64(fileID))
		if err != nil {
			return "", nil, err
		}
		if name == "" {
			name = record.Filename
		}
		return name, body, nil
	}

	return "", nil, contract.Errorf(contract.ErrInvalidInput, "file must include content_base64 or fileId.")
}

func weixinBaseInfo() map[string]any {
	return map[string]any{"channel_version": "1.0.0", "bot_agent": "oomol-connect/0.1"}
}

func weixinSendItem(call func(string, map[string]any) (map[string]any, error), toUserID, contextToken string, item map[string]any) (map[string]any, error) {
	return call("/ilink/bot/sendmessage", map[string]any{
		"msg": map[string]any{
			"from_user_id":  "",
			"to_user_id":    toUserID,
			"client_id":     uuid.NewString(),
			"message_type":  2,
			"message_state": 2,
			"context_token": contextToken,
			"item_list":     []any{item},
		},
		"base_info": weixinBaseInfo(),
	})
}

func weixinCDNURL(cdn, operation string, fullURL, encryptedParam, filekey any) string {
	if direct := providers.ProviderStringOrEmpty(fullURL); direct != "" {
		return direct
	}
	param := providers.ProviderStringOrEmpty(encryptedParam)
	if param == "" {
		return ""
	}
	values := url.Values{"encrypted_query_param": {param}}
	if key, ok := filekey.(string); ok && key != "" {
		values.Set("filekey", key)
	}

	return cdn + "/" + operation + "?" + values.Encode()
}

func weixinMediaDetails(item map[string]any) (field, name, mimeType string) {
	mediaType := providers.ProviderStringValue(item["type"])
	switch mediaType {
	case "2":
		return "image_item", "weixin-image.jpg", "image/jpeg"
	case "3":
		return "voice_item", "weixin-voice.silk", "audio/silk"
	case "4":
		content, _ := item["file_item"].(map[string]any)
		name = providers.ProviderStringOrEmpty(content["file_name"])
		if name == "" {
			name = "weixin-file.bin"
		}
		return "file_item", name, "application/octet-stream"
	case "5":
		return "video_item", "weixin-video.mp4", "video/mp4"
	}

	return "", "", ""
}

func weixinAESECB(key, data []byte, encrypt bool) ([]byte, error) {
	cipher, err := aes.NewCipher(key)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin media AES key is invalid.")
	}
	if encrypt {
		padding := aes.BlockSize - len(data)%aes.BlockSize
		padded := append(append([]byte{}, data...), bytesRepeat(byte(padding), padding)...)
		out := make([]byte, len(padded))
		for offset := 0; offset < len(padded); offset += aes.BlockSize {
			cipher.Encrypt(out[offset:offset+aes.BlockSize], padded[offset:offset+aes.BlockSize])
		}
		return out, nil
	}
	out := make([]byte, len(data))
	for offset := 0; offset < len(data); offset += aes.BlockSize {
		cipher.Decrypt(out[offset:offset+aes.BlockSize], data[offset:offset+aes.BlockSize])
	}
	if len(out) > 0 {
		padding := int(out[len(out)-1])
		if padding == 0 || padding > aes.BlockSize || padding > len(out) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Weixin media ciphertext is invalid.")
		}
		out = out[:len(out)-padding]
	}

	return out, nil
}

func weixinFilenameFromDisposition(value string) string {
	for _, part := range strings.Split(value, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(part), "filename=") {
			name := strings.Trim(strings.TrimSpace(part[len("filename="):]), `"'`)
			if slash := strings.LastIndexAny(name, "/\\"); slash >= 0 {
				name = name[slash+1:]
			}
			return name
		}
	}

	return ""
}

func bytesRepeat(value byte, count int) []byte {
	out := make([]byte, count)
	for i := range out {
		out[i] = value
	}
	return out
}

func weixinBotStatusError(status int, err error) error {
	if status < 400 {
		status = http.StatusBadGateway
	}
	return providers.ProviderStatusError(status, err.Error())
}
