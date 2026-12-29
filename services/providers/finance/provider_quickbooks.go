package finance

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
	quickbooksProductionAPIBaseURL = "https://quickbooks.api.intuit.com/v3/company"
	quickbooksSandboxAPIBaseURL    = "https://sandbox-quickbooks.api.intuit.com/v3/company"
)

type QuickBooksRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var quickbooksRequiredFields = map[string][]string{
	"quickbooks.batch":                       []string{"items"},
	"quickbooks.create_account":              []string{"body"},
	"quickbooks.create_bill":                 []string{"body"},
	"quickbooks.create_bill_payment":         []string{"body"},
	"quickbooks.create_credit_memo":          []string{"body"},
	"quickbooks.create_credit_term":          []string{"body"},
	"quickbooks.create_customer":             []string{"display_name"},
	"quickbooks.create_department":           []string{"body"},
	"quickbooks.create_deposit":              []string{"body"},
	"quickbooks.create_employee":             []string{"body"},
	"quickbooks.create_estimate":             []string{"body"},
	"quickbooks.create_invoice":              []string{"customer_ref", "lines"},
	"quickbooks.create_journal_code":         []string{"body"},
	"quickbooks.create_journal_entry":        []string{"body"},
	"quickbooks.create_payment":              []string{"customer_ref", "total_amount"},
	"quickbooks.create_payment_method":       []string{"body"},
	"quickbooks.create_product":              []string{"body"},
	"quickbooks.create_purchase":             []string{"body"},
	"quickbooks.create_purchase_order":       []string{"body"},
	"quickbooks.create_record":               []string{"object_name", "body"},
	"quickbooks.create_refund_receipt":       []string{"body"},
	"quickbooks.create_sales_receipt":        []string{"body"},
	"quickbooks.create_tax_agency":           []string{"body"},
	"quickbooks.create_time_activity":        []string{"body"},
	"quickbooks.create_transfer":             []string{"body"},
	"quickbooks.create_vendor":               []string{"body"},
	"quickbooks.create_vendor_credit":        []string{"body"},
	"quickbooks.delete_account":              []string{"id"},
	"quickbooks.delete_attachment":           []string{"id"},
	"quickbooks.delete_bill":                 []string{"id"},
	"quickbooks.delete_bill_payment":         []string{"id"},
	"quickbooks.delete_credit_memo":          []string{"id"},
	"quickbooks.delete_credit_term":          []string{"id"},
	"quickbooks.delete_customer":             []string{"id"},
	"quickbooks.delete_department":           []string{"id"},
	"quickbooks.delete_deposit":              []string{"id"},
	"quickbooks.delete_employee":             []string{"id"},
	"quickbooks.delete_estimate":             []string{"id"},
	"quickbooks.delete_invoice":              []string{"id"},
	"quickbooks.delete_journal_entry":        []string{"id"},
	"quickbooks.delete_payment":              []string{"id"},
	"quickbooks.delete_payment_method":       []string{"id"},
	"quickbooks.delete_product":              []string{"id"},
	"quickbooks.delete_purchase":             []string{"id"},
	"quickbooks.delete_purchase_order":       []string{"id"},
	"quickbooks.delete_record":               []string{"object_name", "id"},
	"quickbooks.delete_refund_receipt":       []string{"id"},
	"quickbooks.delete_sales_receipt":        []string{"id"},
	"quickbooks.delete_time_activity":        []string{"id"},
	"quickbooks.delete_transfer":             []string{"id"},
	"quickbooks.delete_vendor":               []string{"id"},
	"quickbooks.delete_vendor_credit":        []string{"id"},
	"quickbooks.get_account":                 []string{"id"},
	"quickbooks.get_attachment":              []string{"id"},
	"quickbooks.get_attachment_download_url": []string{"id"},
	"quickbooks.get_bill":                    []string{"id"},
	"quickbooks.get_bill_payment":            []string{"id"},
	"quickbooks.get_changes":                 []string{"entities", "changed_since"},
	"quickbooks.get_company_info":            nil,
	"quickbooks.get_credit_memo":             []string{"id"},
	"quickbooks.get_credit_term":             []string{"id"},
	"quickbooks.get_customer":                []string{"id"},
	"quickbooks.get_department":              []string{"id"},
	"quickbooks.get_deposit":                 []string{"id"},
	"quickbooks.get_employee":                []string{"id"},
	"quickbooks.get_estimate":                []string{"id"},
	"quickbooks.get_exchange_rate":           []string{"currency_code"},
	"quickbooks.get_invoice":                 []string{"id"},
	"quickbooks.get_journal_code":            []string{"id"},
	"quickbooks.get_journal_entry":           []string{"id"},
	"quickbooks.get_payment":                 []string{"id"},
	"quickbooks.get_payment_method":          []string{"id"},
	"quickbooks.get_preferences":             nil,
	"quickbooks.get_product":                 []string{"id"},
	"quickbooks.get_purchase":                []string{"id"},
	"quickbooks.get_purchase_order":          []string{"id"},
	"quickbooks.get_record":                  []string{"object_name", "id"},
	"quickbooks.get_refund_receipt":          []string{"id"},
	"quickbooks.get_report":                  []string{"report_name"},
	"quickbooks.get_sales_receipt":           []string{"id"},
	"quickbooks.get_tax_agency":              []string{"id"},
	"quickbooks.get_tax_code":                []string{"id"},
	"quickbooks.get_tax_rate":                []string{"id"},
	"quickbooks.get_time_activity":           []string{"id"},
	"quickbooks.get_transfer":                []string{"id"},
	"quickbooks.get_vendor":                  []string{"id"},
	"quickbooks.get_vendor_credit":           []string{"id"},
	"quickbooks.list_accounts":               nil,
	"quickbooks.list_attachments":            nil,
	"quickbooks.list_bill_payments":          nil,
	"quickbooks.list_bills":                  nil,
	"quickbooks.list_budgets":                nil,
	"quickbooks.list_classes":                nil,
	"quickbooks.list_credit_memos":           nil,
	"quickbooks.list_credit_terms":           nil,
	"quickbooks.list_currencies":             nil,
	"quickbooks.list_customers":              nil,
	"quickbooks.list_departments":            nil,
	"quickbooks.list_deposits":               nil,
	"quickbooks.list_employees":              nil,
	"quickbooks.list_estimates":              nil,
	"quickbooks.list_invoices":               nil,
	"quickbooks.list_journal_codes":          nil,
	"quickbooks.list_journal_entries":        nil,
	"quickbooks.list_payment_methods":        nil,
	"quickbooks.list_payments":               nil,
	"quickbooks.list_products":               nil,
	"quickbooks.list_purchase_orders":        nil,
	"quickbooks.list_purchases":              nil,
	"quickbooks.list_records":                []string{"object_name"},
	"quickbooks.list_refund_receipts":        nil,
	"quickbooks.list_sales_receipts":         nil,
	"quickbooks.list_tax_agencies":           nil,
	"quickbooks.list_tax_codes":              nil,
	"quickbooks.list_tax_rates":              nil,
	"quickbooks.list_time_activities":        nil,
	"quickbooks.list_transfers":              nil,
	"quickbooks.list_vendor_credits":         nil,
	"quickbooks.list_vendors":                nil,
	"quickbooks.ping":                        nil,
	"quickbooks.update_attachment":           []string{"id", "body"},
	"quickbooks.update_bill":                 []string{"id", "body"},
	"quickbooks.update_bill_payment":         []string{"id", "body"},
	"quickbooks.update_credit_memo":          []string{"id", "body"},
	"quickbooks.update_credit_term":          []string{"id", "body"},
	"quickbooks.update_customer":             []string{"id"},
	"quickbooks.update_department":           []string{"id", "body"},
	"quickbooks.update_deposit":              []string{"id", "body"},
	"quickbooks.update_employee":             []string{"id", "body"},
	"quickbooks.update_estimate":             []string{"id", "body"},
	"quickbooks.update_invoice":              []string{"id"},
	"quickbooks.update_journal_code":         []string{"id", "body"},
	"quickbooks.update_journal_entry":        []string{"id", "body"},
	"quickbooks.update_payment":              []string{"id", "body"},
	"quickbooks.update_product":              []string{"id", "body"},
	"quickbooks.update_purchase":             []string{"id", "body"},
	"quickbooks.update_purchase_order":       []string{"id", "body"},
	"quickbooks.update_record":               []string{"object_name", "id", "body"},
	"quickbooks.update_refund_receipt":       []string{"id", "body"},
	"quickbooks.update_sales_receipt":        []string{"id", "body"},
	"quickbooks.update_time_activity":        []string{"id", "body"},
	"quickbooks.update_transfer":             []string{"id", "body"},
	"quickbooks.update_vendor":               []string{"id", "body"},
	"quickbooks.update_vendor_credit":        []string{"id", "body"},
	"quickbooks.upload_attachment":           []string{"file_name", "content_type", "content_base64"},
	"quickbooks.void_invoice":                []string{"id"},
	"quickbooks.void_payment":                []string{"id"},
}

