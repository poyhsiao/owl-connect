package ai

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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
	jimengAPIHost      = "visual.volcengineapi.com"
	jimengAPIBaseURL   = "https://" + jimengAPIHost
	jimengRegion       = "cn-north-1"
	jimengService      = "cv"
	jimengAPIVersion   = "2022-08-31"
	jimengSubmitAction = "CVSync2AsyncSubmitTask"
	jimengResultAction = "CVSync2AsyncGetResult"
	jimengSuccessCode  = 10000
)

type jimengActionSpec struct {
	kind   string // submit_* or get_*_result
	reqKey string
}

var jimengActions = map[string]jimengActionSpec{
	"jimeng_ai.submit_image_generation_4_0":                          {"image", "jimeng_t2i_v40"},
	"jimeng_ai.get_image_generation_4_0_result":                      {"get_image", "jimeng_t2i_v40"},
	"jimeng_ai.submit_image_generation_4_6":                          {"image", "jimeng_seedream46_cvtob"},
	"jimeng_ai.get_image_generation_4_6_result":                      {"get_image", "jimeng_seedream46_cvtob"},
	"jimeng_ai.submit_smart_upscale":                                 {"upscale", "jimeng_i2i_seed3_tilesr_cvtob"},
	"jimeng_ai.get_smart_upscale_result":                             {"get_image", "jimeng_i2i_seed3_tilesr_cvtob"},
	"jimeng_ai.submit_text_to_image_3_1":                             {"text_image", "jimeng_t2i_v31"},
	"jimeng_ai.get_text_to_image_3_1_result":                         {"get_image", "jimeng_t2i_v31"},
	"jimeng_ai.submit_text_to_image_3_0":                             {"text_image", "jimeng_t2i_v30"},
	"jimeng_ai.get_text_to_image_3_0_result":                         {"get_image", "jimeng_t2i_v30"},
	"jimeng_ai.submit_video_generation_3_0_pro":                      {"video_pro", "jimeng_ti2v_v30_pro"},
	"jimeng_ai.get_video_generation_3_0_pro_result":                  {"get_video", "jimeng_ti2v_v30_pro"},
	"jimeng_ai.submit_video_generation_3_0_720p":                     {"video_text", "jimeng_t2v_v30"},
	"jimeng_ai.get_video_generation_3_0_720p_result":                 {"get_video", "jimeng_t2v_v30"},
	"jimeng_ai.submit_video_generation_3_0_1080p":                    {"video_text", "jimeng_t2v_v30_1080p"},
	"jimeng_ai.get_video_generation_3_0_1080p_result":                {"get_video", "jimeng_t2v_v30_1080p"},
	"jimeng_ai.submit_image_to_video_first_frame_3_0_720p":           {"video_image", "jimeng_i2v_first_v30"},
	"jimeng_ai.get_image_to_video_first_frame_3_0_720p_result":       {"get_video", "jimeng_i2v_first_v30"},
	"jimeng_ai.submit_image_to_video_first_tail_frame_3_0_720p":      {"video_image", "jimeng_i2v_first_tail_v30"},
	"jimeng_ai.get_image_to_video_first_tail_frame_3_0_720p_result":  {"get_video", "jimeng_i2v_first_tail_v30"},
	"jimeng_ai.submit_image_to_video_first_frame_3_0_1080p":          {"video_image", "jimeng_i2v_first_v30_1080"},
	"jimeng_ai.get_image_to_video_first_frame_3_0_1080p_result":      {"get_video", "jimeng_i2v_first_v30_1080"},
	"jimeng_ai.submit_image_to_video_first_tail_frame_3_0_1080p":     {"video_image", "jimeng_i2v_first_tail_v30_1080"},
	"jimeng_ai.get_image_to_video_first_tail_frame_3_0_1080p_result": {"get_video", "jimeng_i2v_first_tail_v30_1080"},
	"jimeng_ai.submit_smart_video_agent_1_0":                         {"smart_video", "pippit_iv2v_cvtob"},
	"jimeng_ai.get_smart_video_agent_1_0_result":                     {"get_video", "pippit_iv2v_cvtob"},
	"jimeng_ai.submit_smart_video_agent_2_0_with_reference":          {"smart_video", "pippit_iv2v_v20_cvtob_with_vinput"},
	"jimeng_ai.get_smart_video_agent_2_0_with_reference_result":      {"get_video", "pippit_iv2v_v20_cvtob_with_vinput"},
	"jimeng_ai.submit_smart_video_agent_2_0_without_reference":       {"smart_video", "pippit_iv2v_v20_cvtob"},
	"jimeng_ai.get_smart_video_agent_2_0_without_reference_result":   {"get_video", "pippit_iv2v_v20_cvtob"},
	"jimeng_ai.submit_marketing_video_agent":                         {"marketing_video", "pippit_iv2v_cvtob_master"},
	"jimeng_ai.get_marketing_video_agent_result":                     {"get_video", "pippit_iv2v_cvtob_master"},
}

