package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const redfoxAPIBaseURL = "https://redfox.hk"

type redfoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRedfoxExecutor() *redfoxExecutor {
	return &redfoxExecutor{client: http.DefaultClient, baseURL: redfoxAPIBaseURL}
}

type redfoxRoute struct {
	path               string
	method             string
	credentialQuery    bool
	directResponse     bool
	successCodes       []int
	taskRole           string
	parseImageUrls     bool
	validateImageRoles bool
}

var redfoxRoutes = map[string]redfoxRoute{
	"redfox.get_account_balance":                 {path: "/story/web/points/api-key/balance", method: "GET", credentialQuery: true},
	"redfox.get_autohome_article":                {path: "/story/api/autohome/articleDetail"},
	"redfox.get_autohome_video":                  {path: "/story/api/autohome/videoDetail"},
	"redfox.get_baidu_search":                    {path: "/story/api/deepSearch/bdResult", taskRole: "result"},
	"redfox.get_baijiahao_article":               {path: "/story/api/bjh/ability/opusHtml", directResponse: true},
	"redfox.get_baijiahao_user":                  {path: "/story/api/bjh/ability/accountDetail", directResponse: true},
	"redfox.get_baijiahao_video":                 {path: "/story/api/bjh/ability/videoDetail", directResponse: true},
	"redfox.get_bilibili_audio":                  {path: "/story/api/parseWork/audioExtract/bilibili"},
	"redfox.get_bilibili_transcription":          {path: "/story/api/parseWork/bilibiliSubtitle/result", taskRole: "result"},
	"redfox.get_bilibili_user":                   {path: "/story/api/bili/data/accountDetail"},
	"redfox.get_bilibili_video_download":         {path: "/story/api/parseWork/videoDownload/bilibili", directResponse: true},
	"redfox.get_bilibili_work":                   {path: "/story/api/bili/data/workDetail"},
	"redfox.get_deepseek_search":                 {path: "/story/api/deepSearch/dsResult", successCodes: []int{2000, 200}, taskRole: "result"},
	"redfox.get_dongchedi_user_works":            {path: "/story/api/dongchedi/accountWorks"},
	"redfox.get_dongchedi_work":                  {path: "/story/api/dongchedi/workDetail", successCodes: []int{2000, 200}},
	"redfox.get_doubao_search":                   {path: "/story/api/deepSearch/dbResult", taskRole: "result"},
	"redfox.get_douyin_transcription":            {path: "/story/api/parseWork/audioTextExtract/result/douyin", directResponse: true, taskRole: "result"},
	"redfox.get_douyin_user":                     {path: "/story/api/dyData/queryUser"},
	"redfox.get_douyin_video_download":           {path: "/story/api/parseWork/videoDownload/douyin", directResponse: true},
	"redfox.get_douyin_work":                     {path: "/story/api/dyData/queryWork"},
	"redfox.get_douyin_work_broad":               {path: "/story/api/dy/data/workDetail", directResponse: true},
	"redfox.get_gemini_banana_2_1_generation":    {path: "/story/api/parseWork/imageGen/geminiBanana21Result", taskRole: "result"},
	"redfox.get_gpt_image_2_5_generation":        {path: "/story/api/parseWork/imageGen/gptImage25Result", taskRole: "result"},
	"redfox.get_gpt_image_2_generation":          {path: "/story/api/parseWork/imageGen/gptImage2Result", taskRole: "result"},
	"redfox.get_instagram_post":                  {path: "/story/api/ins/postDetail"},
	"redfox.get_instagram_user":                  {path: "/story/api/ins/userInfo"},
	"redfox.get_instagram_video_download":        {path: "/story/api/parseWork/videoDownload/instagram", directResponse: true},
	"redfox.get_kimi_search":                     {path: "/story/api/kimi/result", directResponse: true, taskRole: "result"},
	"redfox.get_kuaishou_transcription":          {path: "/story/api/parseWork/audioTextExtract/result/kuaishou", directResponse: true, taskRole: "result"},
	"redfox.get_kuaishou_video_download":         {path: "/story/api/parseWork/videoDownload/kuaishou", directResponse: true},
	"redfox.get_kuaishou_work":                   {path: "/story/api/ksAllData/queryWorkDetail"},
	"redfox.get_qwen_search":                     {path: "/story/api/deepSearch/qwResult", taskRole: "result"},
	"redfox.get_seedance_video_generation":       {path: "/story/api/parseWork/videoGen/seedanceResult", taskRole: "result"},
	"redfox.get_seedream_lite_generation":        {path: "/story/api/parseWork/imageGen/arkResult", parseImageUrls: true, taskRole: "result"},
	"redfox.get_seedream_pro_generation":         {path: "/story/api/parseWork/imageGen/arkProResult", parseImageUrls: true, taskRole: "result"},
	"redfox.get_tiktok_video_download":           {path: "/story/api/parseWork/videoDownload/tiktok", directResponse: true},
	"redfox.get_tiktok_work":                     {path: "/story/api/tiktok/ability/awemeDetail", directResponse: true},
	"redfox.get_toutiao_work":                    {path: "/story/api/toutiao/workDetail"},
	"redfox.get_wechat_account":                  {path: "/story/api/gzhData/queryUser"},
	"redfox.get_wechat_account_broad":            {path: "/story/api/gzh/data/accountInfo"},
	"redfox.get_wechat_article":                  {path: "/story/api/gzhData/queryWork"},
	"redfox.get_wechat_article_broad":            {path: "/story/api/gzh/data/workDetail"},
	"redfox.get_wechat_article_by_url":           {path: "/story/api/gzh/ability/temp/article/content", successCodes: []int{2000, 200}},
	"redfox.get_wechat_channel_transcription":    {path: "/story/api/parseWork/sphSubtitle/result", directResponse: true, taskRole: "result"},
	"redfox.get_wechat_channel_video_download":   {path: "/story/api/parseWork/videoDownload/sph", directResponse: true},
	"redfox.get_wechat_channel_work":             {path: "/story/api/sphAllData/queryWorkDetail", directResponse: true},
	"redfox.get_wechat_channel_work_by_url":      {path: "/story/api/sph/ability/workLinkDetail", directResponse: true},
	"redfox.get_weibo_user":                      {path: "/story/api/weibo/ability/userDetail", directResponse: true},
	"redfox.get_weibo_work":                      {path: "/story/api/weibo/ability/opusDetail", directResponse: true},
	"redfox.get_x_post":                          {path: "/story/api/x/tweetDetail"},
	"redfox.get_x_user":                          {path: "/story/api/x/userInfo"},
	"redfox.get_x_video_download":                {path: "/story/api/parseWork/videoDownload/x", directResponse: true},
	"redfox.get_xiaohongshu_comments":            {path: "/story/api/xhs/commentResult", taskRole: "result"},
	"redfox.get_xiaohongshu_transcription":       {path: "/story/api/parseWork/audioTextExtract/result/xhs", directResponse: true, taskRole: "result"},
	"redfox.get_xiaohongshu_user":                {path: "/story/api/xhsUser/queryAccountDetail"},
	"redfox.get_xiaohongshu_video_download":      {path: "/story/api/parseWork/videoDownload/xhs", directResponse: true},
	"redfox.get_xiaohongshu_work":                {path: "/story/api/xhsUser/queryWorkDetail"},
	"redfox.get_yiche_article":                   {path: "/story/api/yiche/articleDetailV2"},
	"redfox.get_yiche_video":                     {path: "/story/api/yiche/videoDetail"},
	"redfox.get_youtube_subtitles":               {path: "/story/api/youtube/info"},
	"redfox.get_youtube_transcript":              {path: "/story/api/youtube/transcript"},
	"redfox.get_youtube_video":                   {path: "/story/api/youtube/videoDetail"},
	"redfox.get_youtube_video_download":          {path: "/story/api/parseWork/videoDownload/youtube", directResponse: true},
	"redfox.get_yuanbao_search":                  {path: "/story/api/deepSearch/ybResult", taskRole: "result"},
	"redfox.list_aggregated_hot_topics":          {path: "/story/api/hotKeyword/list", directResponse: true},
	"redfox.list_api_usage":                      {path: "/story/web/points/api-key/consume-flows", method: "GET", credentialQuery: true},
	"redfox.list_autohome_user_works":            {path: "/story/api/autohome/workList"},
	"redfox.list_bilibili_user_works":            {path: "/story/api/bili/data/accountWorkList"},
	"redfox.list_douyin_daily_rising_works":      {path: "/story/api/dy/search/getDailyRank", directResponse: true},
	"redfox.list_douyin_hot_users":               {path: "/story/api/dyData/query"},
	"redfox.list_douyin_hot_works":               {path: "/story/api/dy/search/likesRank", directResponse: true},
	"redfox.list_douyin_user_works":              {path: "/story/api/dyData/queryWorkList"},
	"redfox.list_douyin_user_works_broad":        {path: "/story/api/dy/data/listWorkByAccount", directResponse: true},
	"redfox.list_douyin_weekly_rising_works":     {path: "/story/api/dy/search/getWeeklyRank", directResponse: true},
	"redfox.list_instagram_post_comments":        {path: "/story/api/ins/postComment"},
	"redfox.list_kuaishou_user_works":            {path: "/story/api/ksAllData/queryWorkList"},
	"redfox.list_platform_hot_topics":            {path: "/story/api/hotSpot/getListByPlatform", method: "GET", credentialQuery: true},
	"redfox.list_tiktok_comment_replies":         {path: "/story/api/tiktok/ability/commentReply"},
	"redfox.list_tiktok_topic_works":             {path: "/story/api/tiktok/ability/topicAwemeList", directResponse: true},
	"redfox.list_tiktok_user_following":          {path: "/story/api/tiktok/ability/userFollowing"},
	"redfox.list_tiktok_user_liked_works":        {path: "/story/api/tiktok/ability/userFavoriteAwemeList", directResponse: true},
	"redfox.list_tiktok_user_works":              {path: "/story/api/tiktok/ability/userAwemeList", directResponse: true},
	"redfox.list_tiktok_work_comments":           {path: "/story/api/tiktok/ability/commentList", directResponse: true},
	"redfox.list_toutiao_user_works":             {path: "/story/api/toutiao/userWorkList"},
	"redfox.list_toutiao_work_comments":          {path: "/story/api/toutiao/workComment", directResponse: true},
	"redfox.list_wechat_account_articles":        {path: "/story/api/gzhData/queryWorkList"},
	"redfox.list_wechat_account_articles_broad":  {path: "/story/api/gzh/data/queryWorkList"},
	"redfox.list_wechat_account_rankings":        {path: "/story/api/cozeSkill/getGzhCozeSkillDataIndex", method: "GET", credentialQuery: true},
	"redfox.list_wechat_channel_user_works":      {path: "/story/api/sphAllData/queryWorkList", directResponse: true},
	"redfox.list_wechat_headline_growth":         {path: "/story/api/gzh/heima/rankList", directResponse: true},
	"redfox.list_wechat_high_read_articles":      {path: "/story/api/cozeSkill/getTenWReadingRank", directResponse: true},
	"redfox.list_wechat_original_viral_articles": {path: "/story/api/cozeSkill/getOriginalRank"},
	"redfox.list_wechat_reading_growth":          {path: "/story/api/cozeSkill/getGzhCozeSkillDataRaise", method: "GET", credentialQuery: true},
	"redfox.list_weibo_hot_searches":             {path: "/story/api/weibo/ability/hotSearch", directResponse: true},
	"redfox.list_x_hot_users":                    {path: "/story/api/x/hotAccount/rankList", directResponse: true},
	"redfox.list_x_post_comments":                {path: "/story/api/x/tweetComments", directResponse: true},
	"redfox.list_x_user_following":               {path: "/story/api/x/userFollowing"},
	"redfox.list_x_user_posts":                   {path: "/story/api/x/userTimeline"},
	"redfox.list_xiaohongshu_breakout_notes":     {path: "/story/api/cozeSkill/getLowPowderExplosiveArticle"},
	"redfox.list_xiaohongshu_daily_viral_notes":  {path: "/story/api/cozeSkill/getXhsCozeSkillDataOne", method: "GET", credentialQuery: true},
	"redfox.list_xiaohongshu_hot_users":          {path: "/story/api/xhsData/query"},
	"redfox.list_xiaohongshu_user_works":         {path: "/story/api/xhsUser/queryWorkList"},
	"redfox.list_xiaohongshu_weekly_viral_notes": {path: "/story/api/cozeSkill/getXhsCozeSkillDataSeven", method: "GET", credentialQuery: true},
	"redfox.list_yiche_user_works":               {path: "/story/api/yiche/workList"},
	"redfox.list_youtube_video_comments":         {path: "/story/api/youtube/videoComments"},
	"redfox.parse_video":                         {path: "/story/api/parseWork/parse"},
	"redfox.search_autohome_works":               {path: "/story/api/autohome/searchWork"},
	"redfox.search_baijiahao_users":              {path: "/story/api/bjh/ability/accountSearch", directResponse: true},
	"redfox.search_baijiahao_works":              {path: "/story/api/bjh/ability/searchWork", directResponse: true},
	"redfox.search_bilibili_users":               {path: "/story/api/bili/data/accountSearch"},
	"redfox.search_bilibili_works":               {path: "/story/api/bili/data/workSearch"},
	"redfox.search_dongchedi_users":              {path: "/story/api/dongchedi/searchUser"},
	"redfox.search_dongchedi_works":              {path: "/story/api/dongchedi/searchWork", successCodes: []int{2000, 200}},
	"redfox.search_douyin_ai_creations":          {path: "/story/api/parseWork/queryDyAiMsgs"},
	"redfox.search_douyin_users":                 {path: "/story/api/dyData/searchUser"},
	"redfox.search_douyin_users_broad":           {path: "/story/api/dy/data/searchAccount", directResponse: true},
	"redfox.search_douyin_works":                 {path: "/story/api/dyData/searchArticle"},
	"redfox.search_douyin_works_broad":           {path: "/story/api/dy/data/searchWork", directResponse: true},
	"redfox.search_hot_topics":                   {path: "/story/api/hotSpot/getListByPlatformWithKeyword", directResponse: true},
	"redfox.search_instagram":                    {path: "/story/api/ins/search"},
	"redfox.search_kuaishou_users":               {path: "/story/api/ksAllData/searchUser"},
	"redfox.search_kuaishou_works":               {path: "/story/api/ksAllData/searchWork"},
	"redfox.search_tiktok_topics":                {path: "/story/api/tiktok/ability/searchTopic", directResponse: true},
	"redfox.search_tiktok_users":                 {path: "/story/api/tiktok/ability/searchUser"},
	"redfox.search_tiktok_works":                 {path: "/story/api/tiktok/ability/searchVideo", directResponse: true},
	"redfox.search_toutiao_users":                {path: "/story/api/toutiao/searchAccount", directResponse: true},
	"redfox.search_toutiao_works":                {path: "/story/api/toutiao/searchWork"},
	"redfox.search_wechat_accounts":              {path: "/story/api/gzhData/searchUser"},
	"redfox.search_wechat_accounts_broad":        {path: "/story/api/gzh/data/searchUser"},
	"redfox.search_wechat_ai_creations":          {path: "/story/api/parseWork/queryAiMsgs"},
	"redfox.search_wechat_articles":              {path: "/story/api/gzhData/searchArticle"},
	"redfox.search_wechat_articles_broad":        {path: "/story/api/gzh/data/searchArticle"},
	"redfox.search_wechat_channel_users":         {path: "/story/api/sphAllData/searchUser", directResponse: true},
	"redfox.search_wechat_channel_works":         {path: "/story/api/sphAllData/searchWork", directResponse: true},
	"redfox.search_weibo_users":                  {path: "/story/api/weibo/ability/accountSearch", directResponse: true},
	"redfox.search_weibo_works":                  {path: "/story/api/weibo/ability/searchWork", directResponse: true},
	"redfox.search_x_posts":                      {path: "/story/api/x/search"},
	"redfox.search_xiaohongshu_ai_creations":     {path: "/story/api/parseWork/queryXhsAiMsgs"},
	"redfox.search_xiaohongshu_users":            {path: "/story/api/xhsUser/searchUser"},
	"redfox.search_xiaohongshu_viral_notes":      {path: "/story/api/xhs/search/search", directResponse: true},
	"redfox.search_xiaohongshu_works":            {path: "/story/api/xhsUser/searchArticle"},
	"redfox.search_yiche_users":                  {path: "/story/api/yiche/searchAccount"},
	"redfox.search_yiche_works":                  {path: "/story/api/yiche/searchWork"},
	"redfox.search_youtube_videos":               {path: "/story/api/youtube/searchVideo"},
	"redfox.search_zhihu_works":                  {path: "/story/api/zhihu/ability/searchWork", directResponse: true},
	"redfox.submit_baidu_search":                 {path: "/story/api/deepSearch/bdSubmit", taskRole: "submit"},
	"redfox.submit_bilibili_transcription":       {path: "/story/api/parseWork/bilibiliSubtitle/submit", taskRole: "submit"},
	"redfox.submit_deepseek_search":              {path: "/story/api/deepSearch/dsSubmit", taskRole: "submit"},
	"redfox.submit_doubao_search":                {path: "/story/api/deepSearch/dbSubmit", taskRole: "submit"},
	"redfox.submit_douyin_transcription":         {path: "/story/api/parseWork/audioTextExtract/submit/douyin", taskRole: "submit"},
	"redfox.submit_gemini_banana_2_1_generation": {path: "/story/api/parseWork/imageGen/geminiBanana21Submit", taskRole: "submit"},
	"redfox.submit_gpt_image_2_5_generation":     {path: "/story/api/parseWork/imageGen/gptImage25Submit", taskRole: "submit"},
	"redfox.submit_gpt_image_2_generation":       {path: "/story/api/parseWork/imageGen/gptImage2Submit", taskRole: "submit"},
	"redfox.submit_kimi_search":                  {path: "/story/api/kimi/submit", directResponse: true, taskRole: "submit"},
	"redfox.submit_kuaishou_transcription":       {path: "/story/api/parseWork/audioTextExtract/submit/kuaishou", taskRole: "submit"},
	"redfox.submit_qwen_search":                  {path: "/story/api/deepSearch/qwSubmit", taskRole: "submit"},
	"redfox.submit_seedance_video_generation":    {path: "/story/api/parseWork/videoGen/seedanceSubmit", validateImageRoles: true, taskRole: "submit"},
	"redfox.submit_seedream_lite_generation":     {path: "/story/api/parseWork/imageGen/arkSubmit", parseImageUrls: true, taskRole: "submit"},
	"redfox.submit_seedream_pro_generation":      {path: "/story/api/parseWork/imageGen/arkProSubmit", parseImageUrls: true, taskRole: "submit"},
	"redfox.submit_wechat_channel_transcription": {path: "/story/api/parseWork/sphSubtitle/submit", taskRole: "submit"},
	"redfox.submit_xiaohongshu_comments":         {path: "/story/api/xhs/commentSubmit", taskRole: "submit"},
	"redfox.submit_xiaohongshu_transcription":    {path: "/story/api/parseWork/audioTextExtract/submit/xhs", taskRole: "submit"},
	"redfox.submit_yuanbao_search":               {path: "/story/api/deepSearch/ybSubmit", taskRole: "submit"},
}

