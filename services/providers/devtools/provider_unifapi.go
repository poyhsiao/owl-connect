package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const unifapiAPIBaseURL = "https://api.unifapi.com"

type UnifapiRoute struct {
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

var unifapiRequiredFields = map[string][]string{
	"unifapi.aggregate_geo_mentions":                    []string{"target"},
	"unifapi.batch_get_tiktok_videos":                   []string{"ids"},
	"unifapi.browse_instagram_explore":                  nil,
	"unifapi.browse_instagram_recommended_reels":        nil,
	"unifapi.browse_reddit_feed_home":                   nil,
	"unifapi.browse_reddit_feed_news":                   nil,
	"unifapi.browse_reddit_feed_popular":                nil,
	"unifapi.browse_youtube_trending":                   nil,
	"unifapi.capture_screenshot":                        []string{"url"},
	"unifapi.check_x_friendship":                        nil,
	"unifapi.classify_seo_keyword_intent":               []string{"keywords"},
	"unifapi.collect_seo_keyword_autocomplete":          []string{"keyword"},
	"unifapi.collect_seo_serp":                          []string{"query"},
	"unifapi.compare_geo_mention_groups":                []string{"groups"},
	"unifapi.convert_instagram_media_id":                []string{"shortcode"},
	"unifapi.convert_instagram_shortcode_from_media":    []string{"media_id"},
	"unifapi.convert_instagram_user_id":                 []string{"username"},
	"unifapi.count_seo_bulk_backlinks":                  []string{"targets"},
	"unifapi.count_seo_bulk_new_lost_backlinks":         []string{"targets"},
	"unifapi.count_seo_bulk_new_lost_referring_domains": []string{"targets"},
	"unifapi.count_seo_bulk_referring_domains":          []string{"targets"},
	"unifapi.discover_seo_keyword_ideas":                []string{"keywords"},
	"unifapi.estimate_seo_bulk_traffic":                 []string{"targets"},
	"unifapi.estimate_seo_historical_bulk_traffic":      []string{"targets"},
	"unifapi.extract_instagram_shortcode":               []string{"url"},
	"unifapi.extract_links":                             []string{"url"},
	"unifapi.find_seo_backlink_competitors":             []string{"target"},
	"unifapi.find_seo_backlink_domain_intersection":     []string{"targets"},
	"unifapi.find_seo_backlink_page_intersection":       []string{"targets"},
	"unifapi.find_seo_domain_competitors":               []string{"target"},
	"unifapi.find_seo_domain_keyword_intersection":      []string{"target1", "target2"},
	"unifapi.find_seo_keyword_suggestions":              []string{"keyword"},
	"unifapi.find_seo_page_keyword_intersection":        []string{"pages"},
	"unifapi.find_seo_ranked_keywords":                  []string{"target"},
	"unifapi.find_seo_related_keywords":                 []string{"keyword"},
	"unifapi.find_seo_serp_competitors":                 []string{"keywords"},
	"unifapi.find_seo_site_keywords":                    []string{"target"},
	"unifapi.get_geo_keyword_search_volume":             []string{"keywords"},
	"unifapi.get_hacker_news_item":                      []string{"id"},
	"unifapi.get_hacker_news_max_item":                  nil,
	"unifapi.get_hacker_news_updates":                   nil,
	"unifapi.get_hacker_news_user":                      []string{"id"},
	"unifapi.get_hotel_info":                            []string{"hotel_identifier"},
	"unifapi.get_instagram_location":                    []string{"id"},
	"unifapi.get_instagram_post":                        []string{"shortcode"},
	"unifapi.get_instagram_user":                        []string{"username"},
	"unifapi.get_linkedin_ad":                           []string{"id"},
	"unifapi.get_linkedin_company":                      []string{"slug"},
	"unifapi.get_linkedin_company_job_count":            []string{"slug"},
	"unifapi.get_linkedin_company_member_insights":      []string{"slug"},
	"unifapi.get_linkedin_group":                        []string{"id"},
	"unifapi.get_linkedin_job":                          []string{"id"},
	"unifapi.get_linkedin_post":                         []string{"id"},
	"unifapi.get_linkedin_user":                         []string{"username"},
	"unifapi.get_linkedin_user_about":                   []string{"username"},
	"unifapi.get_linkedin_user_contact":                 []string{"username"},
	"unifapi.get_linkedin_user_follower_count":          []string{"username"},
	"unifapi.get_reddit_post":                           []string{"id"},
	"unifapi.get_reddit_subreddit":                      []string{"name"},
	"unifapi.get_reddit_user":                           []string{"username"},
	"unifapi.get_seo_backlink_history":                  []string{"target"},
	"unifapi.get_seo_backlink_summary":                  []string{"target"},
	"unifapi.get_seo_backlink_timeseries":               []string{"target"},
	"unifapi.get_seo_bulk_backlink_ranks":               []string{"targets"},
	"unifapi.get_seo_bulk_spam_scores":                  []string{"targets"},
	"unifapi.get_seo_domain_rank_overview":              []string{"target"},
	"unifapi.get_seo_historical_rank_overview":          []string{"target"},
	"unifapi.get_seo_historical_serps":                  []string{"keyword"},
	"unifapi.get_seo_keyword_history":                   []string{"keywords"},
	"unifapi.get_seo_keyword_overview":                  []string{"keywords"},
	"unifapi.get_seo_new_lost_backlinks_timeseries":     []string{"target"},
	"unifapi.get_threads_user":                          []string{"username"},
	"unifapi.get_tiktok_hashtag":                        []string{"id"},
	"unifapi.get_tiktok_music":                          []string{"id"},
	"unifapi.get_tiktok_recommended_feed":               nil,
	"unifapi.get_tiktok_user":                           []string{"id"},
	"unifapi.get_tiktok_video":                          []string{"id"},
	"unifapi.get_x_autocomplete":                        []string{"query"},
	"unifapi.get_x_community":                           []string{"id"},
	"unifapi.get_x_community_about":                     []string{"id"},
	"unifapi.get_x_trends_by_woeid":                     []string{"woeid"},
	"unifapi.get_x_tweet":                               []string{"id"},
	"unifapi.get_x_tweet_article":                       []string{"id"},
	"unifapi.get_x_tweets":                              []string{"ids"},
	"unifapi.get_x_user":                                []string{"id"},
	"unifapi.get_x_user_by_username":                    []string{"username"},
	"unifapi.get_x_users":                               []string{"ids"},
	"unifapi.get_x_users_by_usernames":                  []string{"usernames"},
	"unifapi.get_youtube_channel":                       []string{"channel_id"},
	"unifapi.get_youtube_playlist":                      []string{"playlist_id"},
	"unifapi.get_youtube_video":                         []string{"video_id"},
	"unifapi.get_youtube_video_transcript":              []string{"video_id"},
	"unifapi.list_geo_top_mentioned_domains":            []string{"target"},
	"unifapi.list_geo_top_mentioned_pages":              []string{"target"},
	"unifapi.list_hacker_news_story_ids":                []string{"feed"},
	"unifapi.list_hacker_news_story_items":              []string{"feed"},
	"unifapi.list_instagram_location_posts":             []string{"id"},
	"unifapi.list_instagram_nearby_locations":           []string{"id"},
	"unifapi.list_instagram_post_comment_replies":       []string{"shortcode", "commentId"},
	"unifapi.list_instagram_post_comments":              []string{"shortcode"},
	"unifapi.list_instagram_user_followers":             []string{"username"},
	"unifapi.list_instagram_user_following":             []string{"username"},
	"unifapi.list_instagram_user_former_usernames":      []string{"username"},
	"unifapi.list_instagram_user_highlights":            []string{"username"},
	"unifapi.list_instagram_user_posts":                 []string{"username"},
	"unifapi.list_instagram_user_reels":                 []string{"username"},
	"unifapi.list_instagram_user_stories":               []string{"username"},
	"unifapi.list_instagram_user_tagged_posts":          []string{"username"},
	"unifapi.list_linkedin_company_affiliated":          []string{"slug"},
	"unifapi.list_linkedin_company_jobs":                []string{"slug"},
	"unifapi.list_linkedin_company_people":              []string{"slug"},
	"unifapi.list_linkedin_company_posts":               []string{"slug"},
	"unifapi.list_linkedin_group_posts":                 []string{"id"},
	"unifapi.list_linkedin_post_comment_replies":        []string{"id", "comment_id"},
	"unifapi.list_linkedin_post_comments":               []string{"id"},
	"unifapi.list_linkedin_post_reactions":              []string{"id"},
	"unifapi.list_linkedin_post_reposts":                []string{"id"},
	"unifapi.list_linkedin_user_certifications":         []string{"username"},
	"unifapi.list_linkedin_user_comments":               []string{"username"},
	"unifapi.list_linkedin_user_educations":             []string{"username"},
	"unifapi.list_linkedin_user_experience":             []string{"username"},
	"unifapi.list_linkedin_user_honors":                 []string{"username"},
	"unifapi.list_linkedin_user_images":                 []string{"username"},
	"unifapi.list_linkedin_user_interest_companies":     []string{"username"},
	"unifapi.list_linkedin_user_interest_groups":        []string{"username"},
	"unifapi.list_linkedin_user_posts":                  []string{"username"},
	"unifapi.list_linkedin_user_publications":           []string{"username"},
	"unifapi.list_linkedin_user_reactions":              []string{"username"},
	"unifapi.list_linkedin_user_recommendations":        []string{"username"},
	"unifapi.list_linkedin_user_skills":                 []string{"username"},
	"unifapi.list_linkedin_user_videos":                 []string{"username"},
	"unifapi.list_linkedin_user_volunteers":             []string{"username"},
	"unifapi.list_reddit_post_comments":                 []string{"id"},
	"unifapi.list_reddit_trending_searches":             nil,
	"unifapi.list_reddit_user_comments":                 []string{"username"},
	"unifapi.list_reddit_user_posts":                    []string{"username"},
	"unifapi.list_seo_backlink_anchors":                 []string{"target"},
	"unifapi.list_seo_backlink_domain_pages":            []string{"target"},
	"unifapi.list_seo_backlinks":                        []string{"target"},
	"unifapi.list_seo_referring_domains":                []string{"target"},
	"unifapi.list_seo_referring_networks":               []string{"target"},
	"unifapi.list_seo_relevant_pages":                   []string{"target"},
	"unifapi.list_seo_subdomains":                       []string{"target"},
	"unifapi.list_threads_user_posts":                   []string{"username"},
	"unifapi.list_threads_user_replies":                 []string{"username"},
	"unifapi.list_threads_user_reposts":                 []string{"username"},
	"unifapi.list_tiktok_hashtag_videos":                []string{"id"},
	"unifapi.list_tiktok_music_videos":                  []string{"id"},
	"unifapi.list_tiktok_user_followers":                []string{"id"},
	"unifapi.list_tiktok_user_following":                []string{"id"},
	"unifapi.list_tiktok_user_likes":                    []string{"id"},
	"unifapi.list_tiktok_user_videos":                   []string{"id"},
	"unifapi.list_tiktok_video_comment_replies":         []string{"id", "comment_id"},
	"unifapi.list_tiktok_video_comments":                []string{"id"},
	"unifapi.list_x_community_media":                    []string{"id"},
	"unifapi.list_x_community_members":                  []string{"id"},
	"unifapi.list_x_community_moderators":               []string{"id"},
	"unifapi.list_x_community_tweets":                   []string{"id"},
	"unifapi.list_x_list_followers":                     []string{"id"},
	"unifapi.list_x_list_members":                       []string{"id"},
	"unifapi.list_x_list_tweets":                        []string{"id"},
	"unifapi.list_x_tweet_liking_users":                 []string{"id"},
	"unifapi.list_x_tweet_quotes":                       []string{"id"},
	"unifapi.list_x_tweet_repost_users":                 []string{"id"},
	"unifapi.list_x_user_follower_ids":                  []string{"id"},
	"unifapi.list_x_user_followers":                     []string{"id"},
	"unifapi.list_x_user_following":                     []string{"id"},
	"unifapi.list_x_user_following_ids":                 []string{"id"},
	"unifapi.list_x_user_liked_tweets":                  []string{"id"},
	"unifapi.list_x_user_tweets":                        []string{"id"},
	"unifapi.list_x_user_verified_followers":            []string{"id"},
	"unifapi.list_youtube_channel_community_posts":      []string{"channel_id"},
	"unifapi.list_youtube_channel_playlists":            []string{"channel_id"},
	"unifapi.list_youtube_channel_shorts":               []string{"channel_id"},
	"unifapi.list_youtube_channel_videos":               []string{"channel_id"},
	"unifapi.list_youtube_hashtag_videos":               []string{"tag"},
	"unifapi.list_youtube_playlist_videos":              []string{"playlist_id"},
	"unifapi.list_youtube_related_videos":               []string{"video_id"},
	"unifapi.list_youtube_video_captions":               []string{"video_id"},
	"unifapi.list_youtube_video_comments":               []string{"video_id"},
	"unifapi.render_html":                               []string{"url"},
	"unifapi.render_markdown":                           []string{"url"},
	"unifapi.resolve_linkedin_industries":               []string{"keyword"},
	"unifapi.resolve_linkedin_locations":                []string{"keyword"},
	"unifapi.resolve_tiktok_user":                       []string{"username"},
	"unifapi.resolve_tiktok_video":                      []string{"url"},
	"unifapi.resolve_youtube_channel_id":                []string{"url"},
	"unifapi.score_seo_keyword_difficulty":              []string{"keywords"},
	"unifapi.search_events":                             []string{"query"},
	"unifapi.search_geo_ai_mode":                        []string{"query"},
	"unifapi.search_geo_mentions":                       []string{"target"},
	"unifapi.search_hotels":                             nil,
	"unifapi.search_instagram":                          []string{"q"},
	"unifapi.search_linkedin_ads":                       nil,
	"unifapi.search_linkedin_jobs":                      []string{"keyword"},
	"unifapi.search_linkedin_people":                    nil,
	"unifapi.search_linkedin_posts":                     []string{"keyword"},
	"unifapi.search_linkedin_schools":                   []string{"keyword"},
	"unifapi.search_local":                              []string{"query"},
	"unifapi.search_maps":                               []string{"query"},
	"unifapi.search_news":                               []string{"query"},
	"unifapi.search_threads_profiles":                   []string{"q"},
	"unifapi.search_threads_recent":                     []string{"q"},
	"unifapi.search_threads_top":                        []string{"q"},
	"unifapi.search_tiktok":                             []string{"q"},
	"unifapi.search_tiktok_hashtags":                    []string{"q"},
	"unifapi.search_tiktok_users":                       []string{"q"},
	"unifapi.search_tiktok_videos":                      []string{"q"},
	"unifapi.search_x_communities":                      []string{"query"},
	"unifapi.search_x_community_member":                 []string{"id", "query"},
	"unifapi.search_x_lists":                            []string{"query"},
	"unifapi.search_x_recent_tweets":                    []string{"query"},
	"unifapi.search_youtube_channel":                    []string{"channel_id", "q"},
	"unifapi.search_youtube_channels":                   []string{"q"},
	"unifapi.search_youtube_playlists":                  []string{"q"},
	"unifapi.search_youtube_videos":                     []string{"q"},
	"unifapi.summarize_seo_backlink_domain_pages":       []string{"target"},
	"unifapi.summarize_seo_bulk_pages":                  []string{"targets"},
	"unifapi.translate_x_tweet":                         []string{"id", "language"},
	"unifapi.translate_x_user_profile":                  []string{"id", "language"},
}

var unifapiRoutes = map[string]UnifapiRoute{
	"unifapi.aggregate_geo_mentions": {
		Method: "POST",
		Path:   "/geo/mentions/aggregated-metrics",
		Body:   []string{"target", "engine", "location", "language", "filters", "internal_list_limit"},
	},
	"unifapi.batch_get_tiktok_videos": {
		Method: "POST",
		Path:   "/tiktok/videos/batch",
		Body:   []string{"ids"},
	},
	"unifapi.browse_instagram_explore": {
		Method: "GET",
		Path:   "/instagram/explore",
		Query:  []string{"cursor"},
	},
	"unifapi.browse_instagram_recommended_reels": {
		Method: "GET",
		Path:   "/instagram/reels/recommended",
		Query:  []string{"cursor"},
	},
	"unifapi.browse_reddit_feed_home": {
		Method: "GET",
		Path:   "/reddit/feed/home",
		Query:  []string{"cursor"},
	},
	"unifapi.browse_reddit_feed_news": {
		Method: "GET",
		Path:   "/reddit/feed/news",
		Query:  []string{"cursor"},
	},
	"unifapi.browse_reddit_feed_popular": {
		Method: "GET",
		Path:   "/reddit/feed/popular",
		Query:  []string{"cursor"},
	},
	"unifapi.browse_youtube_trending": {
		Method: "GET",
		Path:   "/youtube/trending",
		Query:  []string{"country", "type", "language_code"},
	},
	"unifapi.capture_screenshot": {
		Method: "POST",
		Path:   "/browser/screenshot",
		Body:   []string{"url", "wait_until", "timeout_ms", "viewport", "full_page", "format", "quality", "selector", "omit_background"},
	},
	"unifapi.check_x_friendship": {
		Method: "GET",
		Path:   "/x/friendships/show",
		Query:  []string{"source_id", "target_id", "source_screen_name", "target_screen_name"},
	},
	"unifapi.classify_seo_keyword_intent": {
		Method: "POST",
		Path:   "/seo/keywords/intent",
		Body:   []string{"keywords", "language"},
	},
	"unifapi.collect_seo_keyword_autocomplete": {
		Method: "POST",
		Path:   "/seo/keywords/autocomplete",
		Body:   []string{"keyword", "location", "language", "cursor_pointer", "client"},
	},
	"unifapi.collect_seo_serp": {
		Method: "POST",
		Path:   "/seo/serp",
		Body:   []string{"query", "target", "location", "language", "device", "os", "page", "depth", "limit", "view", "include_ai_overview", "people_also_ask_depth", "include_pixel_rankings", "viewport", "google_domain", "google_search_params", "include_omitted_results", "remove_url_params", "expand_related_results", "stop_at_target", "target_match", "target_search_mode", "target_element_types"},
	},
	"unifapi.compare_geo_mention_groups": {
		Method: "POST",
		Path:   "/geo/mentions/cross-aggregated-metrics",
		Body:   []string{"groups", "engine", "location", "language", "filters", "internal_list_limit"},
	},
	"unifapi.convert_instagram_media_id": {
		Method: "GET",
		Path:   "/instagram/resolve/media-id",
		Query:  []string{"shortcode"},
	},
	"unifapi.convert_instagram_shortcode_from_media": {
		Method: "GET",
		Path:   "/instagram/resolve/shortcode-from-media",
		Query:  []string{"media_id"},
	},
	"unifapi.convert_instagram_user_id": {
		Method: "GET",
		Path:   "/instagram/resolve/user-id",
		Query:  []string{"username"},
	},
	"unifapi.count_seo_bulk_backlinks": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-backlinks",
		Body:   []string{"targets"},
	},
	"unifapi.count_seo_bulk_new_lost_backlinks": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-new-lost-backlinks",
		Body:   []string{"targets", "date_from"},
	},
	"unifapi.count_seo_bulk_new_lost_referring_domains": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-new-lost-referring-domains",
		Body:   []string{"targets", "date_from"},
	},
	"unifapi.count_seo_bulk_referring_domains": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-referring-domains",
		Body:   []string{"targets"},
	},
	"unifapi.discover_seo_keyword_ideas": {
		Method: "POST",
		Path:   "/seo/keywords/ideas",
		Body:   []string{"keywords", "location", "language", "limit", "offset", "offset_token", "closely_variants", "ignore_synonyms", "include_serp_info", "view"},
	},
	"unifapi.estimate_seo_bulk_traffic": {
		Method: "POST",
		Path:   "/seo/competitors/bulk-traffic",
		Body:   []string{"targets", "location", "language", "view"},
	},
	"unifapi.estimate_seo_historical_bulk_traffic": {
		Method: "POST",
		Path:   "/seo/competitors/historical-bulk-traffic",
		Body:   []string{"targets", "location", "language", "date_from", "date_to"},
	},
	"unifapi.extract_instagram_shortcode": {
		Method: "GET",
		Path:   "/instagram/resolve/shortcode",
		Query:  []string{"url"},
	},
	"unifapi.extract_links": {
		Method: "POST",
		Path:   "/browser/links",
		Body:   []string{"url", "wait_until", "timeout_ms", "visible_links_only", "exclude_external_links"},
	},
	"unifapi.find_seo_backlink_competitors": {
		Method: "POST",
		Path:   "/seo/backlinks/competitors",
		Body:   []string{"target", "main_domain", "exclude_large_domains", "exclude_internal_backlinks", "rank_scale", "filters", "order_by", "limit", "offset"},
	},
	"unifapi.find_seo_backlink_domain_intersection": {
		Method: "POST",
		Path:   "/seo/backlinks/domain-intersection",
		Body:   []string{"targets", "exclude_targets", "intersection_mode", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "backlinks_filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.find_seo_backlink_page_intersection": {
		Method: "POST",
		Path:   "/seo/backlinks/page-intersection",
		Body:   []string{"targets", "exclude_targets", "intersection_mode", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.find_seo_domain_competitors": {
		Method: "POST",
		Path:   "/seo/competitors/domain",
		Body:   []string{"target", "location", "language", "exclude_top_domains", "intersecting_domains", "limit", "offset", "view"},
	},
	"unifapi.find_seo_domain_keyword_intersection": {
		Method: "POST",
		Path:   "/seo/competitors/domain-intersection",
		Body:   []string{"target1", "target2", "location", "language", "intersections", "limit", "offset", "view"},
	},
	"unifapi.find_seo_keyword_suggestions": {
		Method: "POST",
		Path:   "/seo/keywords/suggestions",
		Body:   []string{"keyword", "location", "language", "limit", "offset", "offset_token", "exact_match", "ignore_synonyms", "include_serp_info", "include_seed_keyword", "view"},
	},
	"unifapi.find_seo_page_keyword_intersection": {
		Method: "POST",
		Path:   "/seo/competitors/page-intersection",
		Body:   []string{"pages", "exclude_pages", "location", "language", "intersection_mode", "limit", "offset", "view"},
	},
	"unifapi.find_seo_ranked_keywords": {
		Method: "POST",
		Path:   "/seo/competitors/ranked-keywords",
		Body:   []string{"target", "location", "language", "limit", "offset", "ignore_synonyms", "view"},
	},
	"unifapi.find_seo_related_keywords": {
		Method: "POST",
		Path:   "/seo/keywords/related",
		Body:   []string{"keyword", "location", "language", "depth", "limit", "offset", "ignore_synonyms", "include_serp_info", "include_seed_keyword", "view"},
	},
	"unifapi.find_seo_serp_competitors": {
		Method: "POST",
		Path:   "/seo/competitors/serp",
		Body:   []string{"keywords", "location", "language", "include_subdomains", "limit", "offset"},
	},
	"unifapi.find_seo_site_keywords": {
		Method: "POST",
		Path:   "/seo/keywords/for-site",
		Body:   []string{"target", "location", "language", "limit", "offset", "offset_token", "include_subdomains", "include_serp_info", "view"},
	},
	"unifapi.get_geo_keyword_search_volume": {
		Method: "POST",
		Path:   "/geo/keywords/search-volume",
		Body:   []string{"keywords", "location", "language"},
	},
	"unifapi.get_hacker_news_item": {
		Method:   "GET",
		Path:     "/hacker-news/items/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_hacker_news_max_item": {
		Method: "GET",
		Path:   "/hacker-news/max-item",
	},
	"unifapi.get_hacker_news_updates": {
		Method: "GET",
		Path:   "/hacker-news/updates",
	},
	"unifapi.get_hacker_news_user": {
		Method:   "GET",
		Path:     "/hacker-news/users/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_hotel_info": {
		Method: "POST",
		Path:   "/hotels/info",
		Body:   []string{"hotel_identifier", "location", "language", "check_in", "check_out", "currency", "adults", "children", "load_prices_by_dates", "prices_start_date", "prices_end_date", "prices_date_range"},
	},
	"unifapi.get_instagram_location": {
		Method:   "GET",
		Path:     "/instagram/locations/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_instagram_post": {
		Method:   "GET",
		Path:     "/instagram/posts/{shortcode}",
		PathKeys: []string{"shortcode"},
	},
	"unifapi.get_instagram_user": {
		Method:   "GET",
		Path:     "/instagram/users/{username}",
		PathKeys: []string{"username"},
	},
	"unifapi.get_linkedin_ad": {
		Method:   "GET",
		Path:     "/linkedin/ads/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_linkedin_company": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}",
		PathKeys: []string{"slug"},
	},
	"unifapi.get_linkedin_company_job_count": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}/job-count",
		PathKeys: []string{"slug"},
	},
	"unifapi.get_linkedin_company_member_insights": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}/member-insights",
		PathKeys: []string{"slug"},
	},
	"unifapi.get_linkedin_group": {
		Method:   "GET",
		Path:     "/linkedin/groups/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_linkedin_job": {
		Method:   "GET",
		Path:     "/linkedin/jobs/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"include_skills"},
	},
	"unifapi.get_linkedin_post": {
		Method:   "GET",
		Path:     "/linkedin/posts/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_linkedin_user": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}",
		PathKeys: []string{"username"},
	},
	"unifapi.get_linkedin_user_about": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/about",
		PathKeys: []string{"username"},
	},
	"unifapi.get_linkedin_user_contact": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/contact",
		PathKeys: []string{"username"},
	},
	"unifapi.get_linkedin_user_follower_count": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/follower-count",
		PathKeys: []string{"username"},
	},
	"unifapi.get_reddit_post": {
		Method:   "GET",
		Path:     "/reddit/posts/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_reddit_subreddit": {
		Method:   "GET",
		Path:     "/reddit/subreddits/{name}",
		PathKeys: []string{"name"},
	},
	"unifapi.get_reddit_user": {
		Method:   "GET",
		Path:     "/reddit/users/{username}",
		PathKeys: []string{"username"},
	},
	"unifapi.get_seo_backlink_history": {
		Method: "POST",
		Path:   "/seo/backlinks/history",
		Body:   []string{"target", "date_from", "date_to", "rank_scale", "view"},
	},
	"unifapi.get_seo_backlink_summary": {
		Method: "POST",
		Path:   "/seo/backlinks/summary",
		Body:   []string{"target", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "view"},
	},
	"unifapi.get_seo_backlink_timeseries": {
		Method: "POST",
		Path:   "/seo/backlinks/timeseries",
		Body:   []string{"target", "date_from", "date_to", "group_range", "include_subdomains", "rank_scale"},
	},
	"unifapi.get_seo_bulk_backlink_ranks": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-ranks",
		Body:   []string{"targets", "rank_scale"},
	},
	"unifapi.get_seo_bulk_spam_scores": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-spam-score",
		Body:   []string{"targets"},
	},
	"unifapi.get_seo_domain_rank_overview": {
		Method: "POST",
		Path:   "/seo/competitors/domain-rank-overview",
		Body:   []string{"target", "location", "language", "view"},
	},
	"unifapi.get_seo_historical_rank_overview": {
		Method: "POST",
		Path:   "/seo/competitors/historical-rank-overview",
		Body:   []string{"target", "location", "language", "date_from", "date_to", "view"},
	},
	"unifapi.get_seo_historical_serps": {
		Method: "POST",
		Path:   "/seo/competitors/historical-serps",
		Body:   []string{"keyword", "location", "language", "date_from", "date_to"},
	},
	"unifapi.get_seo_keyword_history": {
		Method: "POST",
		Path:   "/seo/keywords/history",
		Body:   []string{"keywords", "location", "language"},
	},
	"unifapi.get_seo_keyword_overview": {
		Method: "POST",
		Path:   "/seo/keywords/overview",
		Body:   []string{"keywords", "location", "language", "include_serp_info", "view"},
	},
	"unifapi.get_seo_new_lost_backlinks_timeseries": {
		Method: "POST",
		Path:   "/seo/backlinks/timeseries-new-lost",
		Body:   []string{"target", "date_from", "date_to", "group_range", "include_subdomains"},
	},
	"unifapi.get_threads_user": {
		Method:   "GET",
		Path:     "/threads/users/{username}",
		PathKeys: []string{"username"},
	},
	"unifapi.get_tiktok_hashtag": {
		Method:   "GET",
		Path:     "/tiktok/hashtags/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_tiktok_music": {
		Method:   "GET",
		Path:     "/tiktok/music/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_tiktok_recommended_feed": {
		Method: "POST",
		Path:   "/tiktok/feed/recommended",
		Body:   []string{"cookie", "region", "limit"},
	},
	"unifapi.get_tiktok_user": {
		Method:   "GET",
		Path:     "/tiktok/users/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_tiktok_video": {
		Method:   "GET",
		Path:     "/tiktok/videos/{id}",
		PathKeys: []string{"id"},
	},
	"unifapi.get_x_autocomplete": {
		Method: "GET",
		Path:   "/x/autocomplete",
		Query:  []string{"query"},
	},
	"unifapi.get_x_community": {
		Method:   "GET",
		Path:     "/x/communities/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"community.fields"},
	},
	"unifapi.get_x_community_about": {
		Method:   "GET",
		Path:     "/x/communities/{id}/about",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.get_x_trends_by_woeid": {
		Method:   "GET",
		Path:     "/x/trends/by/woeid/{woeid}",
		PathKeys: []string{"woeid"},
		Query:    []string{"max_trends", "trend.fields"},
	},
	"unifapi.get_x_tweet": {
		Method:   "GET",
		Path:     "/x/tweets/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields"},
	},
	"unifapi.get_x_tweet_article": {
		Method:   "GET",
		Path:     "/x/tweets/{id}/article",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields"},
	},
	"unifapi.get_x_tweets": {
		Method: "GET",
		Path:   "/x/tweets",
		Query:  []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "ids"},
	},
	"unifapi.get_x_user": {
		Method:   "GET",
		Path:     "/x/users/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields"},
	},
	"unifapi.get_x_user_by_username": {
		Method:   "GET",
		Path:     "/x/users/by/username/{username}",
		PathKeys: []string{"username"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields"},
	},
	"unifapi.get_x_users": {
		Method: "GET",
		Path:   "/x/users",
		Query:  []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "ids"},
	},
	"unifapi.get_x_users_by_usernames": {
		Method: "GET",
		Path:   "/x/users/by",
		Query:  []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "usernames"},
	},
	"unifapi.get_youtube_channel": {
		Method:   "GET",
		Path:     "/youtube/channels/{channel_id}",
		PathKeys: []string{"channel_id"},
	},
	"unifapi.get_youtube_playlist": {
		Method:   "GET",
		Path:     "/youtube/playlists/{playlist_id}",
		PathKeys: []string{"playlist_id"},
	},
	"unifapi.get_youtube_video": {
		Method:   "GET",
		Path:     "/youtube/videos/{video_id}",
		PathKeys: []string{"video_id"},
	},
	"unifapi.get_youtube_video_transcript": {
		Method:   "GET",
		Path:     "/youtube/videos/{video_id}/transcript",
		PathKeys: []string{"video_id"},
		Query:    []string{"lang"},
	},
	"unifapi.list_geo_top_mentioned_domains": {
		Method: "POST",
		Path:   "/geo/mentions/top-domains",
		Body:   []string{"target", "engine", "location", "language", "links_scope", "filters", "items_list_limit", "internal_list_limit"},
	},
	"unifapi.list_geo_top_mentioned_pages": {
		Method: "POST",
		Path:   "/geo/mentions/top-pages",
		Body:   []string{"target", "engine", "location", "language", "links_scope", "filters", "items_list_limit", "internal_list_limit"},
	},
	"unifapi.list_hacker_news_story_ids": {
		Method:   "GET",
		Path:     "/hacker-news/stories/{feed}",
		PathKeys: []string{"feed"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_hacker_news_story_items": {
		Method:   "GET",
		Path:     "/hacker-news/stories/{feed}/items",
		PathKeys: []string{"feed"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_instagram_location_posts": {
		Method:   "GET",
		Path:     "/instagram/locations/{id}/posts",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "tab"},
	},
	"unifapi.list_instagram_nearby_locations": {
		Method:   "GET",
		Path:     "/instagram/locations/{id}/nearby",
		PathKeys: []string{"id"},
	},
	"unifapi.list_instagram_post_comment_replies": {
		Method:   "GET",
		Path:     "/instagram/posts/{shortcode}/comments/{commentId}/replies",
		PathKeys: []string{"shortcode", "commentId"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_instagram_post_comments": {
		Method:   "GET",
		Path:     "/instagram/posts/{shortcode}/comments",
		PathKeys: []string{"shortcode"},
		Query:    []string{"cursor", "sort"},
	},
	"unifapi.list_instagram_user_followers": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/followers",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_instagram_user_following": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/following",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_instagram_user_former_usernames": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/former-usernames",
		PathKeys: []string{"username"},
	},
	"unifapi.list_instagram_user_highlights": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/highlights",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_instagram_user_posts": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/posts",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_instagram_user_reels": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/reels",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_instagram_user_stories": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/stories",
		PathKeys: []string{"username"},
	},
	"unifapi.list_instagram_user_tagged_posts": {
		Method:   "GET",
		Path:     "/instagram/users/{username}/tagged-posts",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_company_affiliated": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}/affiliated",
		PathKeys: []string{"slug"},
	},
	"unifapi.list_linkedin_company_jobs": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}/jobs",
		PathKeys: []string{"slug"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_company_people": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}/people",
		PathKeys: []string{"slug"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_company_posts": {
		Method:   "GET",
		Path:     "/linkedin/companies/{slug}/posts",
		PathKeys: []string{"slug"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_group_posts": {
		Method:   "GET",
		Path:     "/linkedin/groups/{id}/posts",
		PathKeys: []string{"id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_post_comment_replies": {
		Method:   "GET",
		Path:     "/linkedin/posts/{id}/comments/{comment_id}/replies",
		PathKeys: []string{"id", "comment_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_post_comments": {
		Method:   "GET",
		Path:     "/linkedin/posts/{id}/comments",
		PathKeys: []string{"id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_post_reactions": {
		Method:   "GET",
		Path:     "/linkedin/posts/{id}/reactions",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "type"},
	},
	"unifapi.list_linkedin_post_reposts": {
		Method:   "GET",
		Path:     "/linkedin/posts/{id}/reposts",
		PathKeys: []string{"id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_certifications": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/certifications",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_comments": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/comments",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_educations": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/educations",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_experience": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/experience",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_honors": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/honors",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_images": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/images",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_interest_companies": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/interests/companies",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_interest_groups": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/interests/groups",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_posts": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/posts",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_publications": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/publications",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_reactions": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/reactions",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_recommendations": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/recommendations",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_skills": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/skills",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_videos": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/videos",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_linkedin_user_volunteers": {
		Method:   "GET",
		Path:     "/linkedin/users/{username}/volunteers",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_reddit_post_comments": {
		Method:   "GET",
		Path:     "/reddit/posts/{id}/comments",
		PathKeys: []string{"id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_reddit_trending_searches": {
		Method: "GET",
		Path:   "/reddit/trending-searches",
	},
	"unifapi.list_reddit_user_comments": {
		Method:   "GET",
		Path:     "/reddit/users/{username}/comments",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_reddit_user_posts": {
		Method:   "GET",
		Path:     "/reddit/users/{username}/posts",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_seo_backlink_anchors": {
		Method: "POST",
		Path:   "/seo/backlinks/anchors",
		Body:   []string{"target", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "backlinks_filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.list_seo_backlink_domain_pages": {
		Method: "POST",
		Path:   "/seo/backlinks/domain-pages",
		Body:   []string{"target", "backlinks_status_type", "include_subdomains", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "backlinks_filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.list_seo_backlinks": {
		Method: "POST",
		Path:   "/seo/backlinks/list",
		Body:   []string{"target", "mode", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "rank_scale", "filters", "order_by", "limit", "offset", "search_after_token", "view"},
	},
	"unifapi.list_seo_referring_domains": {
		Method: "POST",
		Path:   "/seo/backlinks/referring-domains",
		Body:   []string{"target", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.list_seo_referring_networks": {
		Method: "POST",
		Path:   "/seo/backlinks/referring-networks",
		Body:   []string{"target", "network_address_type", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "backlinks_filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.list_seo_relevant_pages": {
		Method: "POST",
		Path:   "/seo/competitors/relevant-pages",
		Body:   []string{"target", "location", "language", "limit", "offset", "view"},
	},
	"unifapi.list_seo_subdomains": {
		Method: "POST",
		Path:   "/seo/competitors/subdomains",
		Body:   []string{"target", "location", "language", "limit", "offset", "view"},
	},
	"unifapi.list_threads_user_posts": {
		Method:   "GET",
		Path:     "/threads/users/{username}/posts",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_threads_user_replies": {
		Method:   "GET",
		Path:     "/threads/users/{username}/replies",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_threads_user_reposts": {
		Method:   "GET",
		Path:     "/threads/users/{username}/reposts",
		PathKeys: []string{"username"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_tiktok_hashtag_videos": {
		Method:   "GET",
		Path:     "/tiktok/hashtags/{id}/videos",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_music_videos": {
		Method:   "GET",
		Path:     "/tiktok/music/{id}/videos",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_user_followers": {
		Method:   "GET",
		Path:     "/tiktok/users/{id}/followers",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_user_following": {
		Method:   "GET",
		Path:     "/tiktok/users/{id}/following",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_user_likes": {
		Method:   "GET",
		Path:     "/tiktok/users/{id}/likes",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_user_videos": {
		Method:   "GET",
		Path:     "/tiktok/users/{id}/videos",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_video_comment_replies": {
		Method:   "GET",
		Path:     "/tiktok/videos/{id}/comments/{comment_id}/replies",
		PathKeys: []string{"id", "comment_id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_tiktok_video_comments": {
		Method:   "GET",
		Path:     "/tiktok/videos/{id}/comments",
		PathKeys: []string{"id"},
		Query:    []string{"cursor", "limit"},
	},
	"unifapi.list_x_community_media": {
		Method:   "GET",
		Path:     "/x/communities/{id}/media",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_community_members": {
		Method:   "GET",
		Path:     "/x/communities/{id}/members",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_community_moderators": {
		Method:   "GET",
		Path:     "/x/communities/{id}/moderators",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_community_tweets": {
		Method:   "GET",
		Path:     "/x/communities/{id}/tweets",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_list_followers": {
		Method:   "GET",
		Path:     "/x/lists/{id}/followers",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_list_members": {
		Method:   "GET",
		Path:     "/x/lists/{id}/members",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_list_tweets": {
		Method:   "GET",
		Path:     "/x/lists/{id}/tweets",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_tweet_liking_users": {
		Method:   "GET",
		Path:     "/x/tweets/{id}/liking_users",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_tweet_quotes": {
		Method:   "GET",
		Path:     "/x/tweets/{id}/quote_tweets",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_tweet_repost_users": {
		Method:   "GET",
		Path:     "/x/tweets/{id}/retweeted_by",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_user_follower_ids": {
		Method:   "GET",
		Path:     "/x/users/{id}/followers/ids",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_user_followers": {
		Method:   "GET",
		Path:     "/x/users/{id}/followers",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_user_following": {
		Method:   "GET",
		Path:     "/x/users/{id}/following",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_user_following_ids": {
		Method:   "GET",
		Path:     "/x/users/{id}/following/ids",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_user_liked_tweets": {
		Method:   "GET",
		Path:     "/x/users/{id}/liked_tweets",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_x_user_tweets": {
		Method:   "GET",
		Path:     "/x/users/{id}/tweets",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results", "exclude"},
	},
	"unifapi.list_x_user_verified_followers": {
		Method:   "GET",
		Path:     "/x/users/{id}/verified_followers",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results"},
	},
	"unifapi.list_youtube_channel_community_posts": {
		Method:   "GET",
		Path:     "/youtube/channels/{channel_id}/community",
		PathKeys: []string{"channel_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_channel_playlists": {
		Method:   "GET",
		Path:     "/youtube/channels/{channel_id}/playlists",
		PathKeys: []string{"channel_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_channel_shorts": {
		Method:   "GET",
		Path:     "/youtube/channels/{channel_id}/shorts",
		PathKeys: []string{"channel_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_channel_videos": {
		Method:   "GET",
		Path:     "/youtube/channels/{channel_id}/videos",
		PathKeys: []string{"channel_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_hashtag_videos": {
		Method:   "GET",
		Path:     "/youtube/hashtags/{tag}/videos",
		PathKeys: []string{"tag"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_playlist_videos": {
		Method:   "GET",
		Path:     "/youtube/playlists/{playlist_id}/videos",
		PathKeys: []string{"playlist_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_related_videos": {
		Method:   "GET",
		Path:     "/youtube/videos/{video_id}/related",
		PathKeys: []string{"video_id"},
		Query:    []string{"cursor"},
	},
	"unifapi.list_youtube_video_captions": {
		Method:   "GET",
		Path:     "/youtube/videos/{video_id}/captions",
		PathKeys: []string{"video_id"},
	},
	"unifapi.list_youtube_video_comments": {
		Method:   "GET",
		Path:     "/youtube/videos/{video_id}/comments",
		PathKeys: []string{"video_id"},
		Query:    []string{"cursor", "sort_by"},
	},
	"unifapi.render_html": {
		Method: "POST",
		Path:   "/browser/html",
		Body:   []string{"url", "wait_until", "timeout_ms"},
	},
	"unifapi.render_markdown": {
		Method: "POST",
		Path:   "/browser/markdown",
		Body:   []string{"url", "wait_until", "timeout_ms"},
	},
	"unifapi.resolve_linkedin_industries": {
		Method: "GET",
		Path:   "/linkedin/search/industries",
		Query:  []string{"keyword"},
	},
	"unifapi.resolve_linkedin_locations": {
		Method: "GET",
		Path:   "/linkedin/search/locations",
		Query:  []string{"keyword"},
	},
	"unifapi.resolve_tiktok_user": {
		Method: "GET",
		Path:   "/tiktok/users/resolve",
		Query:  []string{"username"},
	},
	"unifapi.resolve_tiktok_video": {
		Method: "GET",
		Path:   "/tiktok/videos/resolve",
		Query:  []string{"url"},
	},
	"unifapi.resolve_youtube_channel_id": {
		Method: "GET",
		Path:   "/youtube/resolve/channel-id",
		Query:  []string{"url"},
	},
	"unifapi.score_seo_keyword_difficulty": {
		Method: "POST",
		Path:   "/seo/keywords/difficulty",
		Body:   []string{"keywords", "location", "language"},
	},
	"unifapi.search_events": {
		Method: "POST",
		Path:   "/events/search",
		Body:   []string{"query", "location", "language", "limit", "view", "os", "date_range"},
	},
	"unifapi.search_geo_ai_mode": {
		Method: "POST",
		Path:   "/geo/serp",
		Body:   []string{"query", "target", "location", "language", "device", "include_pixel_rankings", "view"},
	},
	"unifapi.search_geo_mentions": {
		Method: "POST",
		Path:   "/geo/mentions/search",
		Body:   []string{"target", "engine", "location", "language", "filters", "order_by", "limit", "offset", "cursor", "view"},
	},
	"unifapi.search_hotels": {
		Method: "POST",
		Path:   "/hotels/search",
		Body:   []string{"query", "location", "language", "limit", "check_in", "check_out", "currency", "adults", "children", "stars", "min_rating", "sort_by", "min_price", "max_price", "free_cancellation", "is_vacation_rentals", "amenities"},
	},
	"unifapi.search_instagram": {
		Method: "GET",
		Path:   "/instagram/search",
		Query:  []string{"cursor", "q"},
	},
	"unifapi.search_linkedin_ads": {
		Method: "GET",
		Path:   "/linkedin/search/ads",
		Query:  []string{"cursor", "keyword", "advertiser_name", "country", "date"},
	},
	"unifapi.search_linkedin_jobs": {
		Method: "GET",
		Path:   "/linkedin/search/jobs",
		Query:  []string{"cursor", "keyword", "sort_by", "date_posted", "geocode", "company", "experience_level", "remote", "job_type", "easy_apply", "has_verifications", "under_10_applicants", "fair_chance_employer"},
	},
	"unifapi.search_linkedin_people": {
		Method: "GET",
		Path:   "/linkedin/search/people",
		Query:  []string{"cursor", "name", "first_name", "last_name", "title", "company", "school", "geocode_location", "current_company", "profile_language", "industry", "service_category"},
	},
	"unifapi.search_linkedin_posts": {
		Method: "GET",
		Path:   "/linkedin/search/posts",
		Query:  []string{"cursor", "keyword", "date_posted", "sort_by", "from_member", "from_company", "content_type"},
	},
	"unifapi.search_linkedin_schools": {
		Method: "GET",
		Path:   "/linkedin/search/schools",
		Query:  []string{"cursor", "keyword"},
	},
	"unifapi.search_local": {
		Method: "POST",
		Path:   "/local/search",
		Body:   []string{"query", "location", "language", "limit", "view", "device", "os", "min_rating", "time_filter"},
	},
	"unifapi.search_maps": {
		Method: "POST",
		Path:   "/maps/search",
		Body:   []string{"query", "location", "language", "limit", "view", "device", "os", "search_this_area", "search_places"},
	},
	"unifapi.search_news": {
		Method: "POST",
		Path:   "/news/search",
		Body:   []string{"query", "location", "language", "limit", "view", "os"},
	},
	"unifapi.search_threads_profiles": {
		Method: "GET",
		Path:   "/threads/search/profiles",
		Query:  []string{"q"},
	},
	"unifapi.search_threads_recent": {
		Method: "GET",
		Path:   "/threads/search/recent",
		Query:  []string{"cursor", "q"},
	},
	"unifapi.search_threads_top": {
		Method: "GET",
		Path:   "/threads/search/top",
		Query:  []string{"cursor", "q"},
	},
	"unifapi.search_tiktok": {
		Method: "GET",
		Path:   "/tiktok/search",
		Query:  []string{"cursor", "limit", "q"},
	},
	"unifapi.search_tiktok_hashtags": {
		Method: "GET",
		Path:   "/tiktok/search/hashtags",
		Query:  []string{"cursor", "limit", "q"},
	},
	"unifapi.search_tiktok_users": {
		Method: "GET",
		Path:   "/tiktok/search/users",
		Query:  []string{"cursor", "limit", "q"},
	},
	"unifapi.search_tiktok_videos": {
		Method: "GET",
		Path:   "/tiktok/search/videos",
		Query:  []string{"cursor", "limit", "q"},
	},
	"unifapi.search_x_communities": {
		Method: "GET",
		Path:   "/x/communities/search",
		Query:  []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results", "query", "community.fields"},
	},
	"unifapi.search_x_community_member": {
		Method:   "GET",
		Path:     "/x/communities/{id}/member_search",
		PathKeys: []string{"id"},
		Query:    []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results", "query"},
	},
	"unifapi.search_x_lists": {
		Method: "GET",
		Path:   "/x/lists/search",
		Query:  []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results", "query"},
	},
	"unifapi.search_x_recent_tweets": {
		Method: "GET",
		Path:   "/x/tweets/search/recent",
		Query:  []string{"expansions", "tweet.fields", "user.fields", "media.fields", "place.fields", "poll.fields", "pagination_token", "next_token", "max_results", "query"},
	},
	"unifapi.search_youtube_channel": {
		Method:   "GET",
		Path:     "/youtube/channels/{channel_id}/search",
		PathKeys: []string{"channel_id"},
		Query:    []string{"cursor", "q"},
	},
	"unifapi.search_youtube_channels": {
		Method: "GET",
		Path:   "/youtube/search/channels",
		Query:  []string{"cursor", "q"},
	},
	"unifapi.search_youtube_playlists": {
		Method: "GET",
		Path:   "/youtube/search/playlists",
		Query:  []string{"cursor", "q"},
	},
	"unifapi.search_youtube_videos": {
		Method: "GET",
		Path:   "/youtube/search",
		Query:  []string{"cursor", "q", "sort_by", "upload_date", "duration", "region", "language"},
	},
	"unifapi.summarize_seo_backlink_domain_pages": {
		Method: "POST",
		Path:   "/seo/backlinks/domain-pages-summary",
		Body:   []string{"target", "backlinks_status_type", "include_subdomains", "include_indirect_links", "exclude_internal_backlinks", "internal_list_limit", "rank_scale", "filters", "backlinks_filters", "order_by", "limit", "offset", "view"},
	},
	"unifapi.summarize_seo_bulk_pages": {
		Method: "POST",
		Path:   "/seo/backlinks/bulk-pages-summary",
		Body:   []string{"targets", "include_subdomains", "rank_scale", "view"},
	},
	"unifapi.translate_x_tweet": {
		Method:   "GET",
		Path:     "/x/tweets/{id}/translation",
		PathKeys: []string{"id"},
		Query:    []string{"language"},
	},
	"unifapi.translate_x_user_profile": {
		Method:   "GET",
		Path:     "/x/users/{id}/profile_translation",
		PathKeys: []string{"id"},
		Query:    []string{"language"},
	},
}

type UnifapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUnifapiExecutor() *UnifapiExecutor {
	return &UnifapiExecutor{client: http.DefaultClient, baseURL: unifapiAPIBaseURL}
}

func (e *UnifapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := unifapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "unifapi", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range unifapiRequiredFields[req.ActionID] {
		if err := unifapiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := unifapiRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := unifapiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := unifapiPathValue(input, key)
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

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	headers["unifapi-version"] = "2026-07-01"

	body, err := unifapiBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(unifapiStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "unifapi"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "unifapi"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func unifapiBuildBody(input map[string]any, route UnifapiRoute, secret string) (any, error) {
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

func unifapiRequireField(input map[string]any, name string) error {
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

func unifapiPathValue(input map[string]any, name string) (string, error) {
	if err := unifapiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func unifapiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
