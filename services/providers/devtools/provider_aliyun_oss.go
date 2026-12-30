package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const aliyunOSSMaxSourceBytes = 20 * 1024 * 1024

type aliyunOSSExecutor struct {
	client        *http.Client
	endpoint      string
	uploadTransit providers.TransitUploader
	now           func() time.Time
}

func NewAliyunOSSExecutor(uploadTransit providers.TransitUploader) *aliyunOSSExecutor {
	return &aliyunOSSExecutor{client: http.DefaultClient, uploadTransit: uploadTransit, now: time.Now}
}

type aliyunOSSBucket struct {
	Name         string `json:"name" xml:"Name"`
	Region       string `json:"region" xml:"Region"`
	CreationDate string `json:"creationDate" xml:"CreationDate"`
	StorageClass string `json:"storageClass" xml:"StorageClass"`
}

type aliyunOSSObject struct {
	Name         string `json:"name" xml:"Key"`
	URL          string `json:"url"`
	LastModified string `json:"lastModified" xml:"LastModified"`
	ETag         string `json:"etag" xml:"ETag"`
	Type         string `json:"type" xml:"Type"`
	Size         int64  `json:"size" xml:"Size"`
	StorageClass string `json:"storageClass" xml:"StorageClass"`
	Owner        any    `json:"owner"`
}

type aliyunOSSOwner struct {
	ID          string `json:"id" xml:"ID"`
	DisplayName string `json:"displayName" xml:"DisplayName"`
}

