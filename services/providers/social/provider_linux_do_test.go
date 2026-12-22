package social

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const linuxDoTopicRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:discourse="http://www.discourse.org/" xmlns:content="http://purl.org/rss/1.0/modules/content/">
  <channel>
    <title>Latest topics</title>
    <link>https://linux.do/latest</link>
    <description>Latest topics on Linux DO</description>
    <item>
      <title>Hello Topic</title>
      <link>https://linux.do/t/hello-topic/123</link>
      <guid isPermaLink="false">https://linux.do/t/topic-123</guid>
      <dc:creator>alice</dc:creator>
      <category>Develop</category>
      <description><![CDATA[<p>First post &amp; more</p>]]></description>
      <content:encoded><![CDATA[<p>First post content</p>]]></content:encoded>
      <pubDate>Mon, 02 Jan 2024 03:04:05 +0000</pubDate>
      <discourse:topicPinned>Yes</discourse:topicPinned>
      <discourse:topicClosed>No</discourse:topicClosed>
    </item>
    <item>
      <title>Second Topic</title>
      <link>https://linux.do/t/second-topic/124</link>
      <guid>https://linux.do/t/topic-124</guid>
      <dc:creator>bob</dc:creator>
      <description><![CDATA[<p>Second</p>]]></description>
      <pubDate>not a date</pubDate>
      <discourse:topicArchived>true</discourse:topicArchived>
    </item>
    <item>
      <title>Third Topic</title>
      <link>https://linux.do/t/third-topic/125</link>
    </item>
  </channel>
</rss>`

const linuxDoPostRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <title>Latest posts</title>
    <link>https://linux.do/posts</link>
    <item>
      <title>Re: Hello Topic</title>
      <link>https://linux.do/t/hello-topic/123/2</link>
      <guid>https://linux.do/t/hello-topic/123/post-456-2</guid>
      <dc:creator>bob</dc:creator>
      <description><![CDATA[<p>reply</p>]]></description>
      <pubDate>Mon, 02 Jan 2024 03:04:05 +0000</pubDate>
    </item>
    <item>
      <title>Another post</title>
      <link>https://linux.do/t/other-topic/9#post_3</link>
      <guid>https://linux.do/t/other-topic/9/post-777</guid>
    </item>
  </channel>
</rss>`

const linuxDoBadgeRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:discourse="http://www.discourse.org/">
  <channel>
    <title>Badge grants</title>
    <item>
      <title>Bob Smith</title>
      <guid>https://linux.do/badges/7/grant?username=bob%20smith</guid>
      <discourse:grantedAt>2024-02-03</discourse:grantedAt>
      <discourse:grantedBy>admin</discourse:grantedBy>
    </item>
  </channel>
