package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestCaptainBiActions(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	tokenCode := float64(200)
	var lastPath, lastQuery, lastChannel, lastAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		lastAuth = r.Header.Get("authorization")
		if r.URL.Path == "/oauth2/token" {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("token multipart: %v", err)
			}
			if r.FormValue("grant_type") != "client_credentials" || r.FormValue("client_id") != "id" || r.FormValue("scope") != "all" {
				t.Errorf("token form = %v", r.MultipartForm.Value)
			}
			if tokenCode != 200 {
				_, _ = io.WriteString(w, `{"code":`+strconv.FormatFloat(tokenCode, 'f', -1, 64)+`,"msg":"bad app"}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"access_token":"token"}`)
			return
		}
		lastChannel = r.Header.Get("OpenChannelId")
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"msg":"denied"}`)
			return
		}
		switch r.URL.Path {
		case "/v1/open_user/get_channel_list":
			_, _ = io.WriteString(w, `{"code":200,"data":[{"id":1,"title":"Store"}],"max_result":100,"msg":"ok"}`)
		case "/v1/open_goods/get_goods_list":
			_, _ = io.WriteString(w, `{"code":200,"data":[{"id":2,"sku":"S"}],"max_result":2}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &captainBiExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "captainbi.list_stores",
		Input:       map[string]any{"page": float64(2), "rows": float64(10), "startModifiedTime": float64(1000), "endModifiedTime": float64(2000)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list stores: %v", err)
	}
	if lastPath != "/v1/open_user/get_channel_list" {
		t.Fatalf("path = %q", lastPath)
	}
	if lastQuery != "end_modified_time=2000&page=2&rows=10&start_modified_time=1000" {
		t.Fatalf("query = %q", lastQuery)
	}
	if lastAuth != "Bearer token" {
		t.Fatalf("authorization = %q", lastAuth)
	}
	stores := out.(map[string]any)["stores"].([]any)
	if stores[0].(map[string]any)["name"] != "Store" || out.(map[string]any)["hasMore"] != true {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "captainbi.list_products", Input: map[string]any{"openChannelId": "channel-1"}, Credentials: credentials}); err != nil {
		t.Fatalf("list products: %v", err)
	}
	if lastChannel != "channel-1" {
		t.Fatalf("open channel = %q", lastChannel)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "captainbi.list_products", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "captainbi.get_store_profit_report",
		Input:       map[string]any{"period": "month", "accountingBasis": "order", "reportDate": "20260101", "openChannelId": "channel-1"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "captainbi.list_stores",
		Input:       map[string]any{"startModifiedTime": float64(3000), "endModifiedTime": float64(2000)},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	apiStatus = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "captainbi.list_stores", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	apiStatus = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "captainbi.list_stores", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestCaptainBiIdentityAndProxy(t *testing.T) {
	t.Parallel()
	tokenCode := float64(200)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tokenCode != 200 {
			_, _ = io.WriteString(w, `{"code":`+strconv.FormatFloat(tokenCode, 'f', -1, 64)+`,"msg":"bad app"}`)
			return
		}
		_, _ = io.WriteString(w, `{"code":200,"access_token":"token"}`)
	}))
	t.Cleanup(server.Close)
	executor := &captainBiExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	tokenCode = 100904
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	tokenCode = 100902
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	proxy := NewCaptainBiProxy()
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "captainbi", Method: http.MethodPost, Path: "/v1/open_user/get_channel_list"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "captainbi", Method: http.MethodGet, Path: "/v1/unknown"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestCaptainBiReadActionRequests(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		actionID string
		input    map[string]any
		path     string
		query    string
		channel  string
		page     int
		pageSize int
		key      string
		response string
		item     map[string]any
	}{
		{
			name:     "list product details",
			actionID: "captainbi.list_product_details",
			input: map[string]any{
				"openChannelId":     "channel-1",
				"page":              float64(2),
				"rows":              float64(10),
				"startModifiedTime": float64(1000),
				"endModifiedTime":   float64(2000),
			},
			path:     "/v1/open_goods/get_goods_item_list",
			query:    "end_modified_time=2000&page=2&rows=10&start_modified_time=1000",
			channel:  "channel-1",
			page:     2,
			pageSize: 10,
			key:      "productDetails",
			response: `{"code":200,"msg":"ok","data":[{"amazon_goods_id":10,"fnsku":"F1","purchasing_cost_currency_code":"USD","purchasing_cost":1.5,"purchasing_cny_cost":"10.25","fba_cost":2,"your_price":9.99,"group_id":3,"tags_id":"a,b","create_time":111}]}`,
			item: map[string]any{
				"productId":            int64(10),
				"fnsku":                "F1",
				"purchaseCostCurrency": "USD",
				"purchaseCost":         1.5,
				"purchaseCostCny":      10.25,
				"fbaCost":              float64(2),
				"price":                9.99,
				"groupId":              int64(3),
				"tagIds":               "a,b",
				"createdAt":            int64(111),
			},
		},
		{
			name:     "list inventory",
			actionID: "captainbi.list_inventory",
			input: map[string]any{
				"openChannelId":     "channel-1",
				"startModifiedTime": float64(1000),
				"endModifiedTime":   float64(2000),
				"sku":               "S1",
				"asin":              "A1",
			},
			path:     "/v1/open_fba/inventory_list",
			query:    "asin=A1&end_modified_time=2000&page=1&rows=100&sku=S1&start_modified_time=1000",
			channel:  "channel-1",
			page:     1,
			pageSize: 100,
			key:      "inventory",
			response: `{"code":200,"msg":"ok","data":[{"id":7,"title":"T","asin":"A1","SKU":"S1","fulfillable_quantity":5,"_7_day_sale":3,"day_sale":1,"available_days":"12"}]}`,
			item: map[string]any{
				"id":                  int64(7),
				"title":               "T",
				"asin":                "A1",
				"sku":                 "S1",
				"fulfillableQuantity": int64(5),
				"sales7Days":          int64(3),
				"averageDailySales":   int64(1),
				"availableDays":       "12",
			},
		},
		{
			name:     "get business report",
			actionID: "captainbi.get_business_report",
			input: map[string]any{
				"openChannelId":   "channel-1",
				"startCreateTime": float64(1000),
				"endCreateTime":   float64(2000),
			},
			path:     "/v1/open_goods/get_business_report",
			query:    "end_create_time=2000&page=1&rows=100&start_create_time=1000",
			channel:  "channel-1",
			page:     1,
			pageSize: 100,
			key:      "metrics",
			response: `{"code":200,"msg":"ok","data":[{"id":1,"parent_asin":"PA","number_of_visits":"10","percentage_of_buyer_visits":0.5,"types_of_goods_ordered":2,"sales_of_ordered_goods":3.5}]}`,
			item: map[string]any{
				"id":                   int64(1),
				"parentAsin":           "PA",
				"visits":               "10",
				"buyerVisitPercentage": 0.5,
				"unitsOrdered":         float64(2),
				"sales":                3.5,
			},
		},
		{
			name:     "get store profit report",
			actionID: "captainbi.get_store_profit_report",
			input: map[string]any{
				"openChannelId":   "channel-1",
				"period":          "day",
				"accountingBasis": "order",
				"reportDate":      "20260101",
			},
			path:     "/v1/open_channel_finance/get_analysis_by_order",
			query:    "page=1&report_date=20260101&rows=100",
			channel:  "channel-1",
			page:     1,
			pageSize: 100,
			key:      "profits",
			response: `{"code":200,"msg":"ok","data":[{"channel_id":2,"site_id":1,"time":"20260101","cost_profit_total_income":100,"cost_profit_profit":20,"cost_profit_profit_rate":0.2,"sale_sales_quota":80,"cpc_cost":5,"platform_expenses":3}]}`,
			item: map[string]any{
				"channelId":        int64(2),
				"siteId":           int64(1),
				"reportTime":       "20260101",
				"totalIncome":      float64(100),
				"profit":           float64(20),
				"profitRate":       0.2,
				"sales":            float64(80),
				"advertisingCost":  float64(5),
				"platformExpenses": float64(3),
			},
		},
		{
			name:     "get product profit report",
			actionID: "captainbi.get_product_profit_report",
			input: map[string]any{
				"openChannelId":   "channel-1",
				"period":          "month",
				"accountingBasis": "finance",
				"reportDate":      "202601",
			},
			path:     "/v1/open_goods_finance/get_month_analysis_by_finance",
			query:    "page=1&report_date=202601&rows=100",
			channel:  "channel-1",
			page:     1,
			pageSize: 100,
			key:      "profits",
			response: `{"code":200,"msg":"ok","data":[{"sku":"S1","cost_profit_total_pay":40,"sale_return_goods_number":2,"purchase_logistics_purchase_cost":7}]}`,
			item: map[string]any{
				"sku":           "S1",
				"totalExpenses": float64(40),
				"unitsReturned": float64(2),
				"productCost":   float64(7),
			},
		},
		{
			name:     "list returns",
			actionID: "captainbi.list_returns",
			input: map[string]any{
				"openChannelId":     "channel-1",
				"startModifiedTime": float64(1000),
				"endModifiedTime":   float64(2000),
				"reportDate":        "20260101",
			},
			path:     "/v1/open_order/get_return_report",
			query:    "end_modified_time=2000&page=1&report_date=20260101&rows=100&start_modified_time=1000",
			channel:  "channel-1",
			page:     1,
			pageSize: 100,
			key:      "returns",
			response: `{"code":200,"msg":"ok","data":[{"id":3,"order_id":"O1","channel_id":2,"asin":"A","sku":"S","order_time":100,"return_data":200,"return_nums":1,"return_reason":"damaged","status":"done","fulfillment_center_id":"FC","detailed_disposition":"sellable"}]}`,
			item: map[string]any{
				"id":                  int64(3),
				"orderId":             "O1",
				"channelId":           int64(2),
				"asin":                "A",
				"sku":                 "S",
				"orderTime":           int64(100),
				"returnDate":          int64(200),
				"quantity":            int64(1),
				"reason":              "damaged",
				"status":              "done",
				"fulfillmentCenterId": "FC",
				"disposition":         "sellable",
			},
		},
		{
			name:     "list refunds",
			actionID: "captainbi.list_refunds",
			input: map[string]any{
				"openChannelId":     "channel-1",
				"startModifiedTime": float64(1000),
				"endModifiedTime":   float64(2000),
			},
			path:     "/v1/open_order/get_refund_list",
			query:    "end_modified_time=2000&page=1&rows=100&start_modified_time=1000",
			channel:  "channel-1",
			page:     1,
			pageSize: 100,
			key:      "refunds",
			response: `{"code":200,"msg":"ok","data":[{"id":4,"order_id":"O2","refund":12.5,"return_and_return_commission":1,"distribution_fee":2,"fba_refund_treatment_fee":3,"fba_refund_fee":4,"refund_management_fee":5,"reason":"r","disposition":"d","status":"s","quantity":2,"refund_time":300,"returned_date":250}]}`,
			item: map[string]any{
				"id":                    int64(4),
				"orderId":               "O2",
				"refundAmount":          12.5,
				"returnCommission":      float64(1),
				"distributionFee":       float64(2),
				"fbaRefundTreatmentFee": float64(3),
				"fbaRefundFee":          float64(4),
				"refundManagementFee":   float64(5),
				"reason":                "r",
				"disposition":           "d",
				"status":                "s",
				"quantity":              int64(2),
				"refundTime":            int64(300),
				"returnedDate":          int64(250),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var method, path, query, auth, channel string
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/oauth2/token" {
					_, _ = io.WriteString(w, `{"code":200,"access_token":"token"}`)
					return
				}
				method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
				auth = r.Header.Get("authorization")
				channel = r.Header.Get("OpenChannelId")
				if r.URL.Path != tc.path {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = io.WriteString(w, tc.response)
			})
			executor := &captainBiExecutor{client: server.Client(), apiURL: server.URL}

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Input:       tc.input,
				Credentials: `{"clientId":"id","clientSecret":"secret"}`,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.actionID, err)
			}
			if method != http.MethodGet {
				t.Fatalf("method = %q", method)
			}
			if path != tc.path {
				t.Fatalf("path = %q, want %q", path, tc.path)
			}
			if query != tc.query {
				t.Fatalf("query = %q, want %q", query, tc.query)
			}
			if auth != "Bearer token" {
				t.Fatalf("authorization = %q", auth)
			}
			if channel != tc.channel {
				t.Fatalf("open channel = %q, want %q", channel, tc.channel)
			}
			result := out.(map[string]any)
			if result["page"] != tc.page || result["pageSize"] != tc.pageSize {
				t.Fatalf("page/pageSize = %#v/%#v", result["page"], result["pageSize"])
			}
			if result["total"] != nil || result["hasMore"] != nil || result["message"] != "ok" {
				t.Fatalf("total/hasMore/message = %#v/%#v/%#v", result["total"], result["hasMore"], result["message"])
			}
			items, ok := result[tc.key].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("%s = %#v", tc.key, result[tc.key])
			}
			if !reflect.DeepEqual(items[0], tc.item) {
				t.Fatalf("item = %#v, want %#v", items[0], tc.item)
			}
		})
	}
}
