package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

type awsS3Executor struct {
	client        *http.Client
	endpoint      string
	uploadTransit providers.TransitUploader
	now           func() time.Time
}

func NewAWSS3Executor(uploadTransit providers.TransitUploader) *awsS3Executor {
	return &awsS3Executor{client: http.DefaultClient, uploadTransit: uploadTransit, now: time.Now}
}

type awsS3Config struct {
	accessKeyID     string
	secretAccessKey string
	sessionToken    string
	region          string
	bucket          string
}

func (e *awsS3Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	values := map[string]string{}
	if strings.TrimSpace(req.Credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(req.Credentials), &raw); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "AWS S3 Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	cfg := awsS3Config{
		accessKeyID:     values["accessKeyId"],
		secretAccessKey: values["secretAccessKey"],
		sessionToken:    values["sessionToken"],
		region:          providers.ProviderOptionalString(input, "region"),
		bucket:          providers.ProviderOptionalString(input, "bucket"),
	}
	if cfg.region == "" {
		cfg.region = values["region"]
	}
	if cfg.bucket == "" {
		cfg.bucket = values["bucket"]
	}
	if cfg.accessKeyID == "" || cfg.secretAccessKey == "" || cfg.region == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "AWS S3 Connection credential needs accessKeyId, secretAccessKey and region.")
	}
	redact := func(err error) error {
		return providers.ProviderRedactAll(err, cfg.secretAccessKey, cfg.sessionToken)
	}
	objectKey := providers.ProviderOptionalString(input, "objectKey")
	versionID := providers.ProviderOptionalString(input, "versionId")
	resolveBucket := func() (string, error) {
		if cfg.bucket == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "bucket is required.")
		}
		return cfg.bucket, nil
	}

	switch req.ActionID {
	case "aws_s3.list_buckets":
		query := url.Values{}
		if prefix := providers.ProviderOptionalString(input, "prefix"); prefix != "" {
			query.Set("prefix", prefix)
		}
		if marker := providers.ProviderOptionalString(input, "marker"); marker != "" {
			query.Set("continuation-token", marker)
		}
		if maxKeys, ok, err := providers.ProviderOptionalInt(input, "maxKeys"); err != nil {
			return nil, err
		} else if ok {
			query.Set("max-buckets", strconv.Itoa(maxKeys))
		}
		raw, status, err := e.call(ctx, cfg, "", http.MethodGet, "/", query, nil)
		if err != nil {
			return nil, redact(err)
		}
		if status >= 400 {
			return nil, redact(awsS3StatusError(raw, status))
		}
		var payload struct {
			Owner struct {
				ID          string `xml:"ID"`
				DisplayName string `xml:"DisplayName"`
			} `xml:"Owner"`
			Buckets struct {
				Items []struct {
					Name         string `xml:"Name"`
					Region       string `xml:"BucketRegion"`
					CreationDate string `xml:"CreationDate"`
				} `xml:"Bucket"`
			} `xml:"Buckets"`
			ContinuationToken string `xml:"ContinuationToken"`
		}
		if err := xml.Unmarshal(raw, &payload); err != nil {
			return nil, redact(contract.Errorf(contract.ErrProviderRequest, "AWS S3 returned invalid XML."))
		}
		buckets := make([]any, 0, len(payload.Buckets.Items))
		for _, item := range payload.Buckets.Items {
			buckets = append(buckets, map[string]any{
				"name": item.Name, "region": providers.ProviderNullableString(item.Region),
				"creationDate": item.CreationDate, "storageClass": nil,
			})
		}
		var owner any
		if payload.Owner.ID != "" || payload.Owner.DisplayName != "" {
			owner = map[string]any{"id": payload.Owner.ID, "displayName": payload.Owner.DisplayName}
		}
		return map[string]any{
			"buckets": buckets, "owner": owner,
			"isTruncated": payload.ContinuationToken != "",
			"nextMarker":  providers.ProviderNullableString(payload.ContinuationToken),
		}, nil

	case "aws_s3.list_objects":
		bucket, err := resolveBucket()
		if err != nil {
			return nil, err
		}
		query := url.Values{"list-type": {"2"}, "encoding-type": {"url"}}
		for inputKey, queryKey := range map[string]string{
			"prefix": "prefix", "delimiter": "delimiter", "continuationToken": "continuation-token", "startAfter": "start-after",
		} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				query.Set(queryKey, value)
			}
		}
		if fetchOwner, ok, err := providers.ProviderOptionalBool(input, "fetchOwner"); err != nil {
			return nil, err
		} else if ok && fetchOwner {
			query.Set("fetch-owner", "true")
		}
		if maxKeys, ok, err := providers.ProviderOptionalInt(input, "maxKeys"); err != nil {
			return nil, err
		} else if ok {
			query.Set("max-keys", strconv.Itoa(maxKeys))
		}
		raw, status, err := e.call(ctx, cfg, bucket, http.MethodGet, "/", query, nil)
		if err != nil {
			return nil, redact(err)
		}
		if status >= 400 {
			return nil, redact(awsS3StatusError(raw, status))
		}
		var payload struct {
			Contents []struct {
				Key          string `xml:"Key"`
				LastModified string `xml:"LastModified"`
				ETag         string `xml:"ETag"`
				Size         int64  `xml:"Size"`
				StorageClass string `xml:"StorageClass"`
				Owner        *struct {
					ID          string `xml:"ID"`
					DisplayName string `xml:"DisplayName"`
				} `xml:"Owner"`
			} `xml:"Contents"`
			CommonPrefixes        []string `xml:"CommonPrefixes>Prefix"`
			IsTruncated           bool     `xml:"IsTruncated"`
			KeyCount              int      `xml:"KeyCount"`
			ContinuationToken     string   `xml:"ContinuationToken"`
			NextContinuationToken string   `xml:"NextContinuationToken"`
		}
		if err := xml.Unmarshal(raw, &payload); err != nil {
			return nil, redact(contract.Errorf(contract.ErrProviderRequest, "AWS S3 returned invalid XML."))
		}
		objects := make([]any, 0, len(payload.Contents))
		for _, item := range payload.Contents {
			var owner any
			if item.Owner != nil {
				owner = map[string]any{"id": item.Owner.ID, "displayName": item.Owner.DisplayName}
			}
			objects = append(objects, map[string]any{
				"name": item.Key, "url": awsS3ObjectURL(cfg.region, bucket, item.Key),
				"lastModified": item.LastModified, "etag": item.ETag, "type": "",
				"size": item.Size, "storageClass": providers.ProviderNullableString(item.StorageClass), "owner": owner,
			})
		}
		return map[string]any{
			"objects": objects, "prefixes": payload.CommonPrefixes, "isTruncated": payload.IsTruncated,
			"keyCount":              payload.KeyCount,
			"continuationToken":     providers.ProviderNullableString(payload.ContinuationToken),
			"nextContinuationToken": providers.ProviderNullableString(payload.NextContinuationToken),
		}, nil

	case "aws_s3.head_object":
		bucket, err := resolveBucket()
		if err != nil {
			return nil, err
		}
		if objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "objectKey is required.")
		}
		query := url.Values{}
		if versionID != "" {
			query.Set("versionId", versionID)
		}
		_, headers, status, err := e.callDetailed(ctx, cfg, bucket, http.MethodHead, "/"+awsS3EncodeKey(objectKey), query, nil, nil)
		if err != nil {
			return nil, redact(err)
		}
		if status >= 400 {
			return nil, redact(awsS3StatusError(nil, status))
		}
		length, _ := strconv.ParseInt(headers.Get("content-length"), 10, 64)
		return map[string]any{"object": map[string]any{
			"bucket": bucket, "objectKey": objectKey, "etag": providers.ProviderNullableString(headers.Get("etag")),
			"contentLength": length, "contentType": providers.ProviderNullableString(headers.Get("content-type")),
			"lastModified":       providers.ProviderNullableString(headers.Get("last-modified")),
			"cacheControl":       providers.ProviderNullableString(headers.Get("cache-control")),
			"contentDisposition": providers.ProviderNullableString(headers.Get("content-disposition")),
			"contentEncoding":    providers.ProviderNullableString(headers.Get("content-encoding")),
			"storageClass":       providers.ProviderNullableString(headers.Get("x-amz-storage-class")),
			"versionId":          providers.ProviderNullableString(headers.Get("x-amz-version-id")),
			"metadata":           awsS3Metadata(headers), "headers": awsS3HeaderMap(headers),
		}}, nil

	case "aws_s3.download_object":
		bucket, err := resolveBucket()
		if err != nil {
			return nil, err
		}
		if objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "objectKey is required.")
		}
		if e.uploadTransit == nil || req.Token == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AWS S3 download_object requires local transit file storage.")
		}
		query := url.Values{}
		if versionID != "" {
			query.Set("versionId", versionID)
		}
		raw, headers, status, err := e.callDetailed(ctx, cfg, bucket, http.MethodGet, "/"+awsS3EncodeKey(objectKey), query, nil, nil)
		if err != nil {
			return nil, redact(err)
		}
		if status >= 400 {
			return nil, redact(awsS3StatusError(raw, status))
		}
		name := providers.ProviderOptionalString(input, "fileName")
		if name == "" {
			name = path.Base(objectKey)
		}
		mime := headers.Get("content-type")
		if mime == "" {
			mime = "application/octet-stream"
		}
		record, err := e.uploadTransit(ctx, req.Token, name, raw, mime)
		if err != nil {
			return nil, redact(err)
		}
		return map[string]any{
			"objectKey": objectKey, "name": name, "mimeType": mime, "sizeBytes": len(raw),
			"file": aliyunOSSFileOutput(record, name, mime, len(raw)),
		}, nil

	case "aws_s3.put_object":
		bucket, err := resolveBucket()
		if err != nil {
			return nil, err
		}
		if objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "objectKey is required.")
		}
		var body []byte
		sources := 0
		if text, ok := input["contentText"].(string); ok && text != "" {
			body = []byte(text)
			sources++
		}
		if encoded, ok := input["contentBase64"].(string); ok && encoded != "" {
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64.")
			}
			body = decoded
			sources++
		}
		if sourceURL := providers.ProviderOptionalString(input, "sourceUrl"); sourceURL != "" {
			parsed, err := url.Parse(sourceURL)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be an absolute http or https URL.")
			}
			payload, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: sourceURL})
			if err != nil || status >= 400 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AWS S3 could not fetch sourceUrl.")
			}
			body = payload
			sources++
		}
		if sources > 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide only one of contentText, contentBase64 or sourceUrl.")
		}
		if sources == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide one of contentText, contentBase64 or sourceUrl.")
		}
		headers := http.Header{}
		if contentType := providers.ProviderOptionalString(input, "contentType"); contentType != "" {
			headers.Set("content-type", contentType)
		}
		if cacheControl := providers.ProviderOptionalString(input, "cacheControl"); cacheControl != "" {
			headers.Set("cache-control", cacheControl)
		}
		if disposition := providers.ProviderOptionalString(input, "contentDisposition"); disposition != "" {
			headers.Set("content-disposition", disposition)
		}
		metadata, ok, err := providers.ProviderOptionalObject(input, "metadata")
		if err != nil {
			return nil, err
		}
		if ok {
			for key, value := range metadata {
				headers.Set("x-amz-meta-"+key, providers.ProviderStringValue(value))
			}
		}
		_, responseHeaders, status, err := e.callDetailed(ctx, cfg, bucket, http.MethodPut, "/"+awsS3EncodeKey(objectKey), nil, body, headers)
		if err != nil {
			return nil, redact(err)
		}
		if status >= 400 {
			return nil, redact(awsS3StatusError(nil, status))
		}
		return map[string]any{
			"bucket": bucket, "objectKey": objectKey,
			"url":  awsS3ObjectURL(cfg.region, bucket, objectKey),
			"etag": providers.ProviderNullableString(responseHeaders.Get("etag")),
		}, nil

	case "aws_s3.delete_object":
		bucket, err := resolveBucket()
		if err != nil {
			return nil, err
		}
		if objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "objectKey is required.")
		}
		query := url.Values{}
		if versionID != "" {
			query.Set("versionId", versionID)
		}
		_, status, err := e.call(ctx, cfg, bucket, http.MethodDelete, "/"+awsS3EncodeKey(objectKey), query, nil)
		if err != nil {
			return nil, redact(err)
		}
		if status >= 400 {
			return nil, redact(awsS3StatusError(nil, status))
		}
		return map[string]any{"bucket": bucket, "objectKey": objectKey, "deleted": true}, nil

	case "aws_s3.generate_presigned_url":
		bucket, err := resolveBucket()
		if err != nil {
			return nil, err
		}
		if objectKey == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "objectKey is required.")
		}
		method := http.MethodGet
		if value := providers.ProviderOptionalString(input, "method"); value != "" {
			method = strings.ToUpper(value)
		}
		switch method {
		case http.MethodGet, http.MethodPut, http.MethodHead, http.MethodDelete:
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "method must be GET, PUT, HEAD or DELETE.")
		}
		expires := 900
		if value, ok, err := providers.ProviderOptionalInt(input, "expiresSeconds"); err != nil {
			return nil, err
		} else if ok {
			if value < 1 || value > 604800 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "expiresSeconds must be between 1 and 604800.")
			}
			expires = value
		}
		target, err := e.targetURL(cfg, bucket, "/"+awsS3EncodeKey(objectKey), nil)
		if err != nil {
			return nil, redact(err)
		}
		now := time.Now()
		if e.now != nil {
			now = e.now()
		}
		presigned := providers.AWSSigV4Presign(method, target, cfg.accessKeyID, cfg.secretAccessKey, cfg.sessionToken, cfg.region, "s3", expires, now)
		return map[string]any{
			"bucket": bucket, "objectKey": objectKey, "method": method,
			"expiresSeconds": expires, "url": presigned,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *awsS3Executor) targetURL(cfg awsS3Config, bucket, keyPath string, query url.Values) (*url.URL, error) {
	if e.endpoint != "" {
		parsed, err := url.Parse(strings.TrimRight(e.endpoint, "/"))
		if err != nil || parsed.Host == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "AWS S3 endpoint is invalid.")
		}
		basePath := strings.TrimRight(parsed.Path, "/")
		if bucket != "" {
			host := parsed.Hostname()
			if host == "localhost" || net.ParseIP(host) != nil {
				keyPath = "/" + bucket + keyPath
			} else {
				parsed.Host = bucket + "." + parsed.Host
			}
		}
		parsed.Path = basePath + keyPath
		parsed.RawQuery = providers.AWSSigV4CanonicalQuery(query)
		return parsed, nil
	}
	host := "s3." + cfg.region + ".amazonaws.com"
	if bucket != "" {
		host = bucket + "." + host
	}
	target := "https://" + host + keyPath
	if len(query) > 0 {
		target += "?" + providers.AWSSigV4CanonicalQuery(query)
	}
	return url.Parse(target)
}

