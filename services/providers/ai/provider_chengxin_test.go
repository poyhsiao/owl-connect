package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chengxinTestCredentials = `{"apiKey":"chengxin-key"}`

func newChengxinTestExecutor(t *testing.T, handler http.HandlerFunc) *chengxinExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChengxinExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func chengxinSuccess(w http.ResponseWriter, data string) {
	_, _ = io.WriteString(w, `{"code":"0","data":`+data+`}`)
}

func TestChengxinActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		actionID string
		input    map[string]any
		path     string
		body     map[string]any
	}{
		{
			"search flights", "chengxin.search_flights",
			map[string]any{"departure": "北京", "destination": "上海", "extra": "明天"},
			"/flightResource", map[string]any{"departure": "北京", "destination": "上海", "lowPrice": false, "extra": "明天"},
		},
		{
			"search low price flights", "chengxin.search_flights",
			map[string]any{"departure": "北京", "lowPrice": true},
			"/flightResource", map[string]any{"departure": "北京", "lowPrice": true},
		},
		{
			"search trains", "chengxin.search_trains",
			map[string]any{"trainNumber": "G1"},
			"/trainResource", map[string]any{"trainNumber": "G1"},
		},
		{
			"search buses", "chengxin.search_buses",
			map[string]any{"departureStation": "站A", "arrivalStation": "站B"},
			"/busResource", map[string]any{"departureStation": "站A", "arrivalStation": "站B"},
		},
		{
			"search hotels", "chengxin.search_hotels",
			map[string]any{"destination": "苏州"},
			"/hotelResource", map[string]any{"destination": "苏州"},
		},
		{
			"search attractions", "chengxin.search_attractions",
			map[string]any{"destination": "苏州"},
			"/sceneryResource", map[string]any{"destination": "苏州"},
		},
		{
			"search travel", "chengxin.search_travel",
			map[string]any{"departure": "上海", "destination": "苏州"},
			"/travelResource", map[string]any{"departure": "上海", "destination": "苏州"},
		},
		{
			"search transport", "chengxin.search_transport",
			map[string]any{"departure": "上海", "destination": "苏州"},
			"/trafficResource", map[string]any{"departure": "上海", "destination": "苏州"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var gotPath, gotAuthorization, gotOrigin, gotReferer, gotAccept, gotMethod string
			var gotBody map[string]any
			executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotMethod = r.URL.Path, r.Method
				gotAuthorization, gotOrigin = r.Header.Get("authorization"), r.Header.Get("origin")
				gotReferer, gotAccept = r.Header.Get("referer"), r.Header.Get("accept")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				chengxinSuccess(w, `{"answer":"ok"}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: chengxinTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.actionID, err)
			}
			if gotMethod != http.MethodPost || gotPath != test.path {
				t.Fatalf("request = %s %s, want POST %s", gotMethod, gotPath, test.path)
			}
			if gotAuthorization != "Bearer chengxin-key" || gotOrigin != "https://www.ly.com" ||
				gotReferer != "https://www.ly.com/" || gotAccept != "application/json, text/plain, */*" {
				t.Fatalf("headers = %q %q %q %q", gotAuthorization, gotOrigin, gotReferer, gotAccept)
			}
			for key, want := range test.body {
				if !reflect.DeepEqual(gotBody[key], want) {
					t.Errorf("body %s = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if gotBody["channel"] != "webchat" || gotBody["surface"] != "webchat" || gotBody["version"] != "0.9.0" {
				t.Errorf("envelope body = %#v", gotBody)
			}
			if payload, ok := out.(map[string]any); !ok || payload["answer"] != "ok" {
				t.Errorf("output = %#v", out)
			}
		})
	}
}

func TestChengxinFlightNormalization(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		chengxinSuccess(w, `{
			"answer": " cheapest ",
			"flightDataList": [{
				"desc": "Cheapest",
				"flightList": [{
					"flightNo": "CA1", "depName": "Beijing", "arrName": "Shanghai", "price": 320,
					"segmentList": [{"segmentType": "TRAIN", "trafficNo": "G1", "runTimeMinutes": "30", "price": 50}],
					"transferInfoList": [{"transferCityName": "Nanjing", "intervalTimeDesc": "1h"}],
					"redirectUrl": "https://www.ly.com/flight"
				}],
				"supplementDepartTrafficList": [{"segmentType": "TRAIN", "trafficNo": "G2", "ticketList": [{"ticketType": "二等座", "ticketPrice": "55"}]}],
				"supplementTrafficType": "pre",
				"supplementTrafficList": [{"trafficNo": "ignored"}]
			}]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chengxin.search_flights", Input: map[string]any{"departure": "北京", "destination": "上海"}, Credentials: chengxinTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_flights: %v", err)
	}
	payload := out.(map[string]any)
	if payload["answer"] != " cheapest " {
		t.Errorf("answer = %#v", payload["answer"])
	}
	flights := payload["flights"].([]any)
	if len(flights) != 1 {
		t.Fatalf("flights = %#v", flights)
	}
	flight := flights[0].(map[string]any)
	if flight["groupIndex"] != 0 || flight["groupDescription"] != "Cheapest" || flight["flightNumber"] != "CA1" || flight["price"] != "320" {
		t.Errorf("flight = %#v", flight)
	}
	segments := flight["segments"].([]any)
	if len(segments) != 1 || segments[0].(map[string]any)["durationMinutes"] != 30 {
		t.Errorf("segments = %#v", segments)
	}
	if flight["transfers"].([]any)[0].(map[string]any)["city"] != "Nanjing" {
		t.Errorf("transfers = %#v", flight["transfers"])
	}
	supplemental := payload["supplementalTransport"].([]any)
	if len(supplemental) != 1 {
		t.Fatalf("supplementalTransport = %#v", supplemental)
	}
	segment := supplemental[0].(map[string]any)
	if segment["direction"] != "to_departure_airport" || segment["price"] != "55" || segment["number"] != "G2" {
		t.Errorf("supplemental segment = %#v", segment)
	}
}

func TestChengxinLowestTicketPrice(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		chengxinSuccess(w, `{
			"answer": "ok",
			"flightDataList": [{"desc": "Cheapest", "supplementDepartTrafficList": [
				{"segmentType": "TRAIN", "trafficNo": "D1", "ticketList": [{"ticketPrice": "200"}, {"ticketPrice": "35"}]}
			]}],
			"trainDataList": [{"desc": "Fast", "trainList": [
				{"trainNo": "G1", "price": null, "ticketList": [{"ticketPrice": "100"}, {"ticketPrice": "55"}, {"ticketPrice": "80"}]},
				{"trainNo": "G2", "price": "999", "ticketList": [{"ticketPrice": "100"}]}
			]}]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chengxin.search_travel", Input: map[string]any{"destination": "苏州"}, Credentials: chengxinTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_travel: %v", err)
	}
	payload := out.(map[string]any)
	trains := payload["trains"].([]any)
	if len(trains) != 2 {
		t.Fatalf("trains = %#v", trains)
	}
	if price := trains[0].(map[string]any)["price"]; price != "55" {
		t.Errorf("train price = %#v, want 55", price)
	}
	if price := trains[1].(map[string]any)["price"]; price != "999" {
		t.Errorf("explicit train price = %#v, want 999", price)
	}
	supplemental := payload["supplementalTransport"].([]any)
	if len(supplemental) != 1 || supplemental[0].(map[string]any)["price"] != "35" {
		t.Errorf("supplementalTransport = %#v", supplemental)
	}
}

func TestChengxinTravelNormalization(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		chengxinSuccess(w, `{
			"answer": "plan",
			"trainDataList": [{"desc": "Fast", "trainList": [{"trainNo": "G1", "ticketList": [{"ticketPrice": "100"}], "price": null}]}],
			"busDataList": [{"desc": "Bus", "busList": [{"coachNo": "B1", "runTimeMinutes": "90"}]}],
			"hotelDataList": [{"desc": "Hotel", "hotelList": [{"hotelId": "h1", "name": "H", "commentNum": "12"}]}],
			"sceneryDataList": [{"desc": "Scenery", "sceneryList": [{"sceneryId": "s1", "facilityList": ["parking", 2]}]}],
			"tripDataList": [{"desc": "Trip", "tripList": [{"tripId": "t1", "labelList": ["hot"], "destList": ["苏州"]}]}],
			"tripPlanDataList": [{"title": "plan 1"}, "ignored"],
			"ugcDataList": [{"desc": "Guide", "ugcList": [{"title": "Title", "nickName": "Ann", "redirectUrl": "https://www.ly.com/guide"}]}]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chengxin.search_travel", Input: map[string]any{"destination": "苏州"}, Credentials: chengxinTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_travel: %v", err)
	}
	payload := out.(map[string]any)
	if len(payload["trains"].([]any)) != 1 || len(payload["buses"].([]any)) != 1 ||
		len(payload["hotels"].([]any)) != 1 || len(payload["attractions"].([]any)) != 1 ||
		len(payload["products"].([]any)) != 1 || len(payload["plans"].([]any)) != 1 ||
		len(payload["articles"].([]any)) != 1 {
		t.Fatalf("payload = %#v", payload)
	}
	train := payload["trains"].([]any)[0].(map[string]any)
	if train["groupDescription"] != "Fast" || train["trainNumber"] != "G1" || train["price"] != "100" {
		t.Errorf("train = %#v", train)
	}
	bus := payload["buses"].([]any)[0].(map[string]any)
	if bus["coachNumber"] != "B1" || bus["durationMinutes"] != 90 {
		t.Errorf("bus = %#v", bus)
	}
	hotel := payload["hotels"].([]any)[0].(map[string]any)
	if hotel["id"] != "h1" || hotel["reviewCount"] != "12" {
		t.Errorf("hotel = %#v", hotel)
	}
	scenery := payload["attractions"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(scenery["facilities"], []any{"parking", "2"}) {
		t.Errorf("facilities = %#v", scenery["facilities"])
	}
	product := payload["products"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(product["labels"], []any{"hot"}) || !reflect.DeepEqual(product["destinations"], []any{"苏州"}) {
		t.Errorf("product = %#v", product)
	}
	article := payload["articles"].([]any)[0].(map[string]any)
	if article["name"] != "Title" || article["author"] != "Ann" || article["url"] != "https://www.ly.com/guide" {
		t.Errorf("article = %#v", article)
	}
}

func TestChengxinTransitNormalization(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		chengxinSuccess(w, `{
			"transitRoute": {"routes": [{
				"departName": "A", "destName": "B", "duration": "1200", "distance": 5000, "price": "-1",
				"steps": [[{"stepType": "walk", "distance": "100", "duration": "60",
					"vehicleInfo": {"type": "1", "detail": {"name": "1路", "onStation": "S", "offStation": "E", "stopNum": "5"}}}]]
			}]}
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chengxin.search_transport", Input: map[string]any{"departure": "A", "destination": "B"}, Credentials: chengxinTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_transport: %v", err)
	}
	routes := out.(map[string]any)["transitRoutes"].([]any)
	if len(routes) != 1 {
		t.Fatalf("transitRoutes = %#v", routes)
	}
	route := routes[0].(map[string]any)
	if route["durationSeconds"] != float64(1200) || route["distanceMeters"] != float64(5000) || route["price"] != nil {
		t.Errorf("route = %#v", route)
	}
	step := route["steps"].([]any)[0].(map[string]any)
	if step["lineName"] != "1路" || step["vehicleType"] != 1 || step["departureStation"] != "S" || step["stopCount"] != 5 {
		t.Errorf("step = %#v", step)
	}
}

func TestChengxinEnvelope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"success code one", http.StatusOK, `{"code":"1"}`, "", 0},
		{"nested envelope", http.StatusOK, `{"code":"0","data":{"code":"0","data":{"answer":"deep"}}}`, "", 0},
		{"error code three", http.StatusOK, `{"code":"3","message":"denied"}`, "provider_error", http.StatusBadGateway},
		{"error code 429", http.StatusOK, `{"code":"429","message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"http bad request", http.StatusBadRequest, `{"code":"400","message":"bad"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"http server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"missing code", http.StatusOK, `{"data":{}}`, "provider_error", http.StatusBadGateway},
		{"success without object data", http.StatusOK, `{"code":"0","data":"x"}`, "provider_error", http.StatusBadGateway},
		{"nested too deeply", http.StatusOK, `{"code":"0","data":{"code":"0","data":{"code":"0","data":{"code":"0","data":{"code":"0","data":{}}}}}}`, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{"empty body", http.StatusOK, ``, "provider_error", http.StatusBadGateway},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "chengxin.search_flights",
				Input:       map[string]any{"departure": "北京", "destination": "上海"},
				Credentials: chengxinTestCredentials,
			})
			if test.want == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				payload := out.(map[string]any)
				if test.name == "success code one" && len(payload["flights"].([]any)) != 0 {
					t.Errorf("payload = %#v", payload)
				}
				if test.name == "nested envelope" && payload["answer"] != "deep" {
					t.Errorf("payload = %#v", payload)
				}
				return
			}
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestChengxinInputErrors(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"flights without route", "chengxin.search_flights", map[string]any{}},
		{"flights departure without destination", "chengxin.search_flights", map[string]any{"departure": "北京"}},
		{"trains without route", "chengxin.search_trains", map[string]any{}},
		{"buses without route", "chengxin.search_buses", map[string]any{"departure": "北京"}},
		{"hotels without destination", "chengxin.search_hotels", map[string]any{}},
		{"attractions without destination", "chengxin.search_attractions", map[string]any{}},
		{"travel without destination", "chengxin.search_travel", map[string]any{"departure": "上海"}},
		{"transport without departure", "chengxin.search_transport", map[string]any{"destination": "苏州"}},
		{"non-string departure", "chengxin.search_flights", map[string]any{"departure": float64(1), "destination": "上海"}},
		{"non-boolean lowPrice", "chengxin.search_flights", map[string]any{"departure": "北京", "lowPrice": "yes"}},
		{"null lowPrice", "chengxin.search_flights", map[string]any{"departure": "北京", "lowPrice": nil}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: chengxinTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestChengxinCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"bad\nkey"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "chengxin.search_hotels", Input: map[string]any{"destination": "苏州"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestChengxinErrorRedactsKey(t *testing.T) {
	t.Parallel()

	executor := newChengxinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":"400","message":"rejected chengxin-key"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chengxin.search_hotels", Input: map[string]any{"destination": "苏州"}, Credentials: chengxinTestCredentials,
	})
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("error = %v, want a contract.RuntimeError", err)
	}
	if strings.Contains(runtimeError.Message, "chengxin-key") {
		t.Fatalf("message leaks the key: %q", runtimeError.Message)
	}
}

func TestChengxinUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewChengxinExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "chengxin.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
