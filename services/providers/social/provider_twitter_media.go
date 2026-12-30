package social

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	twitterMediaUploadURL        = "https://api.x.com/2/media/upload"
	twitterDefaultMediaChunkSize = 4 * 1024 * 1024
	twitterMaxMediaChunkSize     = 5 * 1024 * 1024
	twitterMaxMediaSegmentCount  = 1000
)

// mediaActions covers the three media upload actions.
func (e *twitterExecutor) mediaActions(ctx context.Context, req contract.ExecuteRequest, credential twitterCredential) (any, bool, error) {
	switch req.ActionID {
	case "twitter.upload_media", "twitter.upload_large_media", "twitter.get_media_upload_status":
	default:
		return nil, false, nil
	}
	token := strings.TrimSpace(credential.UserAccessToken)
	if token == "" {
		return nil, true, twitterMissingToken()
	}

	switch req.ActionID {
	case "twitter.upload_media":
		mediaBase64, err := twitterRequiredString(req.Input["mediaBase64"], "mediaBase64")
		if err != nil {
			return nil, true, err
		}
		mimeType, err := twitterRequiredString(req.Input["mimeType"], "mimeType")
		if err != nil {
			return nil, true, err
		}
		binary, err := base64.StdEncoding.DecodeString(mediaBase64)
		if err != nil {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "mediaBase64 must be valid base64")
		}
		fileName := strings.TrimSpace(twitterOptionalText(req.Input["fileName"]))
		if fileName == "" {
			fileName = "upload"
		}
		multipartBody := &providers.MultipartBody{Parts: []providers.MultipartPart{{
			Name: "media", FileName: fileName, ContentType: mimeType, Content: binary,
		}}}
		if category := strings.TrimSpace(twitterOptionalText(req.Input["mediaCategory"])); category != "" {
			multipartBody.Parts = append(multipartBody.Parts, providers.MultipartPart{Name: "media_category", Content: []byte(category)})
		}
		payload, err := e.mediaRequest(ctx, token, http.MethodPost, e.mediaUploadURL, nil, multipartBody)
		if err != nil {
			return nil, true, err
		}
		data := twitterObjectValue(payload["data"])
		mediaID, err := twitterResponseString(data["id"], "data.id")
		if err != nil {
			return nil, true, err
		}
		out := map[string]any{"id": mediaID, "raw": payload}
		if key := strings.TrimSpace(twitterOptionalText(data["media_key"])); key != "" {
			out["mediaKey"] = key
		}
		for field, name := range map[string]string{"expiresAfterSecs": "expires_after_secs", "size": "size"} {
			if number, ok := data[name].(float64); ok {
				out[field] = number
			}
		}
		return out, true, nil
	case "twitter.upload_large_media":
		return e.uploadLargeMedia(ctx, token, req.Input)
	case "twitter.get_media_upload_status":
		mediaID, err := twitterRequiredString(req.Input["mediaId"], "mediaId")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{"command": {"STATUS"}, "media_id": {mediaID}}
		payload, err := e.mediaRequest(ctx, token, http.MethodGet, e.mediaUploadURL, query, nil)
		if err != nil {
			return nil, true, err
		}
		result, err := twitterMediaUploadResult(payload, "succeeded", map[string]any{"mediaId": mediaID})
		return result, true, err
	}

	return nil, false, nil
}

