package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	collegiateBaseURL                  = "https://www.dictionaryapi.com/api/v3/references/collegiate/json"
	collegiateAudioBaseURL             = "https://media.merriam-webster.com/audio/prons/en/us/mp3"
	collegiateIllustrationPageBaseURL  = "https://www.merriam-webster.com/art/dict"
	collegiateIllustrationImageBaseURL = "https://www.merriam-webster.com/assets/mw/static/art/dict"
	collegiateTableBaseURL             = "https://www.merriam-webster.com/table/collegiate"
)

type collegiateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCollegiateExecutor() *collegiateExecutor {
	return &collegiateExecutor{client: http.DefaultClient, baseURL: collegiateBaseURL}
}

func (e *collegiateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "collegiate.lookup_word" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Merriam-Webster Collegiate", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	term, err := providers.ProviderInputString(req.Input, "term")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/" + url.PathEscape(term) + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		message := collegiateErrorMessage(raw, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "collegiate returned invalid JSON.")
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "collegiate response must be an array.")
	}

	entries := make([]any, 0, len(items))
	suggestions := make([]any, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case map[string]any:
			entries = append(entries, collegiateEnrich(typed))
		case string:
			suggestions = append(suggestions, typed)
		}
	}

	return map[string]any{"query": term, "entries": entries, "suggestions": suggestions}, nil
}

func collegiateErrorMessage(raw []byte, status int) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "collegiate request failed with " + http.StatusText(status)
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}
	switch typed := payload.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return typed
		}
	case []any:
		if len(typed) > 0 {
			if first, ok := typed[0].(string); ok {
				return first
			}
		}
	case map[string]any:
		if message, ok := typed["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
		if message, ok := typed["error"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return text
}

func collegiateEnrich(value any) any {
	switch typed := value.(type) {
	case []any:
		enriched := make([]any, 0, len(typed))
		for _, item := range typed {
			enriched = append(enriched, collegiateEnrich(item))
		}
		return enriched
	case map[string]any:
		enriched := make(map[string]any, len(typed))
		for key, nested := range typed {
			enriched[key] = collegiateEnrich(nested)
		}
		if audio, ok := enriched["audio"].(string); ok && strings.TrimSpace(audio) != "" && !collegiateNonEmptyString(enriched["audio_url"]) {
			enriched["audio_url"] = collegiateAudioBaseURL + "/" + collegiateAudioSubdirectory(audio) + "/" + audio + ".mp3"
		}
		if artID, ok := enriched["artid"].(string); ok && strings.TrimSpace(artID) != "" {
			if !collegiateNonEmptyString(enriched["image_url"]) {
				enriched["image_url"] = collegiateIllustrationImageBaseURL + "/" + artID + ".gif"
			}
			if !collegiateNonEmptyString(enriched["page_url"]) {
				enriched["page_url"] = collegiateIllustrationPageBaseURL + "/" + artID + ".htm"
			}
		}
		if tableID, ok := enriched["tableid"].(string); ok && strings.TrimSpace(tableID) != "" && !collegiateNonEmptyString(enriched["page_url"]) {
			enriched["page_url"] = collegiateTableBaseURL + "/" + tableID + ".htm"
		}
		return enriched
	default:
		return value
	}
}

func collegiateNonEmptyString(value any) bool {
	text, ok := value.(string)

	return ok && strings.TrimSpace(text) != ""
}

func collegiateAudioSubdirectory(audio string) string {
	if strings.HasPrefix(audio, "bix") {
		return "bix"
	}
	if strings.HasPrefix(audio, "gg") {
		return "gg"
	}
	first := audio[0]
	if (first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') {
		return strings.ToLower(string(first))
	}

	return "number"
}