func (e *aliyunOSSExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := parseAliyunCustomCredential(req.Credentials, "Alibaba Cloud OSS", "accessKeyId", "accessKeySecret", "endpoint")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	endpoint, err := aliyunOSSResolveEndpoint(input, cred.values["endpoint"], e.endpoint)
	if err != nil {
		return nil, err
	}
	bucket := aliyunOptionalString(input, "bucket")
	if bucket == "" {
		bucket = strings.TrimSpace(cred.values["bucket"])
	}
	objectKey := aliyunOptionalString(input, "objectKey")
	versionID := aliyunOptionalString(input, "versionId")
	secret := cred.values["accessKeySecret"]

	switch req.ActionID {
	case "aliyun_oss.list_buckets":
		query := url.Values{}
		if prefix := aliyunOptionalString(input, "prefix"); prefix != "" {
			query.Set("prefix", prefix)
		}
		if marker := aliyunOptionalString(input, "marker"); marker != "" {
			query.Set("marker", marker)
		}
		if maxKeys, err := aliyunOSSMaxKeys(input); err != nil {
			return nil, err
		} else if maxKeys != 0 {
			query.Set("max-keys", strconv.Itoa(maxKeys))
		}
		raw, status, err := e.ossCall(ctx, cred, endpoint, "", http.MethodGet, "/", query, nil, "")
		if err != nil {
			return nil, cred.redact(err)
		}
		var payload struct {
			Buckets     []aliyunOSSBucket `json:"buckets" xml:"Buckets>Bucket"`
			Owner       *aliyunOSSOwner   `json:"owner" xml:"Owner"`
			IsTruncated bool              `json:"isTruncated" xml:"IsTruncated"`
			NextMarker  string            `json:"nextMarker" xml:"NextMarker"`
		}
		if err := aliyunOSSDecode(raw, &payload); err != nil {
			return nil, cred.redact(err)
		}
		if status >= 400 {
			return nil, cred.redact(aliyunJSONError(raw, status, "Alibaba Cloud OSS", secret))
		}
		buckets := make([]any, 0, len(payload.Buckets))
		for _, b := range payload.Buckets {
			buckets = append(buckets, aliyunOSSNormalizeBucket(b))
		}
		return map[string]any{
			"buckets": buckets, "owner": aliyunOSSNormalizeOwner(payload.Owner),
			"isTruncated": payload.IsTruncated, "nextMarker": providers.ProviderNullableString(payload.NextMarker),
		}, nil

	case "aliyun_oss.list_objects":
		if bucket == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bucket is required.")
		}
		query := url.Values{"list-type": {"2"}}
		for inputKey, queryKey := range map[string]string{
			"prefix": "prefix", "delimiter": "delimiter", "continuationToken": "continuation-token",
			"startAfter": "start-after",
		} {
			if value := aliyunOptionalString(input, inputKey); value != "" {
				query.Set(queryKey, value)
			}
		}
		if fetchOwner, ok, err := providers.ProviderOptionalBool(input, "fetchOwner"); err != nil {
			return nil, err
		} else if ok && fetchOwner {
			query.Set("fetch-owner", "true")
		}
		if maxKeys, err := aliyunOSSMaxKeys(input); err != nil {
			return nil, err
		} else if maxKeys != 0 {
			query.Set("max-keys", strconv.Itoa(maxKeys))
		}
		raw, status, err := e.ossCall(ctx, cred, endpoint, bucket, http.MethodGet, "/", query, nil, "")
		if err != nil {
			return nil, cred.redact(err)
		}
		var payload struct {
			Objects               []aliyunOSSObject `json:"objects" xml:"Contents"`
			Prefixes              []string          `json:"prefixes" xml:"CommonPrefixes>Prefix"`
			IsTruncated           bool              `json:"isTruncated" xml:"IsTruncated"`
			KeyCount              int               `json:"keyCount" xml:"KeyCount"`
			ContinuationToken     string            `json:"continuationToken"`
			NextContinuationToken string            `json:"nextContinuationToken" xml:"NextContinuationToken"`
		}
		if err := aliyunOSSDecode(raw, &payload); err != nil {
			return nil, cred.redact(err)
		}
		if status >= 400 {
			return nil, cred.redact(aliyunJSONError(raw, status, "Alibaba Cloud OSS", secret))
		}
		objects := make([]any, 0, len(payload.Objects))
		for _, object := range payload.Objects {
			objects = append(objects, aliyunOSSNormalizeObject(object, endpoint, bucket))
		}
		prefixes := payload.Prefixes
		if prefixes == nil {
			prefixes = []string{}
		}
		return map[string]any{
			"objects": objects, "prefixes": prefixes, "isTruncated": payload.IsTruncated,
			"keyCount":              payload.KeyCount,
			"continuationToken":     providers.ProviderNullableString(payload.ContinuationToken),
			"nextContinuationToken": providers.ProviderNullableString(payload.NextContinuationToken),
		}, nil

	case "aliyun_oss.head_object":
		if bucket == "" || objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bucket and objectKey are required.")
		}
		query := url.Values{}
		if versionID != "" {
			query.Set("versionId", versionID)
		}
		_, headers, status, err := e.ossCallDetailed(ctx, cred, endpoint, bucket, http.MethodHead, "/"+aliyunOSSKeyPath(objectKey), query, nil, "")
		if err != nil {
			return nil, cred.redact(err)
		}
		if status >= 400 {
			return nil, cred.redact(aliyunJSONError(nil, status, "Alibaba Cloud OSS", secret))
		}
		return map[string]any{"object": aliyunOSSMetadata(bucket, objectKey, headers)}, nil

	case "aliyun_oss.download_object":
		if bucket == "" || objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bucket and objectKey are required.")
		}
		if e.uploadTransit == nil || req.Token == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Alibaba Cloud OSS download_object requires local transit file storage.")
		}
		query := url.Values{}
		if versionID != "" {
			query.Set("versionId", versionID)
		}
		raw, headers, status, err := e.ossCallDetailed(ctx, cred, endpoint, bucket, http.MethodGet, "/"+aliyunOSSKeyPath(objectKey), query, nil, "")
		if err != nil {
			return nil, cred.redact(err)
		}
		if status >= 400 {
			return nil, cred.redact(aliyunJSONError(raw, status, "Alibaba Cloud OSS", secret))
		}
		name := aliyunOptionalString(input, "fileName")
		if name == "" {
			name = aliyunOSSFileName(objectKey)
		}
		mimeType := headers.Get("content-type")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		record, err := e.uploadTransit(ctx, req.Token, name, raw, mimeType)
		if err != nil {
			return nil, cred.redact(err)
		}
		return map[string]any{
			"objectKey": objectKey, "name": name, "mimeType": mimeType,
			"sizeBytes": len(raw), "file": aliyunOSSFileOutput(record, name, mimeType, len(raw)),
		}, nil

	case "aliyun_oss.put_object":
		if bucket == "" || objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bucket and objectKey are required.")
		}
		sources := 0
		for _, key := range []string{"sourceUrl", "contentText", "contentBase64"} {
			if _, exists := input[key]; exists && input[key] != nil {
				sources++
			}
		}
		if sources != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of sourceUrl, contentText or contentBase64 is required.")
		}
		var body []byte
		contentType := aliyunOptionalString(input, "contentType")
		if sourceURL := aliyunOptionalString(input, "sourceUrl"); sourceURL != "" {
			parsed, err := url.Parse(sourceURL)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be an absolute http(s) URL.")
			}
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must target a public address.")
			}
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl is invalid.")
			}
			response, err := providers.ProviderHTTPClient(ctx, e.client).Do(request)
			if err != nil {
				return nil, cred.redact(contract.Errorf(contract.ErrProviderRequest, "failed to download sourceUrl: %v", err))
			}
			defer func() { _ = response.Body.Close() }()
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "failed to download sourceUrl: HTTP %d", response.StatusCode)
			}
			body, err = io.ReadAll(io.LimitReader(response.Body, aliyunOSSMaxSourceBytes+1))
			if err != nil || len(body) > aliyunOSSMaxSourceBytes {
				return nil, contract.Errorf(contract.ErrProviderRequest, "sourceUrl payload is too large or unreadable.")
			}
			if contentType == "" {
				contentType = response.Header.Get("content-type")
			}
		} else if encoded, exists := input["contentBase64"]; exists {
			text, ok := encoded.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be a string.")
			}
			decoded, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64.")
			}
			body = decoded
		} else {
			text, ok := input["contentText"].(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentText must be a string.")
			}
			body = []byte(text)
		}
		headers := map[string]string{}
		if cache := aliyunOptionalString(input, "cacheControl"); cache != "" {
			headers["cache-control"] = cache
		}
		if disposition := aliyunOptionalString(input, "contentDisposition"); disposition != "" {
			headers["content-disposition"] = disposition
		}
		if metadata, ok, err := providers.ProviderOptionalObject(input, "metadata"); err != nil {
			return nil, err
		} else if ok {
			for key, value := range metadata {
				headers["x-oss-meta-"+key] = providers.ProviderStringValue(value)
			}
		}
		_, responseHeaders, status, err := e.ossCallDetailed(ctx, cred, endpoint, bucket, http.MethodPut, "/"+aliyunOSSKeyPath(objectKey), nil, body, contentType, headers)
		if err != nil {
			return nil, cred.redact(err)
		}
		if status >= 400 {
			return nil, cred.redact(aliyunJSONError(nil, status, "Alibaba Cloud OSS", secret))
		}
		return map[string]any{
			"bucket": bucket, "objectKey": objectKey,
			"url":  aliyunOSSObjectURL(endpoint, bucket, objectKey),
			"etag": providers.ProviderNullableString(responseHeaders.Get("etag")),
		}, nil

	case "aliyun_oss.delete_object":
		if bucket == "" || objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bucket and objectKey are required.")
		}
		query := url.Values{}
		if versionID != "" {
			query.Set("versionId", versionID)
		}
		raw, status, err := e.ossCall(ctx, cred, endpoint, bucket, http.MethodDelete, "/"+aliyunOSSKeyPath(objectKey), query, nil, "")
		if err != nil {
			return nil, cred.redact(err)
		}
		if status >= 400 {
			return nil, cred.redact(aliyunJSONError(raw, status, "Alibaba Cloud OSS", secret))
		}
		return map[string]any{"bucket": bucket, "objectKey": objectKey, "deleted": true}, nil

	case "aliyun_oss.generate_presigned_url":
		if bucket == "" || objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bucket and objectKey are required.")
		}
		method := aliyunOptionalString(input, "method")
		if method == "" {
			method = http.MethodGet
		}
		if method != http.MethodGet && method != http.MethodPut && method != http.MethodDelete {
			return nil, contract.Errorf(contract.ErrInvalidInput, "method must be GET, PUT or DELETE.")
		}
		expires, err := aliyunSLSOptionalBounded(input, "expiresSeconds", 3600, 1, 604800)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		if e.now != nil {
			now = e.now().UTC()
		}
		expiresAt := now.Unix() + int64(expires)
		base := aliyunOSSBaseURL(endpoint, bucket)
		resource := "/" + bucket + "/" + objectKey
		path := "/" + aliyunOSSKeyPath(objectKey)
		signQuery := url.Values{}
		signQuery.Set("expires", strconv.FormatInt(expiresAt, 10))
		signQuery.Set("oss-access-key-id", cred.values["accessKeyId"])
		if contentType := aliyunOptionalString(input, "contentType"); contentType != "" {
			signQuery.Set("content-type", contentType)
		}
		canonical := strings.Join([]string{method, "", contentTypeValue(signQuery), strconv.FormatInt(expiresAt, 10), resource}, "\n")
		signature := aliyunHMACSHA1Base64(secret, canonical)
		signQuery.Set("signature", signature)
		return map[string]any{
			"bucket": bucket, "objectKey": objectKey, "method": method,
			"expiresSeconds": expires, "url": base + path + "?" + signQuery.Encode(),
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *aliyunOSSExecutor) ossCall(ctx context.Context, cred *aliyunCustomCredential, endpoint, bucket, method, path string, query url.Values, body []byte, contentType string, extraHeaders ...map[string]string) ([]byte, int, error) {
	raw, _, status, err := e.ossCallDetailed(ctx, cred, endpoint, bucket, method, path, query, body, contentType, extraHeaders...)
	return raw, status, err
}