func (e *twitterExecutor) uploadLargeMedia(ctx context.Context, token string, input map[string]any) (any, bool, error) {
	mediaURL, err := twitterRequiredString(input["mediaUrl"], "mediaUrl")
	if err != nil {
		return nil, true, err
	}
	parsedMediaURL, err := url.Parse(mediaURL)
	if err != nil || parsedMediaURL.Host == "" || (parsedMediaURL.Scheme != "http" && parsedMediaURL.Scheme != "https") {
		return nil, true, contract.Errorf(contract.ErrInvalidInput, "mediaUrl must be an absolute http(s) URL")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		if err := providers.CheckPublicProviderTarget(parsedMediaURL.Hostname()); err != nil {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "mediaUrl must not target a private address")
		}
	}
	mimeType, err := twitterRequiredString(input["mimeType"], "mimeType")
	if err != nil {
		return nil, true, err
	}
	mediaCategory, err := twitterRequiredString(input["mediaCategory"], "mediaCategory")
	if err != nil {
		return nil, true, err
	}
	totalBytes, err := twitterPositiveInteger(input["totalBytes"], "totalBytes")
	if err != nil {
		return nil, true, err
	}
	chunkSize := twitterDefaultMediaChunkSize
	if input["chunkSizeBytes"] != nil {
		chunkSize, err = twitterPositiveInteger(input["chunkSizeBytes"], "chunkSizeBytes")
		if err != nil {
			return nil, true, err
		}
		if chunkSize > twitterMaxMediaChunkSize {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "chunkSizeBytes must be less than or equal to %d", twitterMaxMediaChunkSize)
		}
	}
	segmentCount := (totalBytes + chunkSize - 1) / chunkSize
	if segmentCount > twitterMaxMediaSegmentCount {
		return nil, true, contract.Errorf(contract.ErrInvalidInput, "totalBytes requires %d chunks with the selected chunkSizeBytes, but X accepts at most %d chunks", segmentCount, twitterMaxMediaSegmentCount)
	}

	initializePayload, err := e.mediaRequest(ctx, token, http.MethodPost, e.mediaUploadURL+"/initialize", nil, map[string]any{
		"total_bytes": totalBytes, "media_type": mimeType, "media_category": mediaCategory,
	})
	if err != nil {
		return nil, true, err
	}
	initialized, err := twitterMediaUploadResult(initializePayload, "pending", nil)
	if err != nil {
		return nil, true, err
	}
	mediaID, _ := initialized["mediaId"].(string)
	if strings.TrimSpace(mediaID) == "" {
		return nil, true, contract.Errorf(contract.ErrProviderRequest, "twitter response is missing mediaId")
	}

	mediaRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedMediaURL.String(), nil)
	if err != nil {
		return nil, true, contract.Errorf(contract.ErrProviderRequest, "twitter media source request is invalid")
	}
	mediaResponse, err := providers.ProviderHTTPClient(ctx, e.client).Do(mediaRequest)
	if err != nil {
		return nil, true, contract.Errorf(contract.ErrProviderRequest, "twitter media source download failed: %s", err)
	}
	defer func() { _ = mediaResponse.Body.Close() }()
	if mediaResponse.StatusCode < 200 || mediaResponse.StatusCode >= 300 {
		return nil, true, providers.ProviderStatusError(mediaResponse.StatusCode, "twitter media source download failed with status "+strconv.Itoa(mediaResponse.StatusCode))
	}
	media, err := io.ReadAll(mediaResponse.Body)
	if err != nil {
		return nil, true, contract.Errorf(contract.ErrProviderRequest, "twitter media source download failed: %s", err)
	}
	if len(media) > totalBytes {
		return nil, true, contract.Errorf(contract.ErrInvalidInput, "mediaUrl yielded more than the declared totalBytes %d", totalBytes)
	}

	uploaded := 0
	segmentIndex := 0
	for uploaded < len(media) {
		end := min(uploaded+chunkSize, len(media))
		if segmentIndex >= twitterMaxMediaSegmentCount {
			return nil, true, contract.Errorf(contract.ErrInvalidInput, "media upload exceeded the X limit of %d chunks", twitterMaxMediaSegmentCount)
		}
		multipartBody := &providers.MultipartBody{Parts: []providers.MultipartPart{
			{Name: "segment_index", Content: []byte(strconv.Itoa(segmentIndex))},
			{Name: "media", FileName: "chunk", ContentType: "application/octet-stream", Content: media[uploaded:end]},
		}}
		if _, err := e.mediaRequest(ctx, token, http.MethodPost, e.mediaUploadURL+"/"+url.PathEscape(mediaID)+"/append", nil, multipartBody); err != nil {
			return nil, true, err
		}
		uploaded = end
		segmentIndex++
	}
	if uploaded != totalBytes {
		return nil, true, contract.Errorf(contract.ErrInvalidInput, "mediaUrl yielded %d bytes, expected totalBytes %d", uploaded, totalBytes)
	}

	finalizePayload, err := e.mediaRequest(ctx, token, http.MethodPost, e.mediaUploadURL+"/"+url.PathEscape(mediaID)+"/finalize", nil, nil)
	if err != nil {
		return nil, true, err
	}
	result, err := twitterMediaUploadResult(finalizePayload, "succeeded", map[string]any{
		"expiresAfterSecs": initialized["expiresAfterSecs"],
		"mediaId":          mediaID,
		"mediaKey":         initialized["mediaKey"],
		"size":             float64(uploaded),
	})

	return result, true, err
}