var redfoxDefaults = map[string]map[string]any{
	"redfox.get_autohome_article":                {"page": 0},
	"redfox.list_autohome_user_works":            {"page": 0},
	"redfox.list_instagram_post_comments":        {"sortBy": "recent"},
	"redfox.list_kuaishou_user_works":            {"page": 1, "size": 20},
	"redfox.list_tiktok_comment_replies":         {"cursor": 0},
	"redfox.list_tiktok_topic_works":             {"cursor": 0},
	"redfox.list_tiktok_user_following":          {"minTime": "0", "pageToken": ""},
	"redfox.list_tiktok_user_liked_works":        {"max_cursor": 0},
	"redfox.list_tiktok_work_comments":           {"cursor": 0},
	"redfox.list_x_hot_users":                    {"pageNum": 1},
	"redfox.search_dongchedi_users":              {"offset": 0},
	"redfox.search_kuaishou_users":               {"page": 1, "pageSize": 20},
	"redfox.search_kuaishou_works":               {"page": 1, "size": 20, "sort": "综合"},
	"redfox.search_tiktok_topics":                {"offset": 0},
	"redfox.search_tiktok_users":                 {"offset": "0", "count": "20"},
	"redfox.search_zhihu_works":                  {"offset": "0"},
	"redfox.submit_gemini_banana_2_1_generation": {"imageUrls": []any{}},
	"redfox.submit_gpt_image_2_5_generation":     {"resolution": "1K", "size": "1:1", "referenceImages": []any{}},
	"redfox.submit_gpt_image_2_generation":       {"n": 1, "referenceImages": []any{}},
	"redfox.submit_seedance_video_generation":    {"imageWithRoles": []any{}},
	"redfox.submit_seedream_lite_generation":     {"responseFormat": "url"},
	"redfox.submit_seedream_pro_generation":      {"responseFormat": "url"},
}

