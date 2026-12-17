package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const quickChartBaseURL = "https://quickchart.io"

// QuickChartExecutor is a Go-native port of the original no_auth URL
// builders. It is intentionally not registered in DefaultCatalog until its
// full action set and feature coverage are migrated.
type QuickChartExecutor struct{}

func (QuickChartExecutor) Execute(_ context.Context, req ExecuteRequest) (any, error) {
	var url string
	var err error
	switch req.ActionID {
	case "quickchart.build_chart_url":
		url, err = quickChartChartURL(req.Input)
	case "quickchart.build_qr_url":
		url, err = quickChartQRURL(req.Input)
	default:
		return nil, fmt.Errorf("unsupported quickchart action %s", req.ActionID)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"url": url}, nil
}

func quickChartChartURL(input map[string]any) (string, error) {
	chart, ok := input["chart"].(map[string]any)
	if !ok || len(chart) == 0 {
		return "", fmt.Errorf("chart must be a non-empty object")
	}
	raw, err := json.Marshal(chart)
	if err != nil {
		return "", fmt.Errorf("encode chart: %w", err)
	}
	params := []string{"chart=" + jsEncode(string(raw))}
	for _, key := range []string{"width", "height", "devicePixelRatio", "backgroundColor", "version", "format"} {
		value, present, err := quickChartParam(input, key)
		if err != nil {
			return "", err
		}
		if present {
			params = append(params, key+"="+value)
		}
	}
	return quickChartBaseURL + "/chart?" + strings.Join(params, "&"), nil
}

func quickChartQRURL(input map[string]any) (string, error) {
	text, ok := input["text"].(string)
	if !ok || text == "" {
		return "", fmt.Errorf("text is required")
	}
	params := []string{"text=" + jsEncode(text)}
	for _, key := range []string{"size", "margin", "dark", "light", "ecLevel", "format"} {
		value, present, err := quickChartParam(input, key)
		if err != nil {
			return "", err
		}
		if present {
			params = append(params, key+"="+value)
		}
	}
	return quickChartBaseURL + "/qr?" + strings.Join(params, "&"), nil
}

func quickChartParam(input map[string]any, key string) (string, bool, error) {
	value, ok := input[key]
	if !ok || value == nil {
		return "", false, nil
	}
	switch v := value.(type) {
	case string:
		if v == "" {
			return "", false, nil
		}
		return jsEncode(v), true, nil
	case float64:
		if v == 0 {
			return "", false, nil
		}
		if math.Trunc(v) != v {
			return "", false, fmt.Errorf("%s must be an integer", key)
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true, nil
	case int:
		if v == 0 {
			return "", false, nil
		}
		return strconv.Itoa(v), true, nil
	default:
		return "", false, fmt.Errorf("%s has unsupported type %T", key, value)
	}
}

// jsEncode matches encodeURIComponent for URL query values, including the
// characters Go's QueryEscape encodes differently (space and !'()*).
func jsEncode(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.ContainsRune("-_.~!'()*", rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}