func (e *aliyunOSSExecutor) ossCallDetailed(ctx context.Context, cred *aliyunCustomCredential, endpoint, bucket, method, path string, query url.Values, body []byte, contentType string, extraHeaders ...map[string]string) ([]byte, http.Header, int, error) {
	now := time.Now().UTC()
	if e.now != nil {
		now = e.now().UTC()
	}
	base := aliyunOSSBaseURL(endpoint, bucket)
	canonicalResource := "/" + path
	if bucket != "" {
		canonicalResource = "/" + bucket + path
	}
	headers := aliyunOSSAuthorization(method, canonicalResource, query, body, contentType,
		cred.values["accessKeyId"], cred.values["accessKeySecret"], cred.values["securityToken"], now)
	headers["accept"] = "*/*"
	if len(extraHeaders) > 0 {
		for _, extra := range extraHeaders {
			for key, value := range extra {
				headers[key] = value
			}
		}
	}
	if contentType != "" {
		headers["content-type"] = contentType
	}
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	responseHeader := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, RawBody: string(body), Headers: headers, ResponseHeader: &responseHeader,
	})
	return raw, responseHeader, status, err
}

func aliyunOSSBaseURL(endpoint, bucket string) string {
	if strings.HasPrefix(endpoint, "http://") || strings.HasPrefix(endpoint, "https://") {
		if bucket == "" {
			return strings.TrimRight(endpoint, "/")
		}
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return endpoint
		}
		host := parsed.Hostname()
		if host != "localhost" && net.ParseIP(host) == nil {
			parsed.Host = bucket + "." + parsed.Host
		}
		return strings.TrimRight(parsed.String(), "/")
	}
	if bucket != "" {
		return "https://" + bucket + "." + endpoint
	}
	return "https://" + endpoint
}

