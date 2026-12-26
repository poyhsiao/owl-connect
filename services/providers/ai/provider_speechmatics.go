package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var speechmaticsHosts = map[string]string{
	"eu1": "eu1.asr.api.speechmatics.com",
	"eu2": "eu2.asr.api.speechmatics.com",
	"us1": "us1.asr.api.speechmatics.com",
	"us2": "us2.asr.api.speechmatics.com",
	"au1": "au1.asr.api.speechmatics.com",
}

type speechmaticsDeployment struct {
	Mode         string `json:"mode"`
	Region       string `json:"region"`
	Location     string `json:"location"`
	CustomerType string `json:"customerType"`
	Endpoint     string `json:"endpoint"`
	Protocol     string `json:"protocol"`
	APIVersion   string `json:"apiVersion"`
}

var speechmaticsDeployments = []speechmaticsDeployment{
	{"batch", "eu1", "Europe", "all", "eu1.asr.api.speechmatics.com", "https", "v2"},
	{"batch", "eu2", "Europe", "enterprise", "eu2.asr.api.speechmatics.com", "https", "v2"},
	{"batch", "us1", "USA", "all", "us1.asr.api.speechmatics.com", "https", "v2"},
	{"batch", "us2", "USA", "enterprise", "us2.asr.api.speechmatics.com", "https", "v2"},
	{"batch", "au1", "Australia", "all", "au1.asr.api.speechmatics.com", "https", "v2"},
	{"realtime", "global", "Nearest available region", "all", "global.rt.speechmatics.com", "wss", "v2"},
	{"realtime", "eu1", "Europe", "all", "eu.rt.speechmatics.com", "wss", "v2"},
	{"realtime", "us1", "USA", "all", "us.rt.speechmatics.com", "wss", "v2"},
}

type speechmaticsExecutor struct {
	client *http.Client
	hosts  map[string]string
}

func NewSpeechmaticsExecutor() *speechmaticsExecutor {
	return &speechmaticsExecutor{client: http.DefaultClient, hosts: speechmaticsHosts}
}

