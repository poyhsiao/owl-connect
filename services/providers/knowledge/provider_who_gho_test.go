package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestWhoGhoExecutorBuildsODataQuery(t *testing.T) {
	t.Parallel()
	var queries []url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		_, _ = io.WriteString(w, `{"value":[{"code":"A"},{"code":"B"}]}`)
	})

	executor := NewWhoGhoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "who_gho.list_dimension_values",
		Input:    map[string]any{"dimensionCode": "COUNTRY", "top": 10},
	})
	if err != nil {
		t.Fatalf("dimension values: %v", err)
	}
	if out.(map[string]any)["count"] != 2 || queries[0].Get("$top") != "10" {
		t.Fatalf("out=%#v query=%v", out, queries[0])
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "who_gho.get_indicator_data",
		Input: map[string]any{
			"indicatorCode": "WHOSIS_000001",
			"filters":       []any{map[string]any{"field": "SpatialDim", "operator": "eq", "value": "GLOBAL"}},
			"startYear":     2020,
			"endYear":       2021,
		},
	})
	if err != nil {
		t.Fatalf("indicator data: %v", err)
	}
	filter := queries[1].Get("$filter")
	if !strings.Contains(filter, "SpatialDim eq 'GLOBAL'") || !strings.Contains(filter, "TimeDim ge 2020") ||
		!strings.Contains(filter, "TimeDim le 2021") {
		t.Fatalf("filter = %q", filter)
	}

	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "who_gho.list_dimensions"}); err != nil {
		t.Fatalf("list dimensions: %v", err)
	}
	if queries[2].Get("$top") != "100" {
		t.Fatalf("dimensions query = %v", queries[2])
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "who_gho.search_indicators",
		Input:    map[string]any{"query": "malaria", "exactMatch": true},
	})
	if err != nil {
		t.Fatalf("search indicators: %v", err)
	}
	if filter := queries[3].Get("$filter"); filter != "IndicatorName eq 'malaria'" {
		t.Fatalf("indicator filter = %q", filter)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "who_gho.get_indicator_data",
		Input:    map[string]any{"indicatorCode": "A", "startYear": 2022, "endYear": 2021},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "who_gho.list_dimension_values",
		Input:    map[string]any{"dimensionCode": "A B"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, filter := range []map[string]any{
		{"field": "Bogus", "operator": "eq", "value": "x"},
		{"field": "SpatialDim", "operator": "contains", "value": "x"},
	} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "who_gho.get_indicator_data",
			Input:    map[string]any{"indicatorCode": "A", "filters": []any{filter}},
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}
