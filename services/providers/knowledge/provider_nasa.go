package knowledge

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const nasaAPIBaseURL = "https://api.nasa.gov"

var nasaDonkiPaths = map[string]string{
	"nasa.get_donki_cme":           "/DONKI/CME",
	"nasa.get_donki_cme_analysis":  "/DONKI/CMEAnalysis",
	"nasa.get_donki_gst":           "/DONKI/GST",
	"nasa.get_donki_ips":           "/DONKI/IPS",
	"nasa.get_donki_solar_flares":  "/DONKI/FLR",
	"nasa.get_donki_sep":           "/DONKI/SEP",
	"nasa.get_donki_mpc":           "/DONKI/MPC",
	"nasa.get_donki_rbe":           "/DONKI/RBE",
	"nasa.get_donki_hss":           "/DONKI/HSS",
	"nasa.get_donki_wsa_enlil":     "/DONKI/WSAEnlilSimulations",
	"nasa.get_donki_notifications": "/DONKI/notifications",
}

var nasaEpicActions = map[string]struct {
	kind, mode string
}{
	"nasa.get_epic_natural":         {"natural", "images"},
	"nasa.get_epic_natural_date":    {"natural", "date"},
	"nasa.list_epic_natural_dates":  {"natural", "dates"},
	"nasa.get_epic_enhanced":        {"enhanced", "images"},
	"nasa.get_epic_enhanced_date":   {"enhanced", "date"},
	"nasa.list_epic_enhanced_dates": {"enhanced", "dates"},
	"nasa.get_epic_aerosol":         {"aerosol", "images"},
	"nasa.get_epic_aerosol_date":    {"aerosol", "date"},
	"nasa.list_epic_aerosol_dates":  {"aerosol", "dates"},
	"nasa.get_epic_cloud":           {"cloud", "images"},
	"nasa.get_epic_cloud_date":      {"cloud", "date"},
	"nasa.list_epic_cloud_dates":    {"cloud", "dates"},
}

type nasaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNasaExecutor() *nasaExecutor {
	return &nasaExecutor{client: http.DefaultClient, baseURL: nasaAPIBaseURL}
}

func (e *nasaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "NASA")
	if err != nil {
		return nil, err
	}
	path, query, err := nasaRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	query.Set("api_key", apiKey)
	payload, _, err := e.get(ctx, apiKey, path, query)
	if err != nil {
		epic, ok := nasaEpicActions[req.ActionID]
		var runtimeErr *contract.RuntimeError
		if ok && epic.mode == "dates" && errors.As(err, &runtimeErr) && runtimeErr.Status == http.StatusNotFound {
			payload, _, err = e.get(ctx, apiKey, "/EPIC/api/"+epic.kind+"/available", url.Values{"api_key": {apiKey}})
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	return nasaNormalizeResponse(req.ActionID, payload)
}

func (e *nasaExecutor) get(ctx context.Context, apiKey, path string, query url.Values) (any, int, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, status, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, status, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := nasaErrorMessage(payload, raw, status)
		return nil, status, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, apiKey)), apiKey)
	}
	return payload, status, nil
}

func nasaRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "nasa.get_apod":
		nasaAddString(query, input, "date", "date")
		nasaAddBool(query, input, "hd", "hd")
		nasaAddBool(query, input, "thumbs", "thumbs")
		return "/planetary/apod", query, nil
	case "nasa.browse_neo":
		if err := nasaAddInt(query, input, "page", "page"); err != nil {
			return "", nil, err
		}
		if err := nasaAddInt(query, input, "size", "size"); err != nil {
			return "", nil, err
		}
		return "/neo/rest/v1/neo/browse", query, nil
	case "nasa.get_neo_lookup":
		id, err := providers.ProviderInputString(input, "asteroidId")
		if err != nil {
			return "", nil, err
		}
		return "/neo/rest/v1/neo/" + providers.JSEncode(id), query, nil
	case "nasa.search_near_earth_objects":
		startDate, err := providers.ProviderInputString(input, "startDate")
		if err != nil {
			return "", nil, err
		}
		endDate := providers.ProviderOptionalString(input, "endDate")
		if endDate != "" {
			start, err := time.Parse("2006-01-02", startDate)
			if err != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "startDate must be a valid YYYY-MM-DD date.")
			}
			end, err := time.Parse("2006-01-02", endDate)
			if err != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "endDate must be a valid YYYY-MM-DD date.")
			}
			days := end.Sub(start).Hours() / 24
			if days < 0 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "endDate must be on or after startDate.")
			}
			if days > 7 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "NASA NeoWs searches cannot exceed 7 days.")
			}
		}
		query.Set("start_date", startDate)
		if endDate != "" {
			query.Set("end_date", endDate)
		}
		return "/neo/rest/v1/feed", query, nil
	}
	if path, ok := nasaDonkiPaths[action]; ok {
		nasaAddString(query, input, "startDate", "startDate")
		nasaAddString(query, input, "endDate", "endDate")
		nasaAddBool(query, input, "mostAccurateOnly", "mostAccurateOnly")
		nasaAddBool(query, input, "completeEntryOnly", "completeEntryOnly")
		if err := nasaAddInt(query, input, "speed", "speed"); err != nil {
			return "", nil, err
		}
		if err := nasaAddInt(query, input, "halfAngle", "halfAngle"); err != nil {
			return "", nil, err
		}
		nasaAddString(query, input, "catalog", "catalog")
		nasaAddString(query, input, "keyword", "keyword")
		nasaAddString(query, input, "location", "location")
		nasaAddString(query, input, "type", "type")
		return path, query, nil
	}
	if epic, ok := nasaEpicActions[action]; ok {
		base := "/EPIC/api/" + epic.kind
		switch epic.mode {
		case "images":
			return base, query, nil
		case "date":
			date, err := providers.ProviderInputString(input, "date")
			if err != nil {
				return "", nil, err
			}
			return base + "/date/" + providers.JSEncode(date), query, nil
		case "dates":
			return base + "/all", query, nil
		}
	}
	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func nasaNormalizeResponse(action string, payload any) (any, error) {
	record, _ := payload.(map[string]any)
	switch action {
	case "nasa.get_apod":
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NASA apod response must be an object.")
		}
		out := map[string]any{}
		for key, dest := range map[string]string{
			"date": "date", "title": "title", "explanation": "explanation", "url": "url",
			"media_type": "mediaType", "service_version": "serviceVersion",
			"hdurl": "hdUrl", "thumbnail_url": "thumbnailUrl", "copyright": "copyright", "concepts": "concepts",
		} {
			if value, ok := record[key]; ok && value != nil {
				out[dest] = value
			}
		}
		return out, nil
	case "nasa.browse_neo":
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NASA browse_neo response must be an object.")
		}
		return map[string]any{
			"links":            record["links"],
			"page":             nasaNormalizePage(record["page"]),
			"nearEarthObjects": record["near_earth_objects"],
		}, nil
	case "nasa.get_neo_lookup":
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NASA get_neo_lookup response must be an object.")
		}
		return map[string]any{"nearEarthObject": record}, nil
	case "nasa.search_near_earth_objects":
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NASA search_near_earth_objects response must be an object.")
		}
		return map[string]any{
			"links":                  record["links"],
			"elementCount":           record["element_count"],
			"nearEarthObjectsByDate": record["near_earth_objects"],
		}, nil
	}
	if _, ok := nasaDonkiPaths[action]; ok {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NASA %s response must be an array.", action)
		}
		return map[string]any{"items": items}, nil
	}
	if epic, ok := nasaEpicActions[action]; ok {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NASA %s response must be an array.", action)
		}
		if epic.mode == "dates" {
			dates := make([]any, 0, len(items))
			for _, item := range items {
				if record, ok := item.(map[string]any); ok {
					dates = append(dates, record["date"])
				} else {
					dates = append(dates, item)
				}
			}
			return map[string]any{"dates": dates}, nil
		}
		return map[string]any{"images": items}, nil
	}
	return payload, nil
}

func nasaNormalizePage(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return map[string]any{
		"size":          record["size"],
		"totalElements": record["total_elements"],
		"totalPages":    record["total_pages"],
		"number":        record["number"],
	}
}

func nasaAddString(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value := providers.ProviderOptionalString(input, inputKey); value != "" {
		query.Set(queryKey, value)
	}
}

func nasaAddInt(query url.Values, input map[string]any, inputKey, queryKey string) error {
	if n, ok, err := providers.ProviderOptionalInt(input, inputKey); err != nil {
		return err
	} else if ok {
		query.Set(queryKey, strconv.Itoa(n))
	}
	return nil
}

func nasaAddBool(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok := input[inputKey].(bool); ok {
		query.Set(queryKey, strconv.FormatBool(value))
	}
}

func nasaErrorMessage(payload any, raw []byte, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"msg", "error", "message", "error_message", "detail"} {
			if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}
	return "NASA request failed with status " + strconv.Itoa(status)
}