var quickbooksRoutes = map[string]QuickBooksRoute{
	"quickbooks.batch": {
		Method: "POST",
		Path:   "/batch",
		Body:   []string{"items"},
	},
	"quickbooks.create_account": {
		Method: "POST",
		Path:   "/create-account",
		Body:   []string{"body"},
	},
	"quickbooks.create_bill": {
		Method: "POST",
		Path:   "/create-bill",
		Body:   []string{"body"},
	},
	"quickbooks.create_bill_payment": {
		Method: "POST",
		Path:   "/create-bill-payment",
		Body:   []string{"body"},
	},
	"quickbooks.create_credit_memo": {
		Method: "POST",
		Path:   "/create-credit-memo",
		Body:   []string{"body"},
	},
	"quickbooks.create_credit_term": {
		Method: "POST",
		Path:   "/create-credit-term",
		Body:   []string{"body"},
	},
	"quickbooks.create_customer": {
		Method: "POST",
		Path:   "/create-customer",
		Body:   []string{"display_name", "given_name", "family_name", "company_name", "email", "phone", "notes", "billing_address", "shipping_address", "additional_fields"},
	},
	"quickbooks.create_department": {
		Method: "POST",
		Path:   "/create-department",
		Body:   []string{"body"},
	},
	"quickbooks.create_deposit": {
		Method: "POST",
		Path:   "/create-deposit",
		Body:   []string{"body"},
	},
	"quickbooks.create_employee": {
		Method: "POST",
		Path:   "/create-employee",
		Body:   []string{"body"},
	},
	"quickbooks.create_estimate": {
		Method: "POST",
		Path:   "/create-estimate",
		Body:   []string{"body"},
	},
	"quickbooks.create_invoice": {
		Method: "POST",
		Path:   "/create-invoice",
		Body:   []string{"customer_ref", "lines", "txn_date", "due_date", "doc_number", "private_note", "customer_memo", "bill_email", "currency_ref", "additional_fields"},
	},
	"quickbooks.create_journal_code": {
		Method: "POST",
		Path:   "/create-journal-code",
		Body:   []string{"body"},
	},
	"quickbooks.create_journal_entry": {
		Method: "POST",
		Path:   "/create-journal-entry",
		Body:   []string{"body"},
	},
	"quickbooks.create_payment": {
		Method: "POST",
		Path:   "/create-payment",
		Body:   []string{"customer_ref", "total_amount", "txn_date", "payment_method_ref", "deposit_to_account_ref", "payment_ref_num", "private_note", "applied_to", "additional_fields"},
	},
	"quickbooks.create_payment_method": {
		Method: "POST",
		Path:   "/create-payment-method",
		Body:   []string{"body"},
	},
	"quickbooks.create_product": {
		Method: "POST",
		Path:   "/create-product",
		Body:   []string{"body"},
	},
	"quickbooks.create_purchase": {
		Method: "POST",
		Path:   "/create-purchase",
		Body:   []string{"body"},
	},
	"quickbooks.create_purchase_order": {
		Method: "POST",
		Path:   "/create-purchase-order",
		Body:   []string{"body"},
	},
	"quickbooks.create_record": {
		Method: "POST",
		Path:   "/create-record",
		Body:   []string{"object_name", "body"},
	},
	"quickbooks.create_refund_receipt": {
		Method: "POST",
		Path:   "/create-refund-receipt",
		Body:   []string{"body"},
	},
	"quickbooks.create_sales_receipt": {
		Method: "POST",
		Path:   "/create-sales-receipt",
		Body:   []string{"body"},
	},
	"quickbooks.create_tax_agency": {
		Method: "POST",
		Path:   "/create-tax-agency",
		Body:   []string{"body"},
	},
	"quickbooks.create_time_activity": {
		Method: "POST",
		Path:   "/create-time-activity",
		Body:   []string{"body"},
	},
	"quickbooks.create_transfer": {
		Method: "POST",
		Path:   "/create-transfer",
		Body:   []string{"body"},
	},
	"quickbooks.create_vendor": {
		Method: "POST",
		Path:   "/create-vendor",
		Body:   []string{"body"},
	},
	"quickbooks.create_vendor_credit": {
		Method: "POST",
		Path:   "/create-vendor-credit",
		Body:   []string{"body"},
	},
	"quickbooks.delete_account": {
		Method: "DELETE",
		Path:   "/delete-account",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_attachment": {
		Method: "DELETE",
		Path:   "/delete-attachment",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_bill": {
		Method: "DELETE",
		Path:   "/delete-bill",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_bill_payment": {
		Method: "DELETE",
		Path:   "/delete-bill-payment",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_credit_memo": {
		Method: "DELETE",
		Path:   "/delete-credit-memo",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_credit_term": {
		Method: "DELETE",
		Path:   "/delete-credit-term",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_customer": {
		Method: "DELETE",
		Path:   "/delete-customer",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_department": {
		Method: "DELETE",
		Path:   "/delete-department",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_deposit": {
		Method: "DELETE",
		Path:   "/delete-deposit",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_employee": {
		Method: "DELETE",
		Path:   "/delete-employee",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_estimate": {
		Method: "DELETE",
		Path:   "/delete-estimate",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_invoice": {
		Method: "DELETE",
		Path:   "/delete-invoice",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_journal_entry": {
		Method: "DELETE",
		Path:   "/delete-journal-entry",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_payment": {
		Method: "DELETE",
		Path:   "/delete-payment",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_payment_method": {
		Method: "DELETE",
		Path:   "/delete-payment-method",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_product": {
		Method: "DELETE",
		Path:   "/delete-product",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_purchase": {
		Method: "DELETE",
		Path:   "/delete-purchase",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_purchase_order": {
		Method: "DELETE",
		Path:   "/delete-purchase-order",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_record": {
		Method: "DELETE",
		Path:   "/delete-record",
		Body:   []string{"object_name", "id", "sync_token"},
	},
	"quickbooks.delete_refund_receipt": {
		Method: "DELETE",
		Path:   "/delete-refund-receipt",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_sales_receipt": {
		Method: "DELETE",
		Path:   "/delete-sales-receipt",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_time_activity": {
		Method: "DELETE",
		Path:   "/delete-time-activity",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_transfer": {
		Method: "DELETE",
		Path:   "/delete-transfer",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_vendor": {
		Method: "DELETE",
		Path:   "/delete-vendor",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.delete_vendor_credit": {
		Method: "DELETE",
		Path:   "/delete-vendor-credit",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.get_account": {
		Method: "GET",
		Path:   "/get-account",
		Query:  []string{"id"},
	},
	"quickbooks.get_attachment": {
		Method: "GET",
		Path:   "/get-attachment",
		Query:  []string{"id"},
	},
	"quickbooks.get_attachment_download_url": {
		Method: "GET",
		Path:   "/get-attachment-download-url",
		Query:  []string{"id"},
	},
	"quickbooks.get_bill": {
		Method: "GET",
		Path:   "/get-bill",
		Query:  []string{"id"},
	},
	"quickbooks.get_bill_payment": {
		Method: "GET",
		Path:   "/get-bill-payment",
		Query:  []string{"id"},
	},
	"quickbooks.get_changes": {
		Method: "GET",
		Path:   "/get-changes",
		Query:  []string{"entities", "changed_since"},
	},
	"quickbooks.get_company_info": {
		Method: "GET",
		Path:   "/get-company-info",
	},
	"quickbooks.get_credit_memo": {
		Method: "GET",
		Path:   "/get-credit-memo",
		Query:  []string{"id"},
	},
	"quickbooks.get_credit_term": {
		Method: "GET",
		Path:   "/get-credit-term",
		Query:  []string{"id"},
	},
	"quickbooks.get_customer": {
		Method: "GET",
		Path:   "/get-customer",
		Query:  []string{"id"},
	},
	"quickbooks.get_department": {
		Method: "GET",
		Path:   "/get-department",
		Query:  []string{"id"},
	},
	"quickbooks.get_deposit": {
		Method: "GET",
		Path:   "/get-deposit",
		Query:  []string{"id"},
	},
	"quickbooks.get_employee": {
		Method: "GET",
		Path:   "/get-employee",
		Query:  []string{"id"},
	},
	"quickbooks.get_estimate": {
		Method: "GET",
		Path:   "/get-estimate",
		Query:  []string{"id"},
	},
	"quickbooks.get_exchange_rate": {
		Method: "GET",
		Path:   "/get-exchange-rate",
		Query:  []string{"currency_code"},
	},
	"quickbooks.get_invoice": {
		Method: "GET",
		Path:   "/get-invoice",
		Query:  []string{"id"},
	},
	"quickbooks.get_journal_code": {
		Method: "GET",
		Path:   "/get-journal-code",
		Query:  []string{"id"},
	},
	"quickbooks.get_journal_entry": {
		Method: "GET",
		Path:   "/get-journal-entry",
		Query:  []string{"id"},
	},
	"quickbooks.get_payment": {
		Method: "GET",
		Path:   "/get-payment",
		Query:  []string{"id"},
	},
	"quickbooks.get_payment_method": {
		Method: "GET",
		Path:   "/get-payment-method",
		Query:  []string{"id"},
	},
	"quickbooks.get_preferences": {
		Method: "GET",
		Path:   "/get-preferences",
	},
	"quickbooks.get_product": {
		Method: "GET",
		Path:   "/get-product",
		Query:  []string{"id"},
	},
	"quickbooks.get_purchase": {
		Method: "GET",
		Path:   "/get-purchase",
		Query:  []string{"id"},
	},
	"quickbooks.get_purchase_order": {
		Method: "GET",
		Path:   "/get-purchase-order",
		Query:  []string{"id"},
	},
	"quickbooks.get_record": {
		Method: "GET",
		Path:   "/get-record",
		Query:  []string{"object_name", "id"},
	},
	"quickbooks.get_refund_receipt": {
		Method: "GET",
		Path:   "/get-refund-receipt",
		Query:  []string{"id"},
	},
	"quickbooks.get_report": {
		Method: "GET",
		Path:   "/get-report",
		Query:  []string{"report_name"},
	},
	"quickbooks.get_sales_receipt": {
		Method: "GET",
		Path:   "/get-sales-receipt",
		Query:  []string{"id"},
	},
	"quickbooks.get_tax_agency": {
		Method: "GET",
		Path:   "/get-tax-agency",
		Query:  []string{"id"},
	},
	"quickbooks.get_tax_code": {
		Method: "GET",
		Path:   "/get-tax-code",
		Query:  []string{"id"},
	},
	"quickbooks.get_tax_rate": {
		Method: "GET",
		Path:   "/get-tax-rate",
		Query:  []string{"id"},
	},
	"quickbooks.get_time_activity": {
		Method: "GET",
		Path:   "/get-time-activity",
		Query:  []string{"id"},
	},
	"quickbooks.get_transfer": {
		Method: "GET",
		Path:   "/get-transfer",
		Query:  []string{"id"},
	},
	"quickbooks.get_vendor": {
		Method: "GET",
		Path:   "/get-vendor",
		Query:  []string{"id"},
	},
	"quickbooks.get_vendor_credit": {
		Method: "GET",
		Path:   "/get-vendor-credit",
		Query:  []string{"id"},
	},
	"quickbooks.list_accounts": {
		Method: "GET",
		Path:   "/list-accounts",
	},
	"quickbooks.list_attachments": {
		Method: "GET",
		Path:   "/list-attachments",
	},
	"quickbooks.list_bill_payments": {
		Method: "GET",
		Path:   "/list-bill-payments",
	},
	"quickbooks.list_bills": {
		Method: "GET",
		Path:   "/list-bills",
	},
	"quickbooks.list_budgets": {
		Method: "GET",
		Path:   "/list-budgets",
	},
	"quickbooks.list_classes": {
		Method: "GET",
		Path:   "/list-classes",
	},
	"quickbooks.list_credit_memos": {
		Method: "GET",
		Path:   "/list-credit-memos",
	},
	"quickbooks.list_credit_terms": {
		Method: "GET",
		Path:   "/list-credit-terms",
	},
	"quickbooks.list_currencies": {
		Method: "GET",
		Path:   "/list-currencies",
	},
	"quickbooks.list_customers": {
		Method: "GET",
		Path:   "/list-customers",
	},
	"quickbooks.list_departments": {
		Method: "GET",
		Path:   "/list-departments",
	},
	"quickbooks.list_deposits": {
		Method: "GET",
		Path:   "/list-deposits",
	},
	"quickbooks.list_employees": {
		Method: "GET",
		Path:   "/list-employees",
	},
	"quickbooks.list_estimates": {
		Method: "GET",
		Path:   "/list-estimates",
	},
	"quickbooks.list_invoices": {
		Method: "GET",
		Path:   "/list-invoices",
	},
	"quickbooks.list_journal_codes": {
		Method: "GET",
		Path:   "/list-journal-codes",
	},
	"quickbooks.list_journal_entries": {
		Method: "GET",
		Path:   "/list-journal-entries",
	},
	"quickbooks.list_payment_methods": {
		Method: "GET",
		Path:   "/list-payment-methods",
	},
	"quickbooks.list_payments": {
		Method: "GET",
		Path:   "/list-payments",
	},
	"quickbooks.list_products": {
		Method: "GET",
		Path:   "/list-products",
	},
	"quickbooks.list_purchase_orders": {
		Method: "GET",
		Path:   "/list-purchase-orders",
	},
	"quickbooks.list_purchases": {
		Method: "GET",
		Path:   "/list-purchases",
	},
	"quickbooks.list_records": {
		Method: "GET",
		Path:   "/list-records",
		Query:  []string{"object_name"},
	},
	"quickbooks.list_refund_receipts": {
		Method: "GET",
		Path:   "/list-refund-receipts",
	},
	"quickbooks.list_sales_receipts": {
		Method: "GET",
		Path:   "/list-sales-receipts",
	},
	"quickbooks.list_tax_agencies": {
		Method: "GET",
		Path:   "/list-tax-agencies",
	},
	"quickbooks.list_tax_codes": {
		Method: "GET",
		Path:   "/list-tax-codes",
	},
	"quickbooks.list_tax_rates": {
		Method: "GET",
		Path:   "/list-tax-rates",
	},
	"quickbooks.list_time_activities": {
		Method: "GET",
		Path:   "/list-time-activities",
	},
	"quickbooks.list_transfers": {
		Method: "GET",
		Path:   "/list-transfers",
	},
	"quickbooks.list_vendor_credits": {
		Method: "GET",
		Path:   "/list-vendor-credits",
	},
	"quickbooks.list_vendors": {
		Method: "GET",
		Path:   "/list-vendors",
	},
	"quickbooks.ping": {
		Method: "GET",
		Path:   "/ping",
	},
	"quickbooks.update_attachment": {
		Method: "PATCH",
		Path:   "/update-attachment",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_bill": {
		Method: "PATCH",
		Path:   "/update-bill",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_bill_payment": {
		Method: "PATCH",
		Path:   "/update-bill-payment",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_credit_memo": {
		Method: "PATCH",
		Path:   "/update-credit-memo",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_credit_term": {
		Method: "PATCH",
		Path:   "/update-credit-term",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_customer": {
		Method: "PATCH",
		Path:   "/update-customer",
		Body:   []string{"id", "sync_token", "sparse", "display_name", "given_name", "family_name", "company_name", "email", "phone", "notes", "billing_address", "shipping_address", "additional_fields"},
	},
	"quickbooks.update_department": {
		Method: "PATCH",
		Path:   "/update-department",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_deposit": {
		Method: "PATCH",
		Path:   "/update-deposit",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_employee": {
		Method: "PATCH",
		Path:   "/update-employee",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_estimate": {
		Method: "PATCH",
		Path:   "/update-estimate",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_invoice": {
		Method: "PATCH",
		Path:   "/update-invoice",
		Body:   []string{"id", "sync_token", "sparse", "customer_ref", "lines", "txn_date", "due_date", "doc_number", "private_note", "customer_memo", "bill_email", "currency_ref", "additional_fields"},
	},
	"quickbooks.update_journal_code": {
		Method: "PATCH",
		Path:   "/update-journal-code",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_journal_entry": {
		Method: "PATCH",
		Path:   "/update-journal-entry",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_payment": {
		Method: "PATCH",
		Path:   "/update-payment",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_product": {
		Method: "PATCH",
		Path:   "/update-product",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_purchase": {
		Method: "PATCH",
		Path:   "/update-purchase",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_purchase_order": {
		Method: "PATCH",
		Path:   "/update-purchase-order",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_record": {
		Method: "PATCH",
		Path:   "/update-record",
		Body:   []string{"object_name", "id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_refund_receipt": {
		Method: "PATCH",
		Path:   "/update-refund-receipt",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_sales_receipt": {
		Method: "PATCH",
		Path:   "/update-sales-receipt",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_time_activity": {
		Method: "PATCH",
		Path:   "/update-time-activity",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_transfer": {
		Method: "PATCH",
		Path:   "/update-transfer",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_vendor": {
		Method: "PATCH",
		Path:   "/update-vendor",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.update_vendor_credit": {
		Method: "PATCH",
		Path:   "/update-vendor-credit",
		Body:   []string{"id", "body", "sync_token", "sparse"},
	},
	"quickbooks.upload_attachment": {
		Method: "POST",
		Path:   "/upload-attachment",
		Body:   []string{"file_name", "content_type", "content_base64", "note", "entity_type", "entity_id", "include_on_send"},
	},
	"quickbooks.void_invoice": {
		Method: "POST",
		Path:   "/void-invoice",
		Body:   []string{"id", "sync_token"},
	},
	"quickbooks.void_payment": {
		Method: "POST",
		Path:   "/void-payment",
		Body:   []string{"id", "sync_token"},
	},
}

type QuickBooksExecutor struct {
	client        *http.Client
	productionURL string
	sandboxURL    string
	tokenURL      string
}

func NewQuickBooksExecutor() *QuickBooksExecutor {
	return &QuickBooksExecutor{
		client:        http.DefaultClient,
		productionURL: quickbooksProductionAPIBaseURL,
		sandboxURL:    quickbooksSandboxAPIBaseURL,
		tokenURL:      "https://oauth.platform.intuit.com/oauth2/v1/tokens/bearer",
	}
}

func (e *QuickBooksExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := quickbooksRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "QuickBooks Online")
	if err != nil {
		return nil, err
	}
	baseURL, err := quickbooksBaseURL(credential, e.productionURL, e.sandboxURL)
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://oauth.platform.intuit.com/oauth2/v1/tokens/bearer"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "QuickBooks Online", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "basic",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range quickbooksRequiredFields[req.ActionID] {
		if err := quickbooksRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := quickbooksRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := quickbooksPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := quickbooksPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := quickbooksBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "QuickBooks Online"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "QuickBooks Online"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "QuickBooks Online"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func quickbooksBuildBody(input map[string]any, route QuickBooksRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func quickbooksBaseURL(credential providers.OAuth2Credential, productionURL, sandboxURL string) (string, error) {
	environment := "production"
	if raw, ok := credential.Extra["environment"]; ok && raw != nil {
		value, ok := raw.(string)
		if !ok {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The QuickBooks Online Connection environment must be production or sandbox.")
		}
		if trimmed := strings.ToLower(strings.TrimSpace(value)); trimmed != "" {
			environment = trimmed
		}
	}
	switch environment {
	case "production":
		return productionURL, nil
	case "sandbox":
		return sandboxURL, nil
	default:
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The QuickBooks Online Connection environment must be production or sandbox.")
	}
}

func quickbooksRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func quickbooksPathValue(input map[string]any, name string) (string, error) {
	if err := quickbooksRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
