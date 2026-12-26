package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const detrackBaseURL = "https://app.detrack.com/api/v2"

type detrackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDetrackExecutor() *detrackExecutor {
	return &detrackExecutor{}
}

func (e *detrackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "detrack.list_jobs", "detrack.create_job", "detrack.get_job",
		"detrack.update_job", "detrack.delete_job", "detrack.search_jobs", "detrack.list_depots":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Detrack", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input

	switch req.ActionID {
	case "detrack.list_jobs":
		query := detrackQuery(map[string]any{
			"page": input["page"], "limit": input["limit"], "sort": input["sort"],
			"type": input["type"], "date": input["date"], "assign_to": input["assignTo"],
			"status": input["status"], "do_number": input["doNumber"], "query": input["query"],
		})
		payload, err := e.call(ctx, http.MethodGet, "/dn/jobs", headers, nil, secret, query)
		if err != nil {
			return nil, err
		}
		return detrackJobList(payload)
	case "detrack.create_job":
		if strings.TrimSpace(providers.ProviderOptionalString(input, "address")) == "" &&
			strings.TrimSpace(providers.ProviderOptionalString(input, "addressLine1")) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "address or addressLine1 is required.")
		}
		items, err := detrackJobItems(input["items"])
		if err != nil {
			return nil, err
		}
		jobType := providers.ProviderOptionalString(input, "type")
		if jobType == "" {
			jobType = "Delivery"
		}
		data := detrackCompact(map[string]any{
			"type": jobType, "do_number": input["doNumber"], "date": input["date"],
		})
		for key, value := range detrackMutableFields(input, items) {
			data[key] = value
		}
		payload, err := e.call(ctx, http.MethodPost, "/dn/jobs", headers, map[string]any{"data": data}, secret)
		if err != nil {
			return nil, err
		}
		return detrackSingleJob(payload)
	case "detrack.get_job", "detrack.update_job", "detrack.delete_job":
		doNumber, err := providers.ProviderInputString(input, "doNumber")
		if err != nil {
			return nil, err
		}
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil, err
		}
		path := "/dn/jobs/" + providers.JSEncode(doNumber) + "/" + providers.JSEncode(date)
		query := detrackQuery(map[string]any{"type": input["type"]})
		method := http.MethodGet
		var body any
		if req.ActionID == "detrack.delete_job" {
			method = http.MethodDelete
		} else if req.ActionID == "detrack.update_job" {
			method = http.MethodPut
			items, err := detrackJobItems(input["items"])
			if err != nil {
				return nil, err
			}
			fields := detrackMutableFields(input, items)
			if len(fields) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "at least one job field must be provided for update.")
			}
			body = map[string]any{"data": fields}
		}
		payload, err := e.call(ctx, method, path, headers, body, secret, query)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "detrack.delete_job" {
			return map[string]any{"deleted": true}, nil
		}
		return detrackSingleJob(payload)
	case "detrack.search_jobs":
		dateRange := detrackDateRange(input["dateFrom"], input["dateTo"])
		startDateRange := detrackDateRange(input["startDateFrom"], input["startDateTo"])
		data := detrackCompact(map[string]any{
			"type": input["type"], "do_number": input["doNumber"], "do_numbers": input["doNumbers"],
			"dates": dateRange, "start_dates": startDateRange, "statuses": input["statuses"],
			"groups": input["groups"], "vehicles": input["vehicles"],
			"account_number": input["accountNumber"], "address": input["address"],
			"deliver_to_collect_from": input["contactName"], "customer": input["customer"],
			"department": input["department"], "invoice_number": input["invoiceNumber"],
			"job_type": input["jobType"], "open_to_marketplace": input["openToMarketplace"],
			"order_number": input["orderNumber"], "run_number": input["runNumber"],
			"tracking_number": input["trackingNumber"], "zone": input["zone"],
			"page": input["page"], "limit": input["limit"],
		})
		payload, err := e.call(ctx, http.MethodPost, "/dn/jobs/search", headers, map[string]any{"data": data}, secret)
		if err != nil {
			return nil, err
		}
		return detrackJobList(payload)
	default:
		query := detrackQuery(map[string]any{"page": input["page"], "limit": input["limit"]})
		payload, err := e.call(ctx, http.MethodGet, "/dn/depots", headers, nil, secret, query)
		if err != nil {
			return nil, err
		}
		envelope, err := detrackEnvelope(payload)
		if err != nil {
			return nil, err
		}
		if _, ok := envelope["links"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Detrack returned invalid depot pagination links.")
		}
		if _, ok := envelope["total_count"].(float64); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Detrack returned an invalid depot count.")
		}
		return map[string]any{"depots": envelope["data"], "links": envelope["links"], "totalCount": envelope["total_count"]}, nil
	}
}

