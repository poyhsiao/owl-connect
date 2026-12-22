package marketing

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	dealNewsBaseURL = "https://www.dealnews.com"
	dealNewsAccept  = "application/rss+xml, application/xml;q=0.9, text/xml;q=0.8"
)

// dealNewsExecutor implements the DealNews RSS feed actions.
type dealNewsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDealNewsExecutor() *dealNewsExecutor {
	return &dealNewsExecutor{client: http.DefaultClient, baseURL: dealNewsBaseURL}
}

func (e *dealNewsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	switch req.ActionID {
	case "dealnews.list_latest_deals":
		path = "/?rss=1&sort=time"
	case "dealnews.list_popular_deals":
		path = "/?rss=1&sort=hotness"
	case "dealnews.list_editors_choice_deals":
		path = "/f1682/Staff-Pick/?rss=1"
	case "dealnews.list_blog_posts":
		path = "/rss/features/"
	case "dealnews.list_category_deals":
		categoryID, ok, err := providers.ProviderOptionalInt(req.Input, "categoryId")
		if err != nil {
			return nil, err
		}
		if !ok || categoryID < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "categoryId must be a positive integer.")
		}
		path = "/rss/c" + strconv.Itoa(categoryID) + "/"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	feedURL := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     feedURL,
		Headers: map[string]string{"accept": dealNewsAccept},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := "DealNews RSS request failed with status " + strconv.Itoa(status)
		if status == http.StatusTooManyRequests {
			message = "DealNews RSS rate limit exceeded"
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return parseDealNewsFeed(raw, feedURL)
}

// dealNewsXMLNode is one element of the RSS document with its attributes,
// child elements and text preserved in document order.
type dealNewsXMLNode struct {
	name     string
	attrs    []dealNewsXMLAttribute
	children []*dealNewsXMLNode
	text     strings.Builder
}

type dealNewsXMLAttribute struct {
	name  string
	value string
}

// parseDealNewsFeed converts the RSS document into the structured feed shape.
// Missing channel metadata and non-XML bodies are explicit provider errors.
func parseDealNewsFeed(raw []byte, feedURL string) (any, error) {
	root, err := parseDealNewsXML(raw)
	if err != nil {
		return nil, dealNewsMalformedFeed()
	}

	rootValue := map[string]any{root.name: dealNewsXMLValue(root)}
	rss, ok := rootValue["rss"].(map[string]any)
	if !ok {
		return nil, dealNewsMalformedFeed()
	}
	channel, ok := rss["channel"].(map[string]any)
	if !ok {
		return nil, dealNewsMalformedFeed()
	}

	feed := make(map[string]any, len(channel))
	for key, value := range channel {
		if key != "item" {
			feed[key] = value
		}
	}

	items := []any{}
	switch value := channel["item"].(type) {
	case nil:
	case []any:
		items = value
	case map[string]any:
		items = []any{value}
	default:
		return nil, dealNewsMalformedFeed()
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, dealNewsMalformedFeed()
		}
	}

	return map[string]any{
		"attribution": "DealNews",
		"feedUrl":     feedURL,
		"feed":        feed,
		"items":       items,
		"count":       len(items),
	}, nil
}

func dealNewsMalformedFeed() error {
	return contract.Errorf(contract.ErrProviderRequest, "DealNews returned malformed RSS.")
}

// parseDealNewsXML builds an element tree, reconstructing namespace prefixes
// (dealnews:price, media:content) that encoding/xml otherwise resolves away.
func parseDealNewsXML(raw []byte) (*dealNewsXMLNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	prefixByURI := map[string]string{}
	var root *dealNewsXMLNode
	var stack []*dealNewsXMLNode
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			element := &dealNewsXMLNode{name: dealNewsXMLName(value.Name, prefixByURI)}
			for _, attr := range value.Attr {
				if attr.Name.Space == "xmlns" {
					prefixByURI[attr.Value] = attr.Name.Local
					continue
				}
				if attr.Name.Space == "" && attr.Name.Local == "xmlns" {
					prefixByURI[attr.Value] = ""
					continue
				}
				element.attrs = append(element.attrs, dealNewsXMLAttribute{
					name:  dealNewsXMLName(attr.Name, prefixByURI),
					value: attr.Value,
				})
			}
			if len(stack) == 0 {
				root = element
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, element)
			}
			stack = append(stack, element)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(value)
			}
		}
	}
	if root == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DealNews returned an empty XML document.")
	}

	return root, nil
}

func dealNewsXMLName(name xml.Name, prefixByURI map[string]string) string {
	if name.Space == "" {
		return name.Local
	}
	if prefix, ok := prefixByURI[name.Space]; ok {
		if prefix == "" {
			return name.Local
		}

		return prefix + ":" + name.Local
	}
	if strings.Contains(name.Space, "://") {
		return name.Local
	}

	return name.Space + ":" + name.Local
}

// dealNewsXMLValue mirrors the RSS-to-JSON conversion: attributes become
// fields, text becomes "value" beside attributes or children, and repeated
// child tags become arrays.
func dealNewsXMLValue(element *dealNewsXMLNode) any {
	if len(element.attrs) == 0 && len(element.children) == 0 {
		return strings.TrimSpace(element.text.String())
	}

	out := make(map[string]any, len(element.attrs)+len(element.children)+1)
	for _, attr := range element.attrs {
		out[attr.name] = attr.value
	}
	if text := strings.TrimSpace(element.text.String()); text != "" {
		out["value"] = text
	}

	grouped := make(map[string][]any, len(element.children))
	var order []string
	for _, child := range element.children {
		if _, seen := grouped[child.name]; !seen {
			order = append(order, child.name)
		}
		grouped[child.name] = append(grouped[child.name], dealNewsXMLValue(child))
	}
	for _, name := range order {
		values := grouped[name]
		if len(values) == 1 {
			out[name] = values[0]
		} else {
			out[name] = values
		}
	}

	return out
}