func aliyunOSSResolveEndpoint(input map[string]any, credentialEndpoint, override string) (string, error) {
	if value := aliyunOptionalString(input, "endpoint"); value != "" {
		return value, nil
	}
	if override != "" {
		return override, nil
	}
	if credentialEndpoint != "" {
		return credentialEndpoint, nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "endpoint is required.")
}

func aliyunOSSMaxKeys(input map[string]any) (int, error) {
	return aliyunSLSOptionalBounded(input, "maxKeys", 0, 1, 1000)
}

func aliyunOSSKeyPath(objectKey string) string {
	segments := strings.Split(objectKey, "/")
	for i, segment := range segments {
		segments[i] = aliyunPercentEncode(segment)
	}
	return strings.Join(segments, "/")
}

func aliyunOSSFileName(objectKey string) string {
	segments := strings.Split(objectKey, "/")
	for i := len(segments) - 1; i >= 0; i-- {
		if segments[i] != "" {
			return segments[i]
		}
	}
	return "oss-object"
}

func aliyunOSSObjectURL(endpoint, bucket, objectKey string) string {
	return aliyunOSSBaseURL(endpoint, bucket) + "/" + aliyunOSSKeyPath(objectKey)
}

func aliyunOSSDecode(raw []byte, target any) error {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return json.Unmarshal(raw, target)
	}
	if strings.HasPrefix(trimmed, "<") {
		return xml.Unmarshal(raw, target)
	}
	return contract.Errorf(contract.ErrProviderRequest, "Alibaba Cloud OSS returned an unexpected payload.")
}