type jimengCredential struct {
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	SessionToken    string `json:"sessionToken"`
}

type jimengExecutor struct {
	client  *http.Client
	baseURL string
}

func NewJimengAIExecutor() *jimengExecutor {
	return &jimengExecutor{client: http.DefaultClient, baseURL: jimengAPIBaseURL}
}

func (e *jimengExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := jimengActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var cred jimengCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The jimeng_ai Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The jimeng_ai Connection credential must be a JSON object.")
	}
	cred.AccessKeyID = strings.TrimSpace(cred.AccessKeyID)
	cred.SecretAccessKey = strings.TrimSpace(cred.SecretAccessKey)
	cred.SessionToken = strings.TrimSpace(cred.SessionToken)
	if cred.AccessKeyID == "" || cred.SecretAccessKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "jimeng_ai needs accessKeyId and secretAccessKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	apiAction, body, err := jimengBuildRequest(spec, input)
	if err != nil {
		return nil, err
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
	}
	target := strings.TrimRight(e.baseURL, "/") + "/?" + jimengCanonicalQuery(apiAction)
	headers, err := jimengSignedHeaders(cred, "POST", "/", jimengCanonicalQuery(apiAction), string(rawBody))
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(string(rawBody)))
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	for name, value := range headers {
		httpReq.Header.Set(name, value)
	}
	httpReq.Host = jimengAPIHost
	response, err := providers.ProviderHTTPClient(ctx, e.client).Do(httpReq)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Jimeng AI request failed: %s.", err), cred.SecretAccessKey)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, providers.ProviderMaxResponseBytes+1))
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Reading the Jimeng AI response failed."), cred.SecretAccessKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message := jimengErrorMessage(payload, fmt.Sprintf("Jimeng AI request failed with HTTP %d", response.StatusCode))
		status := response.StatusCode
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrCredentialInvalid, "%s", message), cred.SecretAccessKey)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), cred.SecretAccessKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Jimeng AI returned invalid JSON."), cred.SecretAccessKey)
	}
	if jimengIsCredentialError(record) {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrCredentialInvalid, "%s", jimengErrorMessage(record, "Jimeng AI credential is invalid.")), cred.SecretAccessKey)
	}
	if code, ok := jimengBusinessCode(record); ok && code != jimengSuccessCode {
		message := jimengErrorMessage(record, "Jimeng AI request failed.")
		status := http.StatusBadGateway
		if code == 50429 || code == 50430 {
			status = http.StatusTooManyRequests
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), cred.SecretAccessKey)
	}
	result, err := jimengNormalizeOutput(spec, record, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.SecretAccessKey)
	}
	return result, nil
}