// mediaRequest sends a JSON or multipart request to the media endpoints and
// maps failures onto the shared Twitter error codes.
func (e *twitterExecutor) mediaRequest(ctx context.Context, token, method, target string, query url.Values, body any) (map[string]any, error) {
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: map[string]string{"authorization": "Bearer " + token, "accept": "application/json"}}
	switch typed := body.(type) {
	case *providers.MultipartBody:
		call.Multipart = typed
	case map[string]any:
		call.Body = typed
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "twitter request failed: %s", err)
	}
	payload, parseErr := twitterPayload(raw)
	if status < 200 || status >= 300 {
		return nil, twitterAPIError(status, payload, false)
	}
	if parseErr != nil {
		return nil, parseErr
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "twitter returned an invalid response")
	}

	return envelope, nil
}

func twitterMediaUploadResult(payload map[string]any, fallbackState string, fallbacks map[string]any) (map[string]any, error) {
	data := twitterObjectValue(payload["data"])
	if len(data) == 0 {
		data = payload
	}
	processingInfo := twitterObjectValue(data["processing_info"])
	mediaID := ""
	for _, value := range []any{data["id"], data["media_id"], fallbacks["mediaId"]} {
		if text := strings.TrimSpace(twitterString(value)); text != "" {
			mediaID = text
			break
		}
	}
	if mediaID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "twitter response is missing media id")
	}
	state := twitterMediaState(processingInfo["state"], fallbackState)
	out := map[string]any{"mediaId": mediaID, "state": state, "raw": payload}
	for field, sources := range map[string][]any{
		"expiresAfterSecs": {data["expires_after_secs"], fallbacks["expiresAfterSecs"]},
		"size":             {data["size"], fallbacks["size"]},
		"progressPercent":  {processingInfo["progress_percent"]},
		"checkAfterSecs":   {processingInfo["check_after_secs"]},
	} {
		for _, value := range sources {
			if number, ok := value.(float64); ok {
				out[field] = number
				break
			}
		}
	}
	mediaKey := data["media_key"]
	if mediaKey == nil {
		mediaKey = fallbacks["mediaKey"]
	}
	if text := strings.TrimSpace(twitterString(mediaKey)); text != "" {
		out["mediaKey"] = text
	}
	if len(processingInfo) > 0 {
		out["processingInfo"] = processingInfo
	}

	return out, nil
}

func twitterMediaState(value any, fallback string) string {
	switch value {
	case "pending", "in_progress", "succeeded", "failed":
		return value.(string)
	case "success", "complete", "completed":
		return "succeeded"
	case "error":
		return "failed"
	}

	return fallback
}

func twitterResponseString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "twitter response is missing %s", field)
	}

	return strings.TrimSpace(text), nil
}

func twitterPositiveInteger(value any, field string) (int, error) {
	number, ok := value.(float64)
	if !ok || number <= 0 || number != float64(int(number)) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", field)
	}

	return int(number), nil
}