func (e *redfoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := redfoxRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "RedFoxHub")
	if err != nil {
		return nil, err
	}
	input := map[string]any{}
	for key, value := range redfoxDefaults[req.ActionID] {
		input[key] = value
	}
	for key, value := range req.Input {
		input[key] = value
	}
	if route.validateImageRoles {
		if err := redfoxValidateImageRoles(input); err != nil {
			return nil, err
		}
	}
	method := route.method
	if method == "" {
		method = http.MethodPost
	}
	call := providers.ProviderCall{
		Method:  method,
		Headers: map[string]string{"REDFOX_API_KEY": secret, "content-type": "application/json"},
	}
	if method == http.MethodGet {
		query := url.Values{}
		for key, value := range input {
			query.Set(key, providers.ProviderStringValue(value))
		}
		if route.credentialQuery {
			query.Set("apiKey", secret)
		}
		call.URL = e.baseURL + route.path
		if len(query) > 0 {
			call.URL += "?" + query.Encode()
		}
	} else {
		call.URL = e.baseURL + route.path
		if route.credentialQuery {
			call.URL += "?apiKey=" + providers.JSEncode(secret)
		}
		call.Body = input
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := redfoxErrorMessage(payload)
		return nil, providers.ProviderRedactError(redfoxError(status, message, status), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, _ := payload.(map[string]any)
	message := redfoxErrorMessage(payload)
	normalized := payload
	if route.directResponse && (record == nil || record["code"] == nil) {
		if payload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub returned an invalid response.")
		}
		normalized = map[string]any{"code": 2000.0, "msg": "成功", "data": payload}
	}
	wrapper, ok := normalized.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub returned an invalid response.")
	}
	code, ok := redfoxResponseCode(wrapper["code"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub response did not include code.")
	}
	successCodes := route.successCodes
	if len(successCodes) == 0 {
		successCodes = []int{2000}
	}
	success := false
	for _, allowed := range successCodes {
		if allowed == code {
			success = true
			break
		}
	}
	if !success {
		return nil, providers.ProviderRedactError(redfoxError(code, message, 0), secret)
	}
	data := wrapper["data"]
	if route.taskRole != "" {
		taskData, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub task data is invalid.")
		}
		if route.taskRole == "submit" && strings.TrimSpace(providers.ProviderStringValue(taskData["taskId"])) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub did not return a taskId.")
		}
		if route.taskRole == "result" && strings.TrimSpace(providers.ProviderStringValue(taskData["status"])) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub did not return a task status.")
		}
		if route.parseImageUrls {
			if text, isString := taskData["imageUrls"].(string); isString {
				var imageURLs any
				if err := json.Unmarshal([]byte(text), &imageURLs); err != nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub returned invalid imageUrls JSON.")
				}
				list, isList := imageURLs.([]any)
				if !isList {
					return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub returned invalid imageUrls.")
				}
				for _, item := range list {
					if _, isString := item.(string); !isString {
						return nil, contract.Errorf(contract.ErrProviderRequest, "RedFoxHub returned invalid imageUrls.")
					}
				}
				taskData["imageUrls"] = list
			}
		}
		data = taskData
	}
	msg, _ := wrapper["msg"].(string)
	if msg == "" {
		msg = message
	}

	return map[string]any{"code": code, "msg": msg, "data": data}, nil
}

func redfoxErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"msg", "message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func redfoxResponseCode(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), typed == float64(int(typed))
	case int:
		return typed, true
	case json.Number:
		parsed, err := strconv.Atoi(typed.String())
		return parsed, err == nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return 0, false
	}
}

func redfoxError(code int, message string, httpStatus int) error {
	if message == "" {
		message = "RedFoxHub returned code " + strconv.Itoa(code)
	}
	if code == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if code == http.StatusBadRequest || code == http.StatusNotFound || code == http.StatusUnprocessableEntity {
		return &contract.RuntimeError{Code: contract.ErrInvalidInput.Code, Status: http.StatusBadRequest, Message: message}
	}
	if httpStatus < http.StatusBadRequest {
		httpStatus = http.StatusBadGateway
	}

	return &contract.RuntimeError{Code: contract.ErrProviderRequest.Code, Status: httpStatus, Message: message}
}

func redfoxValidateImageRoles(input map[string]any) error {
	images, ok := input["imageWithRoles"].([]any)
	if !ok {
		return nil
	}
	limits := map[string]int{"first_frame": 1, "last_frame": 1, "reference_image": 9}
	for role, maximum := range limits {
		count := 0
		for _, item := range images {
			entry, ok := item.(map[string]any)
			if ok && entry["role"] == role {
				count++
			}
		}
		if count > maximum {
			return contract.Errorf(contract.ErrInvalidInput, "%s allows at most %d images.", role, maximum)
		}
	}

	return nil
}