func (e *detrackExecutor) call(ctx context.Context, method, path string, headers map[string]string, body any, secret string, query ...url.Values) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = detrackBaseURL
	}
	target := providers.ProviderURL(base, path, nil)
	if len(query) > 0 {
		target = providers.ProviderURL(base, path, query[0])
	}

	return providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	}, "Detrack", secret)
}

func detrackQuery(values map[string]any) url.Values {
	query := url.Values{}
	for key, value := range values {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case float64:
			query.Set(key, providers.ProviderStringValue(typed))
		case int:
			query.Set(key, providers.ProviderStringValue(float64(typed)))
		}
	}

	return query
}

func detrackCompact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		result[key] = value
	}

	return result
}

func detrackMutableFields(input map[string]any, items any) map[string]any {
	return detrackCompact(map[string]any{
		"address": input["address"], "start_date": input["startDate"],
		"time_window_from": input["timeWindowFrom"], "time_window_to": input["timeWindowTo"],
		"job_time": input["jobTime"], "tracking_number": input["trackingNumber"],
		"order_number": input["orderNumber"], "address_lat": input["addressLatitude"],
		"address_lng": input["addressLongitude"], "company_name": input["companyName"],
		"address_1": input["addressLine1"], "address_2": input["addressLine2"],
		"address_3": input["addressLine3"], "postal_code": input["postalCode"],
		"city": input["city"], "state": input["state"], "country": input["country"],
		"deliver_to_collect_from": input["contactName"], "phone_number": input["phoneNumber"],
		"instructions": input["instructions"], "assign_to": input["assignTo"],
		"notify_email": input["notifyEmail"], "webhook_url": input["webhookUrl"],
		"zone": input["zone"], "customer": input["customer"], "account_number": input["accountNumber"],
		"invoice_number": input["invoiceNumber"], "invoice_amount": input["invoiceAmount"],
		"group_name": input["groupName"], "weight": input["weight"], "boxes": input["boxes"],
		"cartons": input["cartons"], "pieces": input["pieces"], "pallets": input["pallets"],
		"run_number": input["runNumber"], "remarks": input["remarks"], "service_type": input["serviceType"],
		"vehicle_type": input["vehicleType"], "items": items,
	})
}

func detrackJobItems(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "items must be an array.")
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		source, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each item must be an object.")
		}
		result = append(result, detrackCompact(map[string]any{
			"sku": source["sku"], "purchase_order_number": source["purchaseOrderNumber"],
			"batch_number": source["batchNumber"], "expiry_date": source["expiryDate"],
			"description": source["description"], "comments": source["comments"],
			"quantity": source["quantity"], "unit_of_measure": source["unitOfMeasure"],
			"weight": source["weight"], "serial_numbers": source["serialNumbers"],
		}))
	}

	return result, nil
}

func detrackDateRange(from, to any) any {
	rangeObject := detrackCompact(map[string]any{"from": from, "to": to})
	if len(rangeObject) == 0 {
		return nil
	}

	return rangeObject
}

func detrackEnvelope(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Detrack returned an invalid response envelope.")
	}

	return record, nil
}

func detrackJobList(payload any) (any, error) {
	envelope, err := detrackEnvelope(payload)
	if err != nil {
		return nil, err
	}
	if _, ok := envelope["links"].(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Detrack returned invalid job pagination links.")
	}

	return map[string]any{"jobs": envelope["data"], "links": envelope["links"]}, nil
}

func detrackSingleJob(payload any) (any, error) {
	envelope, err := detrackEnvelope(payload)
	if err != nil {
		return nil, err
	}
	if _, ok := envelope["data"].(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Detrack returned an invalid job.")
	}

	return map[string]any{"job": envelope["data"]}, nil
}

func NewDetrackProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Detrack", detrackBaseURL, func(apiKey string) (string, string) {
		return "X-API-KEY", apiKey
	})
}
