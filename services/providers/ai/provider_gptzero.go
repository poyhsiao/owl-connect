package ai

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gptzeroBaseURL = "https://api.gptzero.me"

// gptzeroExecutor implements the GPTZero text detection action.
type gptzeroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGptzeroExecutor() *gptzeroExecutor {
	return &gptzeroExecutor{client: http.DefaultClient, baseURL: gptzeroBaseURL}
}

func (e *gptzeroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "gptzero.detect_text" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "GPTZero", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	document, err := providers.ProviderInputString(req.Input, "document")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"document": document}
	if version, ok := req.Input["version"]; ok && version != nil {
		body["version"] = version
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/v2/predict/text",
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(gptzeroErrorMessage(raw, status), auth.HeaderValue))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GPTZero returned invalid JSON.")
	}

	return gptzeroNormalizePrediction(payload)
}

func gptzeroNormalizePrediction(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GPTZero response did not include documents.")
	}
	rawDocuments, _ := record["documents"].([]any)
	documents := make([]any, 0, len(rawDocuments))
	for _, item := range rawDocuments {
		document, err := gptzeroNormalizeDocument(item)
		if err != nil {
			return nil, err
		}
		documents = append(documents, document)
	}
	if len(documents) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GPTZero response did not include documents.")
	}

	return map[string]any{
		"version":   gptzeroRawStringOrNull(record["version"]),
		"scanId":    gptzeroRawStringOrNull(record["scanId"]),
		"documents": documents,
		"raw":       record,
	}, nil
}

func gptzeroNormalizeDocument(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GPTZero document result must be an object.")
	}
	if err := gptzeroValidateProbabilities(record); err != nil {
		return nil, err
	}
	classification := gptzeroRawStringOrNull(record["document_classification"])
	if classification == nil {
		classification = gptzeroRawStringOrNull(record["predicted_class"])
	}
	paragraphs, err := gptzeroParagraphs(record["paragraphs"])
	if err != nil {
		return nil, err
	}
	sentences, err := gptzeroSentences(record["sentences"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"documentId":                     gptzeroRawStringOrNull(record["document_id"]),
		"version":                        gptzeroRawStringOrNull(record["version"]),
		"classification":                 classification,
		"resultMessage":                  gptzeroRawStringOrNull(record["result_message"]),
		"averageGeneratedProbability":    gptzeroProbability(record["average_generated_prob"]),
		"completelyGeneratedProbability": gptzeroProbability(record["completely_generated_prob"]),
		"overallBurstiness":              gptzeroNumberOrNull(record["overall_burstiness"]),
		"classProbabilities":             gptzeroObjectOrNull(record["class_probabilities"]),
		"confidenceCategory":             gptzeroRawStringOrNull(record["confidence_category"]),
		"confidenceScore":                gptzeroProbability(record["confidence_score"]),
		"confidenceScoresRaw":            gptzeroObjectOrNull(record["confidence_scores_raw"]),
		"writingStats":                   gptzeroObjectOrNull(record["writing_stats"]),
		"paragraphs":                     paragraphs,
		"sentences":                      sentences,
		"raw":                            record,
	}, nil
}

func gptzeroParagraphs(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return []any{}, nil
	}
	paragraphs := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "GPTZero paragraph result must be an object.")
		}
		paragraphs = append(paragraphs, map[string]any{
			"completelyGeneratedProbability": gptzeroProbability(record["completely_generated_prob"]),
			"sentenceCount":                  gptzeroIntegerOrNull(record["num_sentences"]),
			"startSentenceIndex":             gptzeroIntegerOrNull(record["start_sentence_index"]),
			"raw":                            record,
		})
	}

	return paragraphs, nil
}

func gptzeroSentences(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return []any{}, nil
	}
	sentences := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "GPTZero sentence result must be an object.")
		}
		highlighted := any(nil)
		if flag, ok := record["highlight_sentence_for_ai"].(bool); ok {
			highlighted = flag
		}
		sentences = append(sentences, map[string]any{
			"sentence":             gptzeroRawStringOrNull(record["sentence"]),
			"generatedProbability": gptzeroProbability(record["generated_prob"]),
			"perplexity":           gptzeroNumberOrNull(record["perplexity"]),
			"highlightedForAi":     highlighted,
			"raw":                  record,
		})
	}

	return sentences, nil
}

func gptzeroRawStringOrNull(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func gptzeroNumberOrNull(value any) any {
	if number, ok := value.(float64); ok && !math.IsNaN(number) && !math.IsInf(number, 0) {
		return number
	}

	return nil
}

func gptzeroIntegerOrNull(value any) any {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
		return nil
	}

	return int(number)
}

func gptzeroObjectOrNull(value any) any {
	if object, ok := value.(map[string]any); ok {
		return object
	}

	return nil
}

func gptzeroProbability(value any) any {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 1 {
		return nil
	}

	return number
}

// gptzeroValidateProbabilities rejects out-of-range probability fields before
// they are normalized, since a bare 502 is the documented behavior.
func gptzeroValidateProbabilities(document map[string]any) error {
	check := func(record map[string]any, name string) error {
		number, ok := record[name].(float64)
		if ok && (number < 0 || number > 1) {
			return contract.Errorf(contract.ErrProviderRequest, "GPTZero returned a probability outside the range from 0 to 1.")
		}

		return nil
	}
	for _, name := range []string{"average_generated_prob", "completely_generated_prob", "confidence_score"} {
		if err := check(document, name); err != nil {
			return err
		}
	}
	if paragraphs, ok := document["paragraphs"].([]any); ok {
		for _, item := range paragraphs {
			if record, ok := item.(map[string]any); ok {
				if err := check(record, "completely_generated_prob"); err != nil {
					return err
				}
			}
		}
	}
	if sentences, ok := document["sentences"].([]any); ok {
		for _, item := range sentences {
			if record, ok := item.(map[string]any); ok {
				if err := check(record, "generated_prob"); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

func gptzeroErrorMessage(raw []byte, status int) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return fmt.Sprintf("GPTZero request failed with status %d", status)
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "error", "detail"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("GPTZero request failed with status %d", status)
}