func (e *awsS3Executor) call(ctx context.Context, cfg awsS3Config, bucket, method, keyPath string, query url.Values, body []byte) ([]byte, int, error) {
	raw, _, status, err := e.callDetailed(ctx, cfg, bucket, method, keyPath, query, body, nil)
	return raw, status, err
}

func (e *awsS3Executor) callDetailed(ctx context.Context, cfg awsS3Config, bucket, method, keyPath string, query url.Values, body []byte, extra http.Header) ([]byte, http.Header, int, error) {
	target, err := e.targetURL(cfg, bucket, keyPath, query)
	if err != nil {
		return nil, nil, 0, err
	}
	headers := http.Header{}
	if extra != nil {
		headers = extra.Clone()
	}
	if len(body) > 0 {
		if headers.Get("content-type") == "" {
			headers.Set("content-type", "application/octet-stream")
		}
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	payloadHash := providers.AWSSHA256Hex(body)
	signed := providers.AWSSigV4Sign(headers, method, target, cfg.accessKeyID, cfg.secretAccessKey, cfg.sessionToken, cfg.region, "s3", payloadHash, now)
	call := providers.ProviderCall{
		Method: method, URL: target.String(), Headers: providers.AWSHeaderStrings(signed), ResponseHeader: &http.Header{},
	}
	if len(body) > 0 {
		call.RawBody = string(body)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if call.ResponseHeader != nil {
		return raw, *call.ResponseHeader, status, err
	}
	return raw, http.Header{}, status, err
}

func awsS3EncodeKey(key string) string {
	return providers.AWSSigV4EncodeObjectKey(key)
}

func awsS3ObjectURL(region, bucket, key string) string {
	return "https://" + bucket + ".s3." + region + ".amazonaws.com/" + awsS3EncodeKey(key)
}

func awsS3StatusError(raw []byte, status int) error {
	var envelope struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if err := xml.Unmarshal(raw, &envelope); err == nil && (envelope.Code != "" || envelope.Message != "") {
		message := envelope.Message
		if message == "" {
			message = envelope.Code
		}
		if envelope.Code != "" {
			message = envelope.Code + ": " + message
		}
		return providers.ProviderStatusError(status, message)
	}
	if message := providers.ProviderExtractErrorMessage(raw); message != "" {
		return providers.ProviderStatusError(status, message)
	}
	return providers.ProviderStatusError(status, fmt.Sprintf("AWS S3 request failed with HTTP %d.", status))
}

func awsS3HeaderMap(headers http.Header) map[string]any {
	out := map[string]any{}
	for key, values := range headers {
		if len(values) > 0 {
			out[strings.ToLower(key)] = values[0]
		}
	}
	return out
}

func awsS3Metadata(headers http.Header) map[string]any {
	out := map[string]any{}
	for key, values := range headers {
		if len(values) > 0 && strings.HasPrefix(strings.ToLower(key), "x-amz-meta-") {
			out[strings.TrimPrefix(strings.ToLower(key), "x-amz-meta-")] = values[0]
		}
	}
	return out
}