func (e *speechmaticsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey        string `json:"apiKey"`
		DefaultRegion string `json:"defaultRegion"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Speechmatics Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "speechmatics.list_deployments":
		mode := providers.ProviderOptionalString(input, "mode")
		if mode != "" && mode != "batch" && mode != "realtime" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Speechmatics mode: %s.", mode)
		}
		deployments := []speechmaticsDeployment{}
		for _, deployment := range speechmaticsDeployments {
			if mode == "" || deployment.Mode == mode {
				deployments = append(deployments, deployment)
			}
		}
		return map[string]any{"deployments": deployments}, nil
	case "speechmatics.get_service_capabilities":
		region, err := speechmaticsRegion(e.hosts, input["region"], credential.DefaultRegion)
		if err != nil {
			return nil, err
		}
		endpoint := speechmaticsEndpoint(e.hosts[region], "/v1/discovery/features")
		payload, err := e.request(ctx, endpoint, http.MethodGet, nil, nil, "", false)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"region": region, "endpoint": endpoint, "capabilities": payload}, nil
	case "speechmatics.submit_transcription":
		region, err := speechmaticsRegion(e.hosts, input["region"], credential.DefaultRegion)
		if err != nil {
			return nil, err
		}
		config, err := speechmaticsTranscriptionConfig(input)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(config)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "The Speechmatics config is invalid.")
		}
		payload, err := e.request(ctx, speechmaticsEndpoint(e.hosts[region], "/v2/jobs"), http.MethodPost,
			nil, &providers.MultipartBody{Parts: []providers.MultipartPart{{Name: "config", Content: encoded}}},
			secret, true)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if _, ok := payload.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speechmatics job submission response must be an object.")
		}
		return payload, nil
	case "speechmatics.get_transcription_job":
		region, err := speechmaticsRegion(e.hosts, input["region"], credential.DefaultRegion)
		if err != nil {
			return nil, err
		}
		jobID, err := providers.ProviderInputString(input, "jobId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, speechmaticsEndpoint(e.hosts[region], "/v2/jobs/"+url.PathEscape(jobID)), http.MethodGet, nil, nil, secret, true)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speechmatics job response must be an object.")
		}
		if _, ok := record["job"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speechmatics job response is missing job.")
		}
		return record, nil
	case "speechmatics.get_transcript":
		region, err := speechmaticsRegion(e.hosts, input["region"], credential.DefaultRegion)
		if err != nil {
			return nil, err
		}
		jobID, err := providers.ProviderInputString(input, "jobId")
		if err != nil {
			return nil, err
		}
		format := providers.ProviderOptionalString(input, "format")
		if format == "" {
			format = "json-v2"
		}
		if format != "json-v2" && format != "txt" && format != "srt" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Speechmatics transcript format: %s.", format)
		}
		accept := "application/json"
		if format != "json-v2" {
			accept = "text/plain"
		}
		endpoint := speechmaticsEndpoint(e.hosts[region], "/v2/jobs/"+url.PathEscape(jobID)+"/transcript?format="+url.QueryEscape(format))
		payload, err := e.request(ctx, endpoint, http.MethodGet, nil, nil, secret, true, accept)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"format": format, "transcript": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *speechmaticsExecutor) request(ctx context.Context, target, method string, body any, multipart *providers.MultipartBody, apiKey string, authenticated bool, accept ...string) (any, error) {
	acceptHeader := "application/json"
	if len(accept) > 0 && accept[0] != "" {
		acceptHeader = accept[0]
	}
	headers := map[string]string{"accept": acceptHeader}
	if authenticated {
		headers["authorization"] = "Bearer " + apiKey
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Multipart: multipart, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Speechmatics request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	if strings.Contains(responseHeader.Get("content-type"), "json") {
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speechmatics returned invalid JSON.")
		}
		return value, nil
	}
	return string(raw), nil
}

func speechmaticsEndpoint(host, path string) string {
	if strings.Contains(host, "://") {
		return strings.TrimRight(host, "/") + path
	}
	return "https://" + host + path
}

func speechmaticsRegion(hosts map[string]string, value any, fallback string) (string, error) {
	region := providers.ProviderOptionalString(map[string]any{"region": value}, "region")
	if region == "" {
		region = fallback
	}
	if region == "" {
		region = "eu1"
	}
	if _, ok := hosts[region]; !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "Unsupported Speechmatics region: %s.", region)
	}
	return region, nil
}

func speechmaticsTranscriptionConfig(input map[string]any) (map[string]any, error) {
	mediaURL, err := providers.ProviderInputString(input, "mediaUrl")
	if err != nil {
		return nil, err
	}
	language, err := providers.ProviderInputString(input, "language")
	if err != nil {
		return nil, err
	}
	config := map[string]any{
		"type": "transcription",
		"fetch_data": map[string]any{
			"url": mediaURL,
		},
		"transcription_config": map[string]any{"language": language},
	}
	if headers, ok := input["mediaAuthHeaders"].([]any); ok {
		config["fetch_data"].(map[string]any)["auth_headers"] = headers
	}
	transcription := config["transcription_config"].(map[string]any)
	for inputKey, outputKey := range map[string]string{"model": "model", "domain": "domain", "outputLocale": "output_locale", "diarization": "diarization"} {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			transcription[outputKey] = value
		}
	}
	if value, ok := input["enableEntities"].(bool); ok {
		transcription["enable_entities"] = value
	}
	if vocab, ok := input["additionalVocabulary"].([]any); ok {
		items := make([]any, 0, len(vocab))
		for _, entry := range vocab {
			item, ok := entry.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "additionalVocabulary entries must be objects.")
			}
			content, err := providers.ProviderInputString(item, "content")
			if err != nil {
				return nil, err
			}
			vocabulary := map[string]any{"content": content}
			if soundsLike, ok := item["soundsLike"].([]any); ok {
				vocabulary["sounds_like"] = soundsLike
			}
			items = append(items, vocabulary)
		}
		transcription["additional_vocab"] = items
	}
	if tracking, ok := input["tracking"].(map[string]any); ok {
		config["tracking"] = tracking
	}
	return config, nil
}