func aliyunOSSNormalizeBucket(bucket aliyunOSSBucket) map[string]any {
	return map[string]any{
		"name": bucket.Name, "region": bucket.Region, "creationDate": bucket.CreationDate,
		"storageClass": providers.ProviderNullableString(bucket.StorageClass),
	}
}

func aliyunOSSNormalizeOwner(owner *aliyunOSSOwner) any {
	if owner == nil || (owner.ID == "" && owner.DisplayName == "") {
		return nil
	}
	return map[string]any{"id": owner.ID, "displayName": owner.DisplayName}
}

func aliyunOSSNormalizeObject(object aliyunOSSObject, endpoint, bucket string) map[string]any {
	return map[string]any{
		"name": object.Name, "url": aliyunOSSObjectURL(endpoint, bucket, object.Name),
		"lastModified": object.LastModified, "etag": object.ETag, "type": object.Type,
		"size": object.Size, "storageClass": providers.ProviderNullableString(object.StorageClass),
		"owner": object.Owner,
	}
}

func aliyunOSSMetadata(bucket, objectKey string, headers http.Header) map[string]any {
	normalized := map[string]string{}
	for key, values := range headers {
		if len(values) > 0 && values[0] != "" {
			normalized[strings.ToLower(key)] = values[0]
		}
	}
	metadata := map[string]string{}
	for key, value := range normalized {
		if strings.HasPrefix(key, "x-oss-meta-") {
			metadata[strings.TrimPrefix(key, "x-oss-meta-")] = value
		}
	}
	contentLength := 0
	if value := normalized["content-length"]; value != "" {
		contentLength, _ = strconv.Atoi(value)
	}
	return map[string]any{
		"bucket": bucket, "objectKey": objectKey,
		"etag":               providers.ProviderNullableString(normalized["etag"]),
		"contentLength":      contentLength,
		"contentType":        providers.ProviderNullableString(normalized["content-type"]),
		"lastModified":       providers.ProviderNullableString(normalized["last-modified"]),
		"cacheControl":       providers.ProviderNullableString(normalized["cache-control"]),
		"contentDisposition": providers.ProviderNullableString(normalized["content-disposition"]),
		"contentEncoding":    providers.ProviderNullableString(normalized["content-encoding"]),
		"storageClass":       providers.ProviderNullableString(normalized["x-oss-storage-class"]),
		"versionId":          providers.ProviderNullableString(normalized["x-oss-version-id"]),
		"metadata":           metadata, "headers": normalized,
	}
}

func aliyunOSSFileOutput(record *models.FileRecord, name, mimeType string, size int) map[string]any {
	if record == nil {
		return map[string]any{"fileId": "", "downloadUrl": "", "sizeBytes": size, "name": name, "mimeType": mimeType}
	}
	return map[string]any{
		"fileId": fmt.Sprint(record.ID), "downloadUrl": "/v1/files/" + fmt.Sprint(record.ID) + "/download",
		"sizeBytes": size, "name": name, "mimeType": mimeType,
	}
}

func contentTypeValue(query url.Values) string {
	return query.Get("content-type")
}