</rss>`

func TestLinuxDoExecutorParsesFeeds(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.EscapedPath(), r.URL.Query()
		path := lastPath
		switch {
		case path == "/posts.rss",
			strings.HasSuffix(path, "/posts.rss"),
			strings.HasSuffix(path, "/mentions.rss"),
			strings.HasSuffix(path, "/activity.rss"),
			strings.HasPrefix(path, "/t/"):
			_, _ = io.WriteString(w, linuxDoPostRSS)
		case strings.Contains(path, "/badges/"):
			_, _ = io.WriteString(w, linuxDoBadgeRSS)
		case path == "/latest.rss", path == "/top.rss", path == "/hot.rss",
			strings.HasPrefix(path, "/c/"), strings.HasPrefix(path, "/tag/"),
			strings.HasSuffix(path, "/activity/topics.rss"), strings.HasPrefix(path, "/tags/c/"):
			_, _ = io.WriteString(w, linuxDoTopicRSS)
		default:
			t.Errorf("unexpected path %s", path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewLinuxDoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: action, Input: input},
		)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		return result
	}

	topics := execute("linux_do.list_latest_topics", map[string]any{"limit": float64(2)})
	if lastPath != "/latest.rss" || topics["count"] != 2 {
		t.Fatalf("latest = %s %#v", lastPath, topics)
	}
	feed, _ := topics["feed"].(map[string]any)
	if feed["title"] != "Latest topics" || feed["link"] != "https://linux.do/latest" ||
		feed["description"] != "Latest topics on Linux DO" {
		t.Fatalf("feed = %#v", feed)
	}
	list, _ := topics["topics"].([]any)
	first, _ := list[0].(map[string]any)
	if first["id"] != 123 || first["title"] != "Hello Topic" || first["url"] != "https://linux.do/t/hello-topic/123" ||
		first["author"] != "alice" || first["category"] != "Develop" || first["excerpt"] != "First post content" ||
		first["descriptionHtml"] != "<p>First post content</p>" || first["pubDate"] != "2024-01-02T03:04:05Z" ||
		first["pinned"] != true || first["closed"] != false ||
		first["archived"] != nil {
		t.Fatalf("first topic = %#v", first)
	}
	if raw, _ := first["raw"].(map[string]any); raw["creator"] != "alice" ||
		raw["topicPinned"] != "Yes" {
		t.Fatalf("raw = %#v", first["raw"])
	}
	second, _ := list[1].(map[string]any)
	if second["id"] != 124 || second["archived"] != true || second["pubDate"] != nil ||
		second["excerpt"] != "Second" {
		t.Fatalf("second topic = %#v", second)
	}

	execute("linux_do.list_top_topics", map[string]any{"period": "weekly"})
	if lastPath != "/top.rss" || lastQuery.Get("period") != "weekly" {
		t.Fatalf("top = %s %v", lastPath, lastQuery)
	}
	execute("linux_do.list_hot_topics", nil)
	if lastPath != "/hot.rss" {
		t.Fatalf("hot = %s", lastPath)
	}
	execute("linux_do.list_category_topics", map[string]any{"slug": "develop", "id": float64(5)})
	if lastPath != "/c/develop/5.rss" {
		t.Fatalf("category = %s", lastPath)
	}
	execute("linux_do.list_tag_topics", map[string]any{"tag": "chatgpt"})
	if lastPath != "/tag/chatgpt.rss" {
		t.Fatalf("tag = %s", lastPath)
	}
	execute("linux_do.list_user_topics", map[string]any{"username": "some user"})
	if lastPath != "/u/some%20user/activity/topics.rss" {
		t.Fatalf("user topics = %s", lastPath)
	}
	execute(
		"linux_do.list_category_tag_topics",
		map[string]any{"categorySlug": "develop", "categoryId": float64(5), "tag": "chatgpt"},
	)
	if lastPath != "/tags/c/develop/5/chatgpt.rss" {
		t.Fatalf("category tag = %s", lastPath)
	}

	posts := execute("linux_do.list_latest_posts", map[string]any{"limit": float64(1)})
	if lastPath != "/posts.rss" || posts["count"] != 1 {
		t.Fatalf("posts = %s %#v", lastPath, posts)
	}
	postList, _ := posts["posts"].([]any)
	post, _ := postList[0].(map[string]any)
	if post["id"] != nil || post["topicId"] != 123 || post["postNumber"] != 2 || post["author"] != "bob" ||
		post["excerpt"] != "reply" || post["contentHtml"] != "<p>reply</p>" ||
		post["pubDate"] != "2024-01-02T03:04:05Z" {
		t.Fatalf("post = %#v", post)
	}

	allPosts := execute("linux_do.list_latest_posts", nil)
	postList, _ = allPosts["posts"].([]any)
	secondPost, _ := postList[1].(map[string]any)
	if secondPost["id"] != 777 || secondPost["topicId"] != 9 || secondPost["postNumber"] != 3 {
		t.Fatalf("second post = %#v", secondPost)
	}

	execute("linux_do.list_topic_posts", map[string]any{"topicId": float64(123)})
	if lastPath != "/t/topic/123.rss" {
		t.Fatalf("topic posts = %s", lastPath)
	}
	execute(
		"linux_do.list_topic_posts",
		map[string]any{"topicId": float64(123), "slug": "hello-topic"},
	)
	if lastPath != "/t/hello-topic/123.rss" {
		t.Fatalf("topic posts slug = %s", lastPath)
	}
	execute("linux_do.list_user_posts", map[string]any{"username": "alice"})
	if lastPath != "/u/alice/activity.rss" {
		t.Fatalf("user posts = %s", lastPath)
	}
	execute("linux_do.list_group_posts", map[string]any{"name": "mods"})
	if lastPath != "/g/mods/posts.rss" {
		t.Fatalf("group posts = %s", lastPath)
	}
	execute("linux_do.list_group_mentions", map[string]any{"name": "mods"})
	if lastPath != "/g/mods/mentions.rss" {
		t.Fatalf("group mentions = %s", lastPath)
	}

	badges := execute("linux_do.list_badge_grants", map[string]any{"id": float64(7)})
	if lastPath != "/badges/7.rss" || badges["count"] != 1 {
		t.Fatalf("badges = %s %#v", lastPath, badges)
	}
	grants, _ := badges["grants"].([]any)
	grant, _ := grants[0].(map[string]any)
	if grant["grantee"] != "Bob Smith" || grant["username"] != "bob smith" || grant["grantedAt"] != "2024-02-03" ||
		grant["grantedBy"] != "admin" ||
		grant["url"] != "https://linux.do/badges/7/grant?username=bob%20smith" {
		t.Fatalf("grant = %#v", grant)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linux_do.unknown"}); err != nil {
		providertest.AssertRuntimeCode(t, err, "action_not_found")
	}
}

func TestLinuxDoExecutorMapsErrors(t *testing.T) {
	t.Parallel()
	status, body := http.StatusOK, linuxDoTopicRSS
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewLinuxDoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	call := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: action, Input: input},
		)
		return err
	}

	providertest.AssertRuntimeCode(
		t,
		call("linux_do.list_category_topics", map[string]any{"id": float64(5)}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(
		t,
		call("linux_do.list_category_topics", map[string]any{"slug": "develop", "id": float64(0)}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(
		t,
		call("linux_do.list_latest_topics", map[string]any{"limit": float64(0)}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(
		t,
		call("linux_do.list_latest_topics", map[string]any{"limit": float64(101)}),
		"invalid_input",
	)

	status, body = http.StatusNotFound, "missing"
	err := call("linux_do.list_tag_topics", map[string]any{"tag": "chatgpt"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusNotFound {
		t.Fatalf("status = %v, want 404", err)
	}

	status, body = http.StatusTooManyRequests, "later"
	providertest.AssertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "rate_limited")

	status, body = http.StatusInternalServerError, "boom"
	providertest.AssertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")

	status, body = http.StatusForbidden, "blocked"
	err = call("linux_do.list_latest_topics", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("status = %v, want 502", err)
	}

	status, body = http.StatusOK, "Just a moment..."
	providertest.AssertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")

	status, body = http.StatusOK, "<html>not rss</html>"
	providertest.AssertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")

	status, body = http.StatusOK, "<?xml version=\"1.0\"?><rss><channel><item></channel></rss>"
	providertest.AssertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")
}