func jimengBuildRequest(spec jimengActionSpec, input map[string]any) (string, map[string]any, error) {
	if strings.HasPrefix(spec.kind, "get_") {
		taskID, err := providers.ProviderInputString(input, "task_id")
		if err != nil {
			return "", nil, err
		}
		body := map[string]any{"req_key": spec.reqKey, "task_id": taskID}
		if spec.kind == "get_image" {
			reqJSON := map[string]any{"return_url": true}
			for _, key := range []string{"logo_info", "aigc_meta"} {
				if value, ok := input[key]; ok && value != nil {
					reqJSON[key] = value
				}
			}
			encoded, _ := json.Marshal(reqJSON)
			body["req_json"] = string(encoded)
		}
		return jimengResultAction, body, nil
	}
	body := map[string]any{"req_key": spec.reqKey}
	copyFields := func(fields ...string) {
		for _, field := range fields {
			if value, ok := input[field]; ok && value != nil {
				body[field] = value
			}
		}
	}
	switch spec.kind {
	case "image":
		copyFields("image_urls", "prompt", "size", "width", "height", "scale", "force_single",
			"min_ratio", "max_ratio", "callback_url", "return_url")
		for _, key := range []string{"logo_info", "aigc_meta"} {
			if value, ok := input[key]; ok && value != nil {
				encoded, _ := json.Marshal(value)
				body[key] = string(encoded)
			}
		}
	case "text_image":
		copyFields("prompt", "use_pre_llm", "seed", "width", "height")
	case "upscale":
		imageURL, err := providers.ProviderInputString(input, "image_url")
		if err != nil {
			return "", nil, err
		}
		body["image_urls"] = []string{imageURL}
		copyFields("resolution", "scale")
	case "video_pro":
		if providers.ProviderOptionalString(input, "prompt") == "" {
			if _, ok := input["image_urls"].([]any); !ok {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "prompt is required when no reference image is provided.")
			}
		}
		copyFields("prompt", "image_urls", "seed", "frames", "aspect_ratio")
	case "video_text":
		copyFields("prompt", "seed", "frames", "aspect_ratio")
	case "video_image":
		copyFields("prompt", "image_urls", "seed", "frames", "aspect_ratio")
	case "smart_video":
		copyFields("prompt", "img_url_list", "video_url_list", "duration", "ratio", "language")
	case "marketing_video":
		copyFields("product_name", "product_img_url_list", "model_img_url_list")
	}
	return jimengSubmitAction, body, nil
}

func jimengCanonicalQuery(action string) string {
	return "Action=" + action + "&Version=" + jimengAPIVersion
}

func jimengURIEscape(value string) string {
	return strings.NewReplacer(
		"!", "%21", "'", "%27", "(", "%28", ")", "%29", "*", "%2A",
	).Replace(url.QueryEscape(value))
}

func jimengSHA256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func jimengHMAC(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func jimengSignedHeaders(cred jimengCredential, method, path, query, body string) (map[string]string, error) {
	xDate := time.Now().UTC().Format("20060102T150405Z")
	dateStamp := xDate[:8]
	payloadHash := jimengSHA256Hex(body)
	headers := map[string]string{
		"content-type":     "application/json",
		"host":             jimengAPIHost,
		"x-content-sha256": payloadHash,
		"x-date":           xDate,
	}
	if cred.SessionToken != "" {
		headers["x-security-token"] = cred.SessionToken
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name)
		canonicalHeaders.WriteString(":")
		canonicalHeaders.WriteString(headers[name])
		canonicalHeaders.WriteString("\n")
	}
	canonicalRequest := strings.Join([]string{
		method, path, query, canonicalHeaders.String(), strings.Join(names, ";"), payloadHash,
	}, "\n")
	scope := dateStamp + "/" + jimengRegion + "/" + jimengService + "/request"
	stringToSign := strings.Join([]string{
		"HMAC-SHA256", xDate, scope, jimengSHA256Hex(canonicalRequest),
	}, "\n")
	key := jimengHMAC([]byte(cred.SecretAccessKey), dateStamp)
	key = jimengHMAC(key, jimengRegion)
	key = jimengHMAC(key, jimengService)
	key = jimengHMAC(key, "request")
	signature := hex.EncodeToString(jimengHMAC(key, stringToSign))
	headers["authorization"] = fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		cred.AccessKeyID, scope, strings.Join(names, ";"), signature)
	return headers, nil
}

