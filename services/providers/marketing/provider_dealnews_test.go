package marketing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestDealNewsExecutorParsesRSSAndMapsErrors(t *testing.T) {
	t.Parallel()
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dealnews="https://www.dealnews.com/rss" xmlns:media="http://search.yahoo.com/mrss/">
<channel>
<title>DealNews</title>
<link>https://www.dealnews.com/</link>
<description>Today's deals</description>
<language>en-us</language>
<copyright>Copyright DealNews</copyright>
<pubDate>Sun, 20 Dec 2026 00:00:00 GMT</pubDate>
<image><url>https://www.dealnews.com/logo.png</url><title>DealNews</title><link>https://www.dealnews.com/</link></image>
<item>
<title>Great deal</title>
<link>https://www.dealnews.com/deal/1?ref=abc</link>
<description><![CDATA[<p>Nice</p>]]></description>
<guid isPermaLink="false">deal-1</guid>
<pubDate>Sun, 20 Dec 2026 01:00:00 GMT</pubDate>
<dealnews:retailer>Amazon</dealnews:retailer>
<dealnews:expires>2026-12-31</dealnews:expires>
<dealnews:dealType>daily</dealnews:dealType>
<dealnews:category>Electronics</dealnews:category>
<dealnews:staffPick>yes</dealnews:staffPick>
<dealnews:price currency="USD">19.99</dealnews:price>
<media:content url="https://cdn.example.com/1.jpg" medium="image" width="100" height="200"/>
</item>
<item>
<title>Second deal</title>
<link>https://www.dealnews.com/deal/2</link>
</item>
</channel>
</rss>`

	status := http.StatusOK
	body := feed
	var paths []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		if accept := r.Header.Get("accept"); !strings.Contains(accept, "application/rss+xml") {
			t.Errorf("accept = %q", accept)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewDealNewsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	if err != nil {
		t.Fatalf("list latest: %v", err)
	}
	result := out.(map[string]any)
	if result["attribution"] != "DealNews" || result["count"] != 2 {
		t.Fatalf("result = %#v", result)
	}
	if result["feedUrl"] != server.URL+"/?rss=1&sort=time" {
		t.Fatalf("feedUrl = %v", result["feedUrl"])
	}
	feedOut := result["feed"].(map[string]any)
	if feedOut["title"] != "DealNews" || feedOut["language"] != "en-us" {
		t.Fatalf("feed = %#v", feedOut)
	}
	if _, leaked := feedOut["item"]; leaked {
		t.Fatalf("feed leaked item: %#v", feedOut)
	}
	if image := feedOut["image"].(map[string]any); image["url"] != "https://www.dealnews.com/logo.png" {
		t.Fatalf("image = %#v", image)
	}
	items := result["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %#v", items)
	}
	first := items[0].(map[string]any)
	if first["title"] != "Great deal" ||
		first["link"] != "https://www.dealnews.com/deal/1?ref=abc" {
		t.Fatalf("first = %#v", first)
	}
	if first["description"] != "<p>Nice</p>" {
		t.Fatalf("description = %#v", first["description"])
	}
	if price := first["dealnews:price"].(map[string]any); price["value"] != "19.99" ||
		price["currency"] != "USD" {
		t.Fatalf("price = %#v", price)
	}
	if media := first["media:content"].(map[string]any); media["url"] != "https://cdn.example.com/1.jpg" ||
		media["medium"] != "image" {
		t.Fatalf("media = %#v", media)
	}
	if guid := first["guid"].(map[string]any); guid["value"] != "deal-1" ||
		guid["isPermaLink"] != "false" {
		t.Fatalf("guid = %#v", guid)
	}
	if paths[0] != "/?rss=1&sort=time" {
		t.Fatalf("path = %s", paths[0])
	}

	for _, tt := range []struct{ action, want string }{
		{"dealnews.list_popular_deals", "/?rss=1&sort=hotness"},
		{"dealnews.list_editors_choice_deals", "/f1682/Staff-Pick/?rss=1"},
		{"dealnews.list_blog_posts", "/rss/features/"},
	} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tt.action}); err != nil {
			t.Fatalf("%s: %v", tt.action, err)
		}
		if last := paths[len(paths)-1]; last != tt.want {
			t.Fatalf("%s path = %s, want %s", tt.action, last, tt.want)
		}
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.list_category_deals", Input: map[string]any{"categoryId": float64(142)}}); err != nil {
		t.Fatalf("category: %v", err)
	}
	if last := paths[len(paths)-1]; last != "/rss/c142/" {
		t.Fatalf("category path = %s", last)
	}

	for _, input := range []map[string]any{nil, {"categoryId": float64(0)}, {"categoryId": "142"}, {"categoryId": 1.5}} {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: "dealnews.list_category_deals", Input: input},
		)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, "slow down"
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusInternalServerError, "boom"
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusUnauthorized, "denied"
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("401 error = %v, want a 502 provider_error", err)
	}

	for _, malformed := range []string{"", "this is not xml <", `<rss version="2.0"></rss>`, `<rss><channel><item>oops</item></channel></rss>`} {
		status, body = http.StatusOK, malformed
		_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}