func jimengBusinessCode(record map[string]any) (int, bool) {
	code, ok := record["code"]
	if !ok {
		return 0, false
	}
	switch typed := code.(type) {
	case float64:
		return int(typed), true
	case string:
		parsed, err := strconv.Atoi(typed)
		return parsed, err == nil
	}
	return 0, false
}

func jimengIsCredentialError(record map[string]any) bool {
	values := []string{}
	for _, key := range []string{"code", "Code", "error_code", "message", "Message", "error"} {
		values = append(values, providers.ProviderStringOrEmpty(record[key]))
	}
	meta := map[string]any{}
	if responseMeta, ok := record["ResponseMetadata"].(map[string]any); ok {
		meta, _ = responseMeta["Error"].(map[string]any)
	}
	values = append(values, providers.ProviderStringOrEmpty(meta["Code"]), providers.ProviderStringOrEmpty(meta["Message"]))
	for _, text := range values {
		for _, fragment := range []string{"AuthFailure", "AccessDenied", "InvalidAccessKey", "SignatureDoesNotMatch", "Unauthorized", "Forbidden"} {
			if strings.Contains(text, fragment) {
				return true
			}
		}
	}
	return false
}

func jimengErrorMessage(payload any, fallback string) string {
	record, _ := payload.(map[string]any)
	if record == nil {
		return fallback
	}
	meta := map[string]any{}
	if responseMeta, ok := record["ResponseMetadata"].(map[string]any); ok {
		meta, _ = responseMeta["Error"].(map[string]any)
	}
	code := providers.ProviderStringOrEmpty(record["Code"])
	if code == "" {
		code = providers.ProviderStringOrEmpty(record["error_code"])
	}
	if code == "" {
		code = providers.ProviderStringOrEmpty(meta["Code"])
	}
	if n, ok := jimengBusinessCode(record); ok {
		code = strconv.Itoa(n)
	}
	message := providers.ProviderStringOrEmpty(record["message"])
	if message == "" {
		message = providers.ProviderStringOrEmpty(record["Message"])
	}
	if message == "" {
		message = providers.ProviderStringOrEmpty(record["error"])
	}
	if message == "" {
		message = providers.ProviderStringOrEmpty(meta["Message"])
	}
	if message == "" {
		message = fallback
	}
	if code != "" {
		return message + " (" + code + ")"
	}
	return message
}

func jimengStripBase64(value any) any {
	switch typed := value.(type) {
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, jimengStripBase64(item))
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for key, item := range typed {
			if key == "binary_data_base64" || key == "image_base64" {
				continue
			}
			out[key] = jimengStripBase64(item)
		}
		return out
	default:
		return value
	}
}

func jimengNormalizeOutput(spec jimengActionSpec, record map[string]any, input map[string]any) (map[string]any, error) {
	data, _ := record["data"].(map[string]any)
	out := map[string]any{
		"request_id":   providers.ProviderNullableString(record["request_id"]),
		"message":      providers.ProviderNullableString(record["message"]),
		"time_elapsed": providers.ProviderNullableString(record["time_elapsed"]),
		"raw":          jimengStripBase64(record),
	}
	if spec.kind == "get_video" || spec.kind == "get_image" {
		taskID, _ := providers.ProviderInputString(input, "task_id")
		status := providers.ProviderStringOrEmpty(data["status"])
		if status == "" {
			status = "unknown"
		}
		out["task_id"] = taskID
		out["status"] = status
		out["is_done"] = status == "done"
		if spec.kind == "get_image" {
			urls := make([]string, 0)
			for _, item := range jimengSlice(data["image_urls"]) {
				if text, ok := item.(string); ok {
					urls = append(urls, text)
				}
			}
			out["image_urls"] = urls
		} else {
			out["video_url"] = providers.ProviderNullableString(data["video_url"])
		}
		return out, nil
	}
	taskID := providers.ProviderStringOrEmpty(record["task_id"])
	if taskID == "" {
		taskID = providers.ProviderStringOrEmpty(data["task_id"])
	}
	if taskID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jimeng submit response did not include task_id.")
	}
	out["task_id"] = taskID
	return out, nil
}

func jimengSlice(value any) []any {
	items, _ := value.([]any)
	return items
}
