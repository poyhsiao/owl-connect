package catalog

import (
	"sort"
	"sync"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers"
	"app/services/providers/ai"
	"app/services/providers/comms"
	"app/services/providers/devtools"
	"app/services/providers/finance"
	"app/services/providers/geo"
	"app/services/providers/knowledge"
	"app/services/providers/marketing"
	"app/services/providers/productivity"
	"app/services/providers/security"
	"app/services/providers/social"
)

// Catalog is the set of migrated providers visible to callers.
type Catalog struct {
	providers map[string]*contract.Provider
}

// NewCatalog builds a catalog from providers; later duplicates win.
func NewCatalog(providers ...*contract.Provider) *Catalog {
	c := &Catalog{providers: make(map[string]*contract.Provider, len(providers))}
	for _, p := range providers {
		if p == nil || p.Service == "" {
			continue
		}
		c.providers[p.Service] = p
	}

	return c
}

// Provider returns the provider for a service, if migrated.
func (c *Catalog) Provider(service string) (*contract.Provider, bool) {
	p, ok := c.providers[service]

	return p, ok
}

// Action returns the definition and owning provider for an action id.
func (c *Catalog) Action(actionID string) (contract.ActionDefinition, *contract.Provider, bool) {
	for _, p := range c.providers {
		for _, a := range p.Actions {
			if a.ID == actionID {
				return a, p, true
			}
		}
	}

	return contract.ActionDefinition{}, nil, false
}

// Trigger returns the definition and owning provider for a trigger id.
func (c *Catalog) Trigger(triggerID string) (contract.TriggerDefinition, *contract.Provider, bool) {
	for _, p := range c.providers {
		for _, t := range p.Triggers {
			if t.ID == triggerID {
				return t, p, true
			}
		}
	}

	return contract.TriggerDefinition{}, nil, false
}

// Providers lists migrated providers sorted by service.
func (c *Catalog) Providers() []*contract.Provider {
	out := make([]*contract.Provider, 0, len(c.providers))
	for _, p := range c.providers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Service < out[j].Service })

	return out
}

// Actions lists migrated actions sorted by id.
func (c *Catalog) Actions() []contract.ActionDefinition {
	var out []contract.ActionDefinition
	for _, p := range c.providers {
		out = append(out, p.Actions...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	return out
}

// Triggers lists migrated triggers sorted by id.
func (c *Catalog) Triggers() []contract.TriggerDefinition {
	var out []contract.TriggerDefinition
	for _, p := range c.providers {
		out = append(out, p.Triggers...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	return out
}

var (
	defaultCatalogOnce sync.Once
	defaultCatalog     *Catalog
)

// DefaultCatalog lists only migrated providers: metadata comes from the
// embedded generated catalog and each ready provider attaches a Go executor.
// The catalog is immutable once built, so it is constructed once per process
// instead of re-reading and unmarshalling every embedded metadata asset on
// each HTTP request.
func DefaultCatalog() *Catalog {
	defaultCatalogOnce.Do(func() {
		defaultCatalog = NewDefaultCatalog(nil)
	})

	return defaultCatalog
}

// NewDefaultCatalog builds the default provider set. uploadTransit stores the
// artifacts and mail attachments those providers produce; the root New passes
// its configured Service so transit retention is applied everywhere, while
// callers that only need provider metadata may pass nil.
func NewDefaultCatalog(uploadTransit providers.TransitUploader) *Catalog {
	return NewCatalog(
		providers.ExampleProvider(),
		mail.MailProvider(mail.ProviderOptions{Protocol: mail.NewIMAPSMTPProtocol(), UploadTransit: mail.TransitUploader(uploadTransit)}),
		mustImportedProvider("17track", productivity.New17TrackExecutor()),
		mustImportedProvider("7_shifts", productivity.NewSevenShiftsExecutor()),
		mustImportedProvider("a_leads", marketing.NewALeadsExecutor()),
		mustImportedProvider("ablefy", marketing.NewAblefyExecutor()),
		mustImportedProvider("ably", devtools.NewAblyExecutor()),
		mustImportedProvider("ably_control", devtools.NewAblyControlExecutor()),
		mustImportedProvider("abstract", knowledge.NewAbstractExecutor()),
		mustImportedProvider("abuseipdb", security.NewAbuseipdbExecutor()),
		mustImportedProvider("abyssale", marketing.NewAbyssaleExecutor()),
		mustImportedProvider("accredible_certificates", productivity.NewAccredibleCertificatesExecutor()),
		mustImportedProvider("acculynx", productivity.NewAccuLynxExecutor()),
		mustImportedProvider("accuweather", geo.NewAccuweatherExecutor()),
		mustImportedProvider("active_trail", marketing.NewActiveTrailExecutor()),
		mustImportedProvider("activecampaign", marketing.NewActivecampaignExecutor()),
		mustImportedProvider("acuity_scheduling", productivity.NewAcuitySchedulingExecutor()),
		mustImportedProvider("adafruit_io", devtools.NewAdafruitIOExecutor()),
		mustImportedProvider("addressfinder", geo.NewAddressfinderExecutor()),
		mustImportedProvider("addresszen", geo.NewAddresszenExecutor()),
		mustImportedProvider("adobe_commerce", finance.NewAdobeCommerceExecutor()),
		mustImportedProvider("adyen", finance.NewAdyenExecutor()),
		mustImportedProvider("adyntel", marketing.NewAdyntelExecutor()),
		mustImportedProvider("aerisweather", geo.NewAerisweatherExecutor()),
		mustImportedProvider("aeroleads", marketing.NewAeroleadsExecutor()),
		mustImportedProvider("affinda", ai.NewAffindaExecutor()),
		mustImportedProvider("affinity", marketing.NewAffinityExecutor()),
		mustImportedProvider("aftership", productivity.NewAftershipExecutor()),
		mustImportedProviderWithProxy("agent_mail", comms.NewAgentMailExecutor(), comms.NewAgentMailProxy()),
		mustImportedProviderWithProxy("agentearth", devtools.NewAgentearthExecutor(), devtools.NewAgentearthProxy()),
		mustImportedProviderWithProxy("agentql", devtools.NewAgentqlExecutor(), devtools.NewAgentqlProxy()),
		mustImportedProviderWithProxy("agenty", devtools.NewAgentyExecutor(uploadTransit), devtools.NewAgentyProxy()),
		mustImportedProvider("agiled", productivity.NewAgiledExecutor()),
		mustImportedProvider("agility", productivity.NewAgilityExecutor()),
		mustImportedProviderWithProxy("agora", comms.NewAgoraExecutor(), comms.NewAgoraProxy()),
		mustImportedProvider("ahrefs", marketing.NewAhrefsExecutor()),
		mustImportedProviderWithProxy("aifinmarket", finance.NewAifinmarketExecutor(), finance.NewAifinmarketProxy()),
		mustImportedProvider("aimfox", marketing.NewAimfoxExecutor()),
		mustImportedProviderWithProxy("airbrake", devtools.NewAirbrakeExecutor(), devtools.NewAirbrakeProxy()),
		mustImportedProviderWithProxy("aircall", comms.NewAircallExecutor(), comms.NewAircallProxy()),
		mustImportedProvider("airfocus", productivity.NewAirfocusExecutor()),
		mustImportedProvider("airmeet", marketing.NewAirmeetExecutor()),
		mustImportedProviderWithProxy("aisa", ai.NewAisaExecutor(), ai.NewAisaProxy()),
		mustImportedProvider("aitable_ai", productivity.NewAitableExecutor()),
		mustImportedProvider("aivoov", ai.NewAivoovExecutor()),
		mustImportedProvider("akta", marketing.NewAktaExecutor()),
		mustImportedProviderWithProxy("alchemy", finance.NewAlchemyExecutor(), finance.NewAlchemyProxy()),
		mustImportedProvider("algo_docs", productivity.NewAlgoDocsExecutor()),
		mustImportedProviderWithProxy("algolia", devtools.NewAlgoliaExecutor(), devtools.NewAlgoliaProxy()),
		mustImportedProvider("allratestoday", finance.NewAllRatesTodayExecutor()),
		mustImportedProviderWithProxy("alpha_vantage", finance.NewAlphaVantageExecutor(), finance.NewAlphaVantageProxy()),
		mustImportedProvider("alt_text_ai", ai.NewAltTextAIExecutor()),
		mustImportedProvider("alt_text_generator_ai", ai.NewAltTextGeneratorAIExecutor()),
		mustImportedProviderWithProxy("altoviz", finance.NewAltovizExecutor(), finance.NewAltovizProxy()),
		mustImportedProvider("amap", geo.NewAmapExecutor()),
		mustImportedProvider("amara", productivity.NewAmaraExecutor()),
		mustImportedProvider("amazing_marvin", productivity.NewAmazingMarvinExecutor()),
		mustImportedProvider("ambee", geo.NewAmbeeExecutor()),
		mustImportedProvider("ambient_weather", geo.NewAmbientWeatherExecutor()),
		mustImportedProviderWithProxy("ambivo", marketing.NewAmbivoExecutor(), marketing.NewAmbivoProxy()),
		mustImportedProvider("amilia", productivity.NewAmiliaExecutor()),
		mustImportedProviderWithProxy("amplemarket", marketing.NewAmplemarketExecutor(), marketing.NewAmplemarketProxy()),
		mustImportedProviderWithProxy("amplitude", devtools.NewAmplitudeExecutor(), devtools.NewAmplitudeProxy()),
		mustImportedProviderWithProxy("anchor_browser", devtools.NewAnchorBrowserExecutor(), devtools.NewAnchorBrowserProxy()),
		mustImportedProviderWithProxy("anrok", finance.NewAnrokExecutor(), finance.NewAnrokProxy()),
		mustImportedProvider("anthropic", ai.NewAnthropicExecutor()),
		mustImportedProvider("anthropic_admin", ai.NewAnthropicAdminExecutor()),
		mustImportedProviderWithProxy("anyapi", devtools.NewAnyapiExecutor(), devtools.NewAnyapiProxy()),
		mustImportedProviderWithProxy("anydb", devtools.NewAnydbExecutor(), devtools.NewAnydbProxy()),
		mustImportedProviderWithProxy("anymail_finder", marketing.NewAnymailFinderExecutor(), marketing.NewAnymailFinderProxy()),
		mustImportedProvider("anysearch", devtools.NewAnysearchExecutor()),
		mustImportedProvider("api2pdf", productivity.NewAPI2PDFExecutor()),
		mustImportedProviderWithProxy("api_bible", knowledge.NewApiBibleExecutor(), knowledge.NewApiBibleProxy()),
		mustImportedProvider("api_ninjas", devtools.NewAPINinjasExecutor()),
		mustImportedProvider("api_route", ai.NewAPIRouteExecutor()),
		mustImportedProviderWithProxy("api_sports", knowledge.NewApiSportsExecutor(), knowledge.NewApiSportsProxy()),
		mustImportedProviderWithProxy("api_void", security.NewApiVoidExecutor(), security.NewApiVoidProxy()),
		mustImportedProvider("apiflash", devtools.NewApiflashExecutor()),
		mustImportedProviderWithProxy("apiframe", ai.NewApiframeExecutor(), ai.NewApiframeProxy()),
		mustImportedProvider("apify", devtools.NewApifyExecutor()),
		mustImportedProviderWithProxy("apipie_ai", ai.NewApipieAiExecutor(), ai.NewApipieAiProxy()),
		mustImportedProvider("apiverve", devtools.NewApiverveExecutor()),
		mustImportedProviderWithProxy("apollo", marketing.NewApolloExecutor(), marketing.NewApolloProxy()),
		mustImportedProvider("appcircle", devtools.NewAppcircleExecutor()),
		mustImportedProviderWithProxy("appcues", marketing.NewAppcuesExecutor(), marketing.NewAppcuesProxy()),
		mustImportedProvider("appdrag", devtools.NewAppdragExecutor()),
		mustImportedProviderWithProxy("appgrowing_mcp", marketing.NewAppgrowingMcpExecutor(), marketing.NewAppgrowingMcpProxy()),
		mustImportedProvider("appledb", devtools.NewAppledbExecutor()),
		mustImportedProviderWithProxy("appstle_subscriptions", productivity.NewAppstleSubscriptionsExecutor(), productivity.NewAppstleSubscriptionsProxy()),
		mustImportedProvider("appveyor", devtools.NewAppveyorExecutor()),
		mustImportedProviderWithProxy("arcgis_online", geo.NewArcgisOnlineExecutor(), geo.NewArcgisOnlineProxy()),
		mustImportedProvider("arcmira", ai.NewArcmiraExecutor()),
		mustImportedProvider("aroflo", productivity.NewArofloExecutor()),
		mustImportedProviderWithProxy("artificial_analysis", ai.NewArtificialAnalysisExecutor(), ai.NewArtificialAnalysisProxy()),
		mustImportedProvider("arxiv", knowledge.NewArxivExecutor()),
		mustImportedProvider("ashby", productivity.NewAshbyExecutor()),
		mustImportedProvider("asin_data_api", marketing.NewAsinDataAPIExecutor()),
		mustImportedProviderWithProxy("assemblyai", ai.NewAssemblyaiExecutor(), ai.NewAssemblyaiProxy()),
		mustImportedProvider("assured_platform", productivity.NewAssuredPlatformExecutor()),
		mustImportedProviderWithProxy("atlas_so", comms.NewAtlasSoExecutor(), comms.NewAtlasSoProxy()),
		mustImportedProviderWithProxy("attention", ai.NewAttentionExecutor(), ai.NewAttentionProxy()),
		mustImportedProvider("auth0_management", security.NewAuth0ManagementExecutor()),
		mustImportedProvider("autoblogger", marketing.NewAutobloggerExecutor()),
		mustImportedProvider("autobound", marketing.NewAutoboundExecutor()),
		mustImportedProviderWithProxy("autom", devtools.NewAutomExecutor(), devtools.NewAutomProxy()),
		mustImportedProvider("autotask", productivity.NewAutotaskExecutor()),
		mustImportedProviderWithProxy("aviationstack", geo.NewAviationstackExecutor(), geo.NewAviationstackProxy()),
		mustImportedProviderWithProxy("avochato", comms.NewAvochatoExecutor(), comms.NewAvochatoProxy()),
		mustImportedProviderWithProxy("avoma", comms.NewAvomaExecutor(), comms.NewAvomaProxy()),
		mustImportedProviderWithProxy("axiom", devtools.NewAxiomExecutor(), devtools.NewAxiomProxy()),
		mustImportedProvider("ayrshare", social.NewAyrshareExecutor()),
		mustImportedProviderWithProxy("baidu_maps", geo.NewBaiduMapsExecutor(), geo.NewBaiduMapsProxy()),
		mustImportedProviderWithProxy("bainiu", knowledge.NewBainiuExecutor(), knowledge.NewBainiuProxy()),
		mustImportedProviderWithProxy("baixiao", ai.NewBaixiaoExecutor(), ai.NewBaixiaoProxy()),
		mustImportedProvider("baizhi_mcp", devtools.NewBaizhiMCPExecutor()),
		mustImportedProviderWithProxy("balldontlie_worldcup", knowledge.NewBalldontlieWorldCupExecutor(), knowledge.NewBalldontlieWorldCupProxy()),
		mustImportedProviderWithProxy("bannerbear", marketing.NewBannerbearExecutor(), marketing.NewBannerbearProxy()),
		mustImportedProvider("baremetrics", finance.NewBaremetricsExecutor()),
		mustImportedProviderWithProxy("bark", comms.NewBarkExecutor(), comms.NewBarkProxy()),
		mustImportedProviderWithProxy("baselinker", productivity.NewBaselinkerExecutor(), productivity.NewBaselinkerProxy()),
		mustImportedProviderWithProxy("baserow", productivity.NewBaserowExecutor(), productivity.NewBaserowProxy()),
		mustImportedProviderWithProxy("basin", productivity.NewBasinExecutor(), productivity.NewBasinProxy()),
		mustImportedProvider("beaconchain", finance.NewBeaconchainExecutor()),
		mustImportedProviderWithProxy("beamer", comms.NewBeamerExecutor(), comms.NewBeamerProxy()),
		mustImportedProvider("beebole", productivity.NewBeeboleExecutor()),
		mustImportedProviderWithProxy("beehiiv", marketing.NewBeehiivExecutor(), marketing.NewBeehiivProxy()),
		mustImportedProviderWithProxy("beeminder", productivity.NewBeeminderExecutor(), productivity.NewBeeminderProxy()),
		mustImportedProviderWithProxy("benchmark_email", marketing.NewBenchmarkEmailExecutor(), marketing.NewBenchmarkEmailProxy()),
		mustImportedProviderWithProxy("benchmarkone", marketing.NewBenchmarkoneExecutor(), marketing.NewBenchmarkoneProxy()),
		mustImportedProvider("benzinga", finance.NewBenzingaExecutor()),
		mustImportedProvider("bestbuy", finance.NewBestbuyExecutor()),
		mustImportedProviderWithProxy("better_proposals", productivity.NewBetterProposalsExecutor(), productivity.NewBetterProposalsProxy()),
		mustImportedProviderWithProxy("better_stack", devtools.NewBetterStackExecutor(), devtools.NewBetterStackProxy()),
		mustImportedProviderWithProxy("bettercontact", marketing.NewBettercontactExecutor(), marketing.NewBettercontactProxy()),
		mustImportedProviderWithProxy("bidsketch", productivity.NewBidsketchExecutor(), productivity.NewBidsketchProxy()),
		mustImportedProvider("big_commerce", finance.NewBigCommerceExecutor()),
		mustImportedProviderWithProxy("big_data_cloud", geo.NewBigDataCloudExecutor(), geo.NewBigDataCloudProxy()),
		mustImportedProvider("bigmailer", marketing.NewBigmailerExecutor()),
		mustImportedProviderWithProxy("bigml", ai.NewBigmlExecutor(), ai.NewBigmlProxy()),
		mustImportedProvider("bigpicture_io", marketing.NewBigPictureIOExecutor()),
		mustImportedProvider("bing_webmaster", marketing.NewBingWebmasterExecutor()),
		mustImportedProvider("biorxiv_medrxiv", knowledge.NewBiorxivMedrxivExecutor()),
		mustImportedProviderWithProxy("bird", comms.NewBirdExecutor(), comms.NewBirdProxy()),
		mustImportedProvider("bitly", marketing.NewBitlyExecutor()),
		mustImportedProvider("bitquery", finance.NewBitqueryExecutor()),
		mustImportedProvider("bitrise", devtools.NewBitriseExecutor()),
		mustImportedProvider("bitwarden", security.NewBitwardenExecutor()),
		mustImportedProviderWithProxy("bland_ai", ai.NewBlandAIExecutor(), ai.NewBlandAIProxy()),
		mustImportedProviderWithProxy("blaze_meter_functional", devtools.NewBlazeMeterFunctionalExecutor(), devtools.NewBlazeMeterFunctionalProxy()),
		mustImportedProviderWithProxy("blaze_meter_performance", devtools.NewBlazeMeterPerformanceExecutor(), devtools.NewBlazeMeterPerformanceProxy()),
		mustImportedProviderWithProxy("blaze_meter_service_virtualization", devtools.NewBlazeMeterServiceVirtualizationExecutor(), devtools.NewBlazeMeterServiceVirtualizationProxy()),
		mustImportedProvider("blocknative", finance.NewBlocknativeExecutor()),
		mustImportedProviderWithProxy("bloomerang", productivity.NewBloomerangExecutor(), productivity.NewBloomerangProxy()),
		mustImportedProviderWithProxy("bluesky", social.NewBlueskyExecutor(), social.NewBlueskyProxy()),
		mustImportedProviderWithProxy("boldsign", productivity.NewBoldSignExecutor(), productivity.NewBoldSignProxy()),
		mustImportedProviderWithProxy("bolna", ai.NewBolnaExecutor(), ai.NewBolnaProxy()),
		mustImportedProviderWithProxy("boloforms", productivity.NewBoloFormsExecutor(), productivity.NewBoloFormsProxy()),
		mustImportedProvider("bookingmood", productivity.NewBookingmoodExecutor()),
		mustImportedProviderWithProxy("booqable", productivity.NewBooqableExecutor(), productivity.NewBooqableProxy()),
		mustImportedProviderWithProxy("bot_star", comms.NewBotStarExecutor(), comms.NewBotStarProxy()),
		mustImportedProviderWithProxy("botpress", ai.NewBotpressExecutor(), ai.NewBotpressProxy()),
		mustImportedProviderWithProxy("botsonic", ai.NewBotsonicExecutor(), ai.NewBotsonicProxy()),
		mustImportedProvider("bouncer", marketing.NewBouncerExecutor()),
		mustImportedProviderWithProxy("boxhero", productivity.NewBoxheroExecutor(), productivity.NewBoxheroProxy()),
		mustImportedProvider("brandfetch", marketing.NewBrandfetchExecutor()),
		mustImportedProvider("brave_search", devtools.NewBraveSearchExecutor()),
		mustImportedProvider("braze", marketing.NewBrazeExecutor()),
		mustImportedProviderWithProxy("breathe", productivity.NewBreatheExecutor(), productivity.NewBreatheProxy()),
		mustImportedProviderWithProxy("breeze", productivity.NewBreezeExecutor(), productivity.NewBreezeProxy()),
		mustImportedProviderWithProxy("breezy_hr", productivity.NewBreezyHRExecutor(), productivity.NewBreezyHRProxy()),
		mustImportedProvider("brevo", marketing.NewBrevoExecutor()),
		mustImportedProviderWithProxy("brex", finance.NewBrexExecutor(), finance.NewBrexProxy()),
		mustImportedProvider("bright_data", devtools.NewBrightDataExecutor()),
		mustImportedProvider("browse_ai", devtools.NewBrowseAIExecutor()),
		mustImportedProvider("browser_use", devtools.NewBrowserUseExecutor()),
		mustImportedProvider("browserbase", devtools.NewBrowserbaseExecutor()),
		mustImportedProvider("browserless", devtools.NewBrowserlessExecutor(uploadTransit)),
		mustImportedProvider("browserstack", devtools.NewBrowserstackExecutor()),
		mustImportedProvider("btcpay_server", finance.NewBtcpayServerExecutor()),
		mustImportedProvider("bug_herd", devtools.NewBugHerdExecutor()),
		mustImportedProvider("bugbug", devtools.NewBugbugExecutor()),
		mustImportedProvider("bugsnag", devtools.NewBugsnagExecutor()),
		mustImportedProvider("builder_io", marketing.NewBuilderIoExecutor()),
		mustImportedProviderWithProxy("buildium", productivity.NewBuildiumExecutor(), productivity.NewBuildiumProxy()),
		mustImportedProvider("buildkite", devtools.NewBuildkiteExecutor()),
		mustImportedProvider("builtwith", devtools.NewBuiltwithExecutor()),
		mustImportedProvider("bunnycdn", devtools.NewBunnycdnExecutor()),
		mustImportedProvider("businessmap", productivity.NewBusinessmapExecutor()),
		mustImportedProviderWithProxy("buttondown", marketing.NewButtondownExecutor(), marketing.NewButtondownProxy()),
		mustImportedProviderWithProxy("buzzsprout", knowledge.NewBuzzsproutExecutor(), knowledge.NewBuzzsproutProxy()),
		mustImportedProvider("byteforms", productivity.NewByteformsExecutor()),
		mustImportedProvider("calendarific", knowledge.NewCalendarificExecutor()),
		mustImportedProvider("callerapi", comms.NewCallerapiExecutor()),
		mustImportedProviderWithProxy("callingly", comms.NewCallinglyExecutor(), comms.NewCallinglyProxy()),
		mustImportedProviderWithProxy("callpage", comms.NewCallpageExecutor(), comms.NewCallpageProxy()),
		mustImportedProviderWithProxy("callrail", marketing.NewCallrailExecutor(), marketing.NewCallrailProxy()),
		mustImportedProviderWithProxy("campaign_cleaner", marketing.NewCampaignCleanerExecutor(uploadTransit), marketing.NewCampaignCleanerProxy()),
		mustImportedProvider("canny", productivity.NewCannyExecutor()),
		mustImportedProvider("capsule_crm", productivity.NewCapsuleCRMExecutor()),
		mustImportedProviderWithProxy("captainbi", knowledge.NewCaptainBiExecutor(), knowledge.NewCaptainBiProxy()),
		mustImportedProvider("carbone", devtools.NewCarboneExecutor()),
		mustImportedProviderWithProxy("cardly", marketing.NewCardlyExecutor(), marketing.NewCardlyProxy()),
		mustImportedProvider("cartes", devtools.NewCartesExecutor()),
		mustImportedProvider("castingwords", productivity.NewCastingWordsExecutor()),
		mustImportedProvider("cats", productivity.NewCatsExecutor()),
		mustImportedProvider("celigo", devtools.NewCeligoExecutor()),
		mustImportedProviderWithProxy("census_bureau", knowledge.NewCensusBureauExecutor(), knowledge.NewCensusBureauProxy()),
		mustImportedProvider("censys", security.NewCensysExecutor()),
		mustImportedProviderWithProxy("central_station_crm", productivity.NewCentralStationCRMExecutor(), productivity.NewCentralStationCRMProxy()),
		mustImportedProviderWithProxy("certifier", productivity.NewCertifierExecutor(), productivity.NewCertifierProxy()),
		mustImportedProviderWithProxy("certn", security.NewCertnExecutor(), security.NewCertnProxy()),
		mustImportedProviderWithProxy("chaport", comms.NewChaportExecutor(), comms.NewChaportProxy()),
		mustImportedProviderWithProxy("chargebee", finance.NewChargebeeExecutor(), finance.NewChargebeeProxy()),
		mustImportedProviderWithProxy("chargeblast", finance.NewChargeblastExecutor(), finance.NewChargeblastProxy()),
		mustImportedProviderWithProxy("chargify", finance.NewChargifyExecutor(), finance.NewChargifyProxy()),
		mustImportedProvider("chartmogul", finance.NewChartMogulExecutor()),
		mustImportedProviderWithProxy("chaserhq", finance.NewChaserhqExecutor(), finance.NewChaserhqProxy()),
		mustImportedProviderWithProxy("chat_api_for_whatsapp", comms.NewChatApiForWhatsappExecutor(), comms.NewChatApiForWhatsappProxy()),
		mustImportedProviderWithProxy("chatarmin", marketing.NewChatarminExecutor(), marketing.NewChatarminProxy()),
		mustImportedProviderWithProxy("chatbotkit", ai.NewChatbotkitExecutor(), ai.NewChatbotkitProxy()),
		mustImportedProviderWithProxy("chatpdf", ai.NewChatpdfExecutor(), ai.NewChatpdfProxy()),
		mustImportedProviderWithProxy("chatra", comms.NewChatraExecutor(), comms.NewChatraProxy()),
		mustImportedProviderWithProxy("chattermill", marketing.NewChattermillExecutor(), marketing.NewChattermillProxy()),
		mustImportedProviderWithProxy("chatwork", comms.NewChatworkExecutor(), comms.NewChatworkProxy()),
		mustImportedProvider("cheaperinference", ai.NewCheaperInferenceExecutor()),
		mustImportedProviderWithProxy("check", finance.NewCheckExecutor(), finance.NewCheckProxy()),
		mustImportedProviderWithProxy("checkly", devtools.NewChecklyExecutor(), devtools.NewChecklyProxy()),
		mustImportedProviderWithProxy("checkout_com", finance.NewCheckoutComExecutor(), finance.NewCheckoutComProxy()),
		mustImportedProvider("chengxin", ai.NewChengxinExecutor()),
		mustImportedProviderWithProxy("chorus", comms.NewChorusExecutor(), comms.NewChorusProxy()),
		mustImportedProviderWithProxy("chuhaijiang", marketing.NewChuhaijiangExecutor(), marketing.NewChuhaijiangProxy()),
		mustImportedProviderWithProxy("cin7_core", finance.NewCin7CoreExecutor(), finance.NewCin7CoreProxy()),
		mustImportedProvider("cincopa", productivity.NewCincopaExecutor()),
		mustImportedProviderWithProxy("circle", comms.NewCircleExecutor(), comms.NewCircleProxy()),
		mustImportedProviderWithProxy("circleci", devtools.NewCircleciExecutor(), devtools.NewCircleciProxy()),
		mustImportedProviderWithProxy("cisco_meraki", security.NewCiscoMerakiExecutor(), security.NewCiscoMerakiProxy()),
		mustImportedProvider("claid_ai", ai.NewClaidAIExecutor()),
		mustImportedProvider("clari_copilot", productivity.NewClariCopilotExecutor()),
		mustImportedProvider("classmarker", productivity.NewClassmarkerExecutor()),
		mustImportedProviderWithProxy("clay", marketing.NewClayExecutor(uploadTransit), marketing.NewClayProxy()),
		mustImportedProviderWithProxy("clearout", marketing.NewClearoutExecutor(), marketing.NewClearoutProxy()),
		mustImportedProviderWithProxy("clerk", security.NewClerkExecutor(), security.NewClerkProxy()),
		mustImportedProvider("clickhelp", productivity.NewClickhelpExecutor()),
		mustImportedProviderWithProxy("clickhouse", devtools.NewClickhouseExecutor(), devtools.NewClickhouseProxy()),
		mustImportedProviderWithProxy("clickmeeting", comms.NewClickMeetingExecutor(), comms.NewClickMeetingProxy()),
		mustImportedProviderWithProxy("clicksend", comms.NewClickSendExecutor(), comms.NewClickSendProxy()),
		mustImportedProvider("clinicalkey", knowledge.NewClinicalKeyExecutor()),
		mustImportedProvider("clinicaltrials_gov", knowledge.NewClinicalTrialsExecutor()),
		mustImportedProvider("clockify", productivity.NewClockifyExecutor()),
		mustImportedProviderWithProxy("cloro", ai.NewCloroExecutor(), ai.NewCloroProxy()),
		mustImportedProviderWithProxy("close", marketing.NewCloseExecutor(), marketing.NewCloseProxy()),
		mustImportedProvider("cloudconvert", productivity.NewCloudconvertExecutor()),
		mustImportedProviderWithProxy("cloudflare_docs", devtools.NewCloudflareDocsExecutor(), devtools.NewCloudflareDocsProxy()),
		mustImportedProviderWithProxy("cloudflare_email_routing", devtools.NewCloudflareEmailRoutingExecutor(), devtools.NewCloudflareEmailRoutingProxy()),
		mustImportedProviderWithProxy("cloudflare_worker", devtools.NewCloudflareWorkerExecutor(), devtools.NewCloudflareWorkerProxy()),
		mustImportedProvider("cloudinary", productivity.NewCloudinaryExecutor()),
		mustImportedProvider("cloudlayer", productivity.NewCloudlayerExecutor()),
		mustImportedProvider("cnb", devtools.NewCnbExecutor()),
		mustImportedProviderWithProxy("cochrane", knowledge.NewCochraneExecutor(), knowledge.NewCochraneProxy()),
		mustImportedProvider("cockroach_labs", devtools.NewCockroachLabsExecutor()),
		mustImportedProvider("coda", productivity.NewCodaExecutor()),
		mustImportedProvider("codacy", devtools.NewCodacyExecutor()),
		mustImportedProvider("codegen", devtools.NewCodegenExecutor()),
		mustImportedProvider("codemagic", devtools.NewCodemagicExecutor()),
		mustImportedProvider("coderabbit", devtools.NewCoderabbitExecutor()),
		mustImportedProvider("coderpad", productivity.NewCoderpadExecutor()),
		mustImportedProvider("cohere", ai.NewCohereExecutor()),
		mustImportedProvider("coingecko", finance.NewCoingeckoExecutor()),
		mustImportedProvider("coinmarketcal", finance.NewCoinmarketcalExecutor()),
		mustImportedProvider("coinmarketcap", finance.NewCoinmarketcapExecutor()),
		mustImportedProvider("coinranking", finance.NewCoinrankingExecutor()),
		mustImportedProvider("college_football_data", knowledge.NewCollegeFootballDataExecutor()),
		mustImportedProvider("collegiate", knowledge.NewCollegiateExecutor()),
		mustImportedProvider("commonninja", devtools.NewCommonninjaExecutor()),
		mustImportedProvider("commpeak", comms.NewCommpeakExecutor()),
		mustImportedProvider("companycam", productivity.NewCompanycamExecutor()),
		mustImportedProvider("companyenrich", marketing.NewCompanyenrichExecutor()),
		mustImportedProvider("concord", productivity.NewConcordExecutor()),
		mustImportedProvider("conductor", marketing.NewConductorExecutor()),
		mustImportedProvider("configcat", devtools.NewConfigcatExecutor()),
		mustImportedProvider("confluent", devtools.NewConfluentExecutor()),
		mustImportedProvider("consensus", ai.NewConsensusExecutor()),
		mustImportedProvider("contactout", marketing.NewContactoutExecutor()),
		mustImportedProvider("contentful", devtools.NewContentfulExecutor()),
		mustImportedProvider("contentful_graphql", devtools.NewContentfulGraphqlExecutor()),
		mustImportedProvider("contentstack_content_delivery", devtools.NewContentstackContentDeliveryExecutor()),
		mustImportedProvider("contentstack_content_management", devtools.NewContentstackContentManagementExecutor()),
		mustImportedProvider("context7", devtools.NewContext7Executor()),
		mustImportedProvider("contextdev", devtools.NewContextdevExecutor()),
		mustImportedProvider("control_d", security.NewControlDExecutor()),
		mustImportedProvider("convertapi", productivity.NewConvertapiExecutor()),
		mustImportedProvider("coolify", devtools.NewCoolifyExecutor()),
		mustImportedProvider("coresignal", marketing.NewCoresignalExecutor()),
		mustImportedProvider("countdown_api", knowledge.NewCountdownAPIExecutor()),
		mustImportedProvider("countly", devtools.NewCountlyExecutor()),
		mustImportedProvider("coupontools", marketing.NewCoupontoolsExecutor()),
		mustImportedProvider("courier", comms.NewCourierExecutor()),
		mustImportedProvider("craftmypdf", productivity.NewCraftmypdfExecutor()),
		mustImportedProvider("cratedb_cloud", devtools.NewCratedbCloudExecutor()),
		mustImportedProvider("credit_repair_cloud", finance.NewCreditRepairCloudExecutor()),
		mustImportedProvider("crisp", comms.NewCrispExecutor()),
		mustImportedProvider("cronfree", productivity.NewCronfreeExecutor()),
		mustImportedProvider("cronitor", devtools.NewCronitorExecutor()),
		mustImportedProvider("cronly", devtools.NewCronlyExecutor()),
		mustImportedProvider("cronlytic", devtools.NewCronlyticExecutor()),
		mustImportedProvider("crossref", knowledge.NewCrossrefExecutor()),
		mustImportedProvider("crtsh", security.NewCrtshExecutor()),
		mustImportedProvider("crunchbase", marketing.NewCrunchbaseExecutor()),
		mustImportedProvider("crustdata", marketing.NewCrustdataExecutor()),
		mustImportedProvider("crypto_apis", finance.NewCryptoApisExecutor()),
		mustImportedProvider("cubox", productivity.NewCuboxExecutor()),
		mustImportedProvider("cufinder", marketing.NewCufinderExecutor()),
		mustImportedProvider("currencyapi", finance.NewCurrencyapiExecutor()),
		mustImportedProvider("currencyscoop", finance.NewCurrencyscoopExecutor()),
		mustImportedProvider("currents_api", knowledge.NewCurrentsAPIExecutor()),
		mustImportedProvider("cursor", devtools.NewCursorExecutor()),
		mustImportedProviderWithProxy("customerio", marketing.NewCustomerioExecutor(), marketing.NewCustomerioProxy()),
		mustImportedProvider("customgpt", ai.NewCustomgptExecutor()),
		mustImportedProvider("cutt_ly", marketing.NewCuttlyExecutor()),
		mustImportedProvider("cyberimpact", marketing.NewCyberimpactExecutor()),
		mustImportedProvider("dachser", productivity.NewDachserExecutor()),
		mustImportedProvider("dadata_ru", geo.NewDadataRUExecutor()),
		mustImportedProvider("daffy", finance.NewDaffyExecutor()),
		mustImportedProvider("daily", comms.NewDailyExecutor()),
		mustImportedProvider("dailybot", productivity.NewDailybotExecutor()),
		mustImportedProvider("dandelion", ai.NewDandelionExecutor()),
		mustImportedProvider("dart", productivity.NewDartExecutor()),
		mustImportedProvider("data247", comms.NewData247Executor()),
		mustImportedProvider("databar_ai", marketing.NewDatabarAIExecutor()),
		mustImportedProvider("databox", productivity.NewDataboxExecutor()),
		mustImportedProvider("databricks", devtools.NewDatabricksExecutor()),
		mustImportedProvider("datacite", knowledge.NewDataCiteExecutor()),
		mustImportedProvider("dataforb2b", marketing.NewDataForB2BExecutor()),
		mustImportedProviderWithProxy("dataforseo", marketing.NewDataForSeoExecutor(), marketing.NewDataForSeoProxy()),
		mustImportedProvider("datagma", marketing.NewDatagmaExecutor()),
		mustImportedProvider("datalust", devtools.NewDatalustExecutor()),
		mustImportedProvider("datascope", devtools.NewDatascopeExecutor()),
		mustImportedProvider("daytona", devtools.NewDaytonaExecutor()),
		mustImportedProvider("dealmachine", marketing.NewDealmachineExecutor()),
		mustImportedProvider("dealnews", marketing.NewDealNewsExecutor()),
		mustImportedProvider("dealroom", knowledge.NewDealroomExecutor()),
		mustImportedProvider("deck_co", devtools.NewDeckCoExecutor()),
		mustImportedProvider("deepgram", ai.NewDeepgramExecutor()),
		mustImportedProvider("deepl", ai.NewDeepLExecutor()),
		mustImportedProvider("deepseek", ai.NewDeepseekExecutor()),
		mustImportedProvider("defillama", finance.NewDefillamaExecutor()),
		mustImportedProvider("delighted", marketing.NewDelightedExecutor()),
		mustImportedProvider("demio", marketing.NewDemioExecutor()),
		mustImportedProvider("demodesk", comms.NewDemodeskExecutor()),
		mustImportedProvider("descript", marketing.NewDescriptExecutor()),
		mustImportedProvider("desktime", productivity.NewDesktimeExecutor()),
		mustImportedProviderWithProxy("detect_language", ai.NewDetectLanguageExecutor(), ai.NewDetectLanguageProxy()),
		mustImportedProvider("detrack", productivity.NewDetrackExecutor()),
		mustImportedProviderWithProxy("deutschlandgpt", ai.NewDeutschlandgptExecutor(), ai.NewDeutschlandgptProxy()),
		mustImportedProviderWithProxy("devin", ai.NewDevinExecutor(), ai.NewDevinProxy()),
		mustImportedProviderWithProxy("devto", social.NewDevtoExecutor(), social.NewDevtoProxy()),
		mustImportedProviderWithProxy("dialmycalls", comms.NewDialmycallsExecutor(), comms.NewDialmycallsProxy()),
		mustImportedProviderWithProxy("dialpad_wfm", productivity.NewDialpadWfmExecutor(), productivity.NewDialpadWfmProxy()),
		mustImportedProvider("diffbot", ai.NewDiffbotExecutor()),
		mustImportedProvider("diffy", devtools.NewDiffyExecutor()),
		mustImportedProviderWithProxy("digistore24", finance.NewDigistore24Executor(), finance.NewDigistore24Proxy()),
		mustImportedProviderWithProxy("digital_ocean", devtools.NewDigitalOceanExecutor(), devtools.NewDigitalOceanProxy()),
		mustImportedProvider("dingtalk_bot", comms.NewDingtalkBotExecutor()),
		mustImportedProviderWithProxy("discolike", marketing.NewDiscolikeExecutor(), marketing.NewDiscolikeProxy()),
		mustImportedProviderWithProxy("discordbot", comms.NewDiscordbotExecutor(), comms.NewDiscordbotProxy()),
		mustImportedProvider("discourse", comms.NewDiscourseExecutor()),
		mustImportedProviderWithProxy("dixa", comms.NewDixaExecutor(), comms.NewDixaProxy()),
		mustImportedProviderWithProxy("dns_filter", security.NewDnsFilterExecutor(), security.NewDnsFilterProxy()),
		mustImportedProvider("docker_hub", devtools.NewDockerHubExecutor()),
		mustImportedProvider("docmosis", productivity.NewDocmosisExecutor()),
		mustImportedProviderWithProxy("docparser", productivity.NewDocparserExecutor(), productivity.NewDocparserProxy()),
		mustImportedProvider("docraptor", productivity.NewDocRaptorExecutor()),
		mustImportedProviderWithProxy("docsautomator", productivity.NewDocsautomatorExecutor(), productivity.NewDocsautomatorProxy()),
		mustImportedProvider("docsend_2_pdf", productivity.NewDocsend2PdfExecutor(uploadTransit)),
		mustImportedProvider("documenso", productivity.NewDocumensoExecutor()),
		mustImportedProvider("doubao_seedream", ai.NewDoubaoSeedreamExecutor()),
		mustImportedProvider("drimify", marketing.NewDrimifyExecutor()),
		mustImportedProvider("dropcontact", marketing.NewDropcontactExecutor()),
		mustImportedProvider("edenai", ai.NewEdenAIExecutor()),
		mustImportedProviderWithProxy("elasticsearch", devtools.NewElasticsearchExecutor(), devtools.NewElasticsearchProxy()),
		mustImportedProvider("encharge", marketing.NewEnchargeExecutor()),
		mustImportedProvider("europe_pmc", knowledge.NewEuropePMCExecutor()),
		mustImportedProvider("eodhd_apis", finance.NewEodhdApisExecutor()),
		mustImportedProvider("eraser", devtools.NewEraserExecutor()),
		mustImportedProvider("erpnext", productivity.NewErpnextExecutor()),
		mustImportedProvider("esignatures_io", productivity.NewEsignaturesIoExecutor()),
		mustImportedProvider("espocrm", productivity.NewEspocrmExecutor()),
		mustImportedProvider("evenium", productivity.NewEveniumExecutor()),
		mustImportedProvider("eventee", productivity.NewEventeeExecutor()),
		mustImportedProvider("eventzilla", productivity.NewEventzillaExecutor()),
		mustImportedProvider("everhour", productivity.NewEverhourExecutor()),
		mustImportedProvider("eversign", productivity.NewEversignExecutor()),
		mustImportedProvider("evervault", security.NewEvervaultExecutor()),
		mustImportedProvider("exa", ai.NewExaExecutor()),
		mustImportedProvider("exhibitday", productivity.NewExhibitdayExecutor()),
		mustImportedProvider("explorium", marketing.NewExploriumExecutor()),
		mustImportedProvider("expofp", productivity.NewExpofpExecutor()),
		mustImportedProvider("faktoora", finance.NewFaktooraExecutor()),
		mustImportedProvider("fal_ai", ai.NewFalAiExecutor()),
		mustImportedProvider("faraday", ai.NewFaradayExecutor()),
		mustImportedProvider("fast_note_sync", productivity.NewFastNoteSyncExecutor(uploadTransit)),
		mustImportedProvider("fastmoss_mcp", marketing.NewFastmossMcpExecutor()),
		mustImportedProvider("fairing", marketing.NewFairingExecutor()),
		mustImportedProvider("fathom", knowledge.NewFathomExecutor()),
		mustImportedProvider("favro", productivity.NewFavroExecutor()),
		mustImportedProvider("feathery", marketing.NewFeatheryExecutor()),
		mustImportedProvider("featurebase", productivity.NewFeaturebaseExecutor()),
		mustImportedProvider("feedier", marketing.NewFeedierExecutor()),
		mustImportedProvider("feishu_custom_bot", comms.NewFeishuCustomBotExecutor()),
		mustImportedProvider("fellow", productivity.NewFellowExecutor()),
		mustImportedProvider("felt", devtools.NewFeltExecutor()),
		mustImportedProvider("fengshui", knowledge.NewFengshuiExecutor()),
		mustImportedProvider("fern", finance.NewFernExecutor()),
		mustImportedProvider("ffhub", devtools.NewFfhubExecutor()),
		mustImportedProvider("fiber_ai", ai.NewFiberAiExecutor()),
		mustImportedProvider("fidel_api", finance.NewFidelAPIExecutor()),
		mustImportedProvider("files_com", productivity.NewFilesComExecutor(uploadTransit)),
		mustImportedProvider("fillout", marketing.NewFilloutExecutor()),
		mustImportedProvider("finage", finance.NewFinageExecutor()),
		mustImportedProvider("financial_modeling_prep", finance.NewFinancialModelingPrepExecutor()),
		mustImportedProvider("finchina", finance.NewFinchinaExecutor()),
		mustImportedProvider("findymail", marketing.NewFindymailExecutor()),
		mustImportedProvider("finerworks", productivity.NewFinerworksExecutor()),
		mustImportedProviderWithProxy("fivetran", devtools.NewFivetranExecutor(), devtools.NewFivetranProxy()),
		mustImportedProvider("fixer", finance.NewFixerExecutor()),
		mustImportedProviderWithProxy("flexmail", marketing.NewFlexmailExecutor(), marketing.NewFlexmailProxy()),
		mustImportedProviderWithProxy("formstack_documents", productivity.NewFormstackDocumentsExecutor(), productivity.NewFormstackDocumentsProxy()),
		mustImportedProvider("fundzwatch", marketing.NewFundzwatchExecutor()),
		mustImportedProvider("fxmacrodata", finance.NewFXMacroDataExecutor()),
		mustImportedProviderWithProxy("gagelist", productivity.NewGagelistExecutor(), productivity.NewGagelistProxy()),
		mustImportedProviderWithProxy("gatherup", marketing.NewGatherupExecutor(), marketing.NewGatherupProxy()),
		mustImportedProvider("geckoboard", knowledge.NewGeckoboardExecutor()),
		mustImportedProvider("genderapi_io", knowledge.NewGenderapiIOExecutor()),
		mustImportedProvider("genderize", knowledge.NewGenderizeExecutor()),
		mustImportedProvider("geokeo", geo.NewGeokeoExecutor()),
		mustImportedProvider("getform", productivity.NewGetformExecutor()),
		mustImportedProvider("google_address_validation", geo.NewGoogleAddressValidationExecutor()),
		mustImportedProvider("gptzero", ai.NewGptzeroExecutor()),
		mustImportedProvider("greynoise", security.NewGreyNoiseExecutor()),
		mustImportedProvider("groqcloud", ai.NewGroqcloudExecutor()),
		mustImportedProvider("growsurf", marketing.NewGrowsurfExecutor()),
		mustImportedProvider("gtmetrix", devtools.NewGtmetrixExecutor()),
		mustImportedProvider("gumloop", ai.NewGumloopExecutor()),
		mustImportedProvider("gumroad", finance.NewGumroadExecutor()),
		mustImportedProvider("gupshup", comms.NewGupshupExecutor()),
		mustImportedProvider("guru", knowledge.NewGuruExecutor()),
		mustImportedProvider("habitica", productivity.NewHabiticaExecutor()),
		mustImportedProvider("hackernews", social.NewHackerNewsExecutor()),
		mustImportedProvider("hackerrank_work", productivity.NewHackerrankWorkExecutor()),
		mustImportedProvider("hamsa", ai.NewHamsaExecutor()),
		mustImportedProvider("handelsregister_ai", knowledge.NewHandelsregisterAIExecutor()),
		mustImportedProvider("happy_scribe", ai.NewHappyScribeExecutor()),
		mustImportedProvider("harmonic_ai", marketing.NewHarmonicAIExecutor()),
		mustImportedProvider("harpa_ai", ai.NewHarpaAIExecutor()),
		mustImportedProvider("hasdata", devtools.NewHasdataExecutor()),
		mustImportedProvider("hashnode", knowledge.NewHashnodeExecutor()),
		mustImportedProvider("haveibeenpwned", security.NewHaveibeenpwnedExecutor()),
		mustImportedProvider("headout", productivity.NewHeadoutExecutor()),
		mustImportedProvider("healthchecks_io", devtools.NewHealthchecksIOExecutor()),
		mustImportedProvider("heartbeat", comms.NewHeartbeatExecutor()),
		mustImportedProvider("helcim", finance.NewHelcimExecutor()),
		mustImportedProvider("helloleads", marketing.NewHelloleadsExecutor()),
		mustImportedProvider("helpdesk", productivity.NewHelpdeskExecutor()),
		mustImportedProvider("helpscout_docs", knowledge.NewHelpscoutDocsExecutor()),
		mustImportedProviderWithProxy("hotjar", marketing.NewHotjarExecutor(), marketing.NewHotjarProxy()),
		mustImportedProvider("html_to_image", devtools.NewHtmlToImageExecutor()),
		mustImportedProvider("imagetranslate_ai", ai.NewImageTranslateAIExecutor(uploadTransit)),
		mustImportedProvider("indiegogo", finance.NewIndieGoGoExecutor()),
		mustImportedProvider("instantly_ai", marketing.NewInstantlyAIExecutor()),
		mustImportedProvider("instatus", devtools.NewInstatusExecutor()),
		mustImportedProvider("intelliprint", productivity.NewIntelliprintExecutor()),
		mustImportedProvider("interzoid", devtools.NewInterzoidExecutor()),
		mustImportedProvider("intrinio", finance.NewIntrinioExecutor()),
		mustImportedProvider("intuiface", comms.NewIntuifaceExecutor()),
		mustImportedProvider("investoday_mcp", finance.NewInvestodayMCPExecutor()),
		mustImportedProvider("invoice_ninja", finance.NewInvoiceNinjaExecutor()),
		mustImportedProvider("ip2location", security.NewIp2locationExecutor()),
		mustImportedProvider("ip2proxy", security.NewIp2proxyExecutor()),
		mustImportedProvider("ip2whois", security.NewIp2whoisExecutor()),
		mustImportedProvider("ipdata_co", security.NewIPDataCoExecutor()),
		mustImportedProvider("ipgeolocation_io", security.NewIpgeolocationIOExecutor()),
		mustImportedProvider("ipinfo_io", security.NewIPInfoIOExecutor()),
		mustImportedProvider("ipqualityscore", security.NewIPQualityScoreExecutor()),
		mustImportedProvider("iplocate", security.NewIPLocateExecutor()),
		mustImportedProvider("ipregistry", security.NewIPRegistryExecutor()),
		mustImportedProvider("ipstack", security.NewIpstackExecutor()),
		mustImportedProvider("iqair_airvisual", geo.NewIQAirAirvisualExecutor()),
		mustImportedProvider("issue_badge", productivity.NewIssueBadgeExecutor()),
		mustImportedProvider("it_glue", productivity.NewITGlueExecutor()),
		mustImportedProvider("itunes_search", knowledge.NewITunesSearchExecutor()),
		mustImportedProvider("ixspy", marketing.NewIXSPYExecutor()),
		mustImportedProvider("jamie", productivity.NewJamieExecutor()),
		mustImportedProvider("jina_ai", ai.NewJinaAIExecutor()),
		mustImportedProvider("kagi", ai.NewKagiExecutor()),
		mustImportedProvider("keenable", ai.NewKeenableExecutor()),
		mustImportedProvider("kickbox", marketing.NewKickboxExecutor()),
		mustImportedProvider("kie_ai", ai.NewKieAIExecutor()),
		mustImportedProvider("kling", ai.NewKlingExecutor()),
		mustImportedProviderWithProxy("krispcall", comms.NewKrispcallExecutor(), comms.NewKrispcallProxy()),
		mustImportedProvider("lacuna", ai.NewLacunaExecutor()),
		mustImportedProvider("latchshot", devtools.NewLatchshotExecutor(uploadTransit)),
		mustImportedProvider("leadiq", marketing.NewLeadiqExecutor()),
		mustImportedProvider("linguapop", productivity.NewLinguapopExecutor()),
		mustImportedProvider("lingvanex_translation_api", ai.NewLingvanexTranslationAPIExecutor()),
		mustImportedProvider("linux_do", social.NewLinuxDoExecutor()),
		mustImportedProvider("livesession", marketing.NewLivesessionExecutor()),
		mustImportedProvider("lob", comms.NewLobExecutor()),
		mustImportedProvider("loomio", productivity.NewLoomioExecutor()),
		mustImportedProvider("mailbox_validator", marketing.NewMailboxValidatorExecutor()),
		mustImportedProvider("mailboxlayer", marketing.NewMailboxlayerExecutor()),
		mustImportedProviderWithProxy("mautic", marketing.NewMauticExecutor(), marketing.NewMauticProxy()),
		mustImportedProvider("mcdonalds_cn_mcp", geo.NewMcdonaldsCnMcpExecutor()),
		mustImportedProvider("mediastack", knowledge.NewMediastackExecutor()),
		mustImportedProvider("meituan", geo.NewMeituanExecutor()),
		mustImportedProvider("microsoft_clarity", knowledge.NewMicrosoftClarityExecutor()),
		mustImportedProvider("microsoft_teams_bot", comms.NewTeamsBotExecutor()),
		mustImportedProvider("mindbody", productivity.NewMindbodyExecutor()),
		mustImportedProvider("nationalize", knowledge.NewNationalizeExecutor()),
		mustImportedProvider("nightfall_ai", security.NewNightfallAIExecutor()),
		mustImportedProvider("npm", devtools.NewNpmExecutor()),
		mustImportedProvider("ntfy", comms.NewNtfyExecutor()),
		mustImportedProvider("numverify", knowledge.NewNumverifyExecutor()),
		mustImportedProviderWithProxy("ocr_web_service", ai.NewOcrWebServiceExecutor(), ai.NewOcrWebServiceProxy()),
		mustImportedProvider("odoo", productivity.NewOdooExecutor()),
		mustImportedProviderWithProxy("okta", security.NewOktaExecutor(), security.NewOktaProxy()),
		mustImportedProviderWithProxy("one_page_crm", marketing.NewOnePageCrmExecutor(), marketing.NewOnePageCrmProxy()),
		mustImportedProvider("opencage", geo.NewOpencageExecutor()),
		mustImportedProvider("openfda", knowledge.NewOpenfdaExecutor()),
		mustImportedProvider("openfootball_worldcup", knowledge.NewOpenFootballWorldCupExecutor()),
		mustImportedProvider("openpagerank", knowledge.NewOpenPageRankExecutor()),
		mustImportedProvider("optimoroute", productivity.NewOptimorouteExecutor()),
		mustImportedProvider("orimon", ai.NewOrimonExecutor()),
		mustImportedProvider("ossinsight", devtools.NewOssinsightExecutor()),
		mustImportedProvider("osv", devtools.NewOSVExecutor()),
		mustImportedProviderWithProxy("ozon", finance.NewOzonExecutor(), finance.NewOzonProxy()),
		mustImportedProvider("parsehub", devtools.NewParsehubExecutor()),
		mustImportedProvider("passcreator", marketing.NewPasscreatorExecutor()),
		mustImportedProviderWithProxy("paypal", finance.NewPaypalExecutor(), finance.NewPaypalProxy()),
		mustImportedProvider("photoroom", ai.NewPhotoroomExecutor(uploadTransit)),
		mustImportedProvider("pod_ai", ai.NewPodAIExecutor()),
		mustImportedProvider("poper", marketing.NewPoperExecutor()),
		mustImportedProvider("positionstack", geo.NewPositionstackExecutor()),
		mustImportedProvider("postiz", social.NewPostizExecutor()),
		mustImportedProvider("profileapi", marketing.NewProfileAPIExecutor()),
		mustImportedProvider("pubmed", knowledge.NewPubmedExecutor()),
		mustImportedProvider("pushinator", comms.NewPushinatorExecutor()),
		mustImportedProviderWithProxy("qdrant", devtools.NewQdrantExecutor(), devtools.NewQdrantProxy()),
		mustImportedProvider("quickchart", devtools.QuickChartExecutor{}),
		mustImportedProvider("realphonevalidation", comms.NewRealPhoneValidationExecutor()),
		mustImportedProvider("reversecontact", marketing.NewReversecontactExecutor()),
		mustImportedProvider("riveter", ai.NewRiveterExecutor()),
		mustImportedProviderWithProxy("rocket_chat", comms.NewRocketChatExecutor(), comms.NewRocketChatProxy()),
		mustImportedProvider("route4me", productivity.NewRoute4meExecutor()),
		mustImportedProviderWithProxy("sage_sales_management", marketing.NewSageSalesManagementExecutor(), marketing.NewSageSalesManagementProxy()),
		mustImportedProvider("scanmalware", security.NewScanMalwareExecutor()),
		mustImportedProvider("scraperapi", devtools.NewScraperapiExecutor()),
		mustImportedProvider("scrapfly", devtools.NewScrapflyExecutor()),
		mustImportedProvider("scrapingbee", devtools.NewScrapingbeeExecutor()),
		mustImportedProvider("screenshot_fyi", devtools.NewScreenshotFyiExecutor()),
		mustImportedProvider("signaturely", productivity.NewSignaturelyExecutor()),
		mustImportedProvider("similarweb_digitalrank_api", marketing.NewSimilarwebExecutor()),
		mustImportedProvider("snipcart", finance.NewSnipcartExecutor()),
		mustImportedProviderWithProxy("stack_ai", ai.NewStackAiExecutor(), ai.NewStackAiProxy()),
		mustImportedProvider("stormglass_io", geo.NewStormglassExecutor()),
		mustImportedProvider("streak", productivity.NewStreakExecutor()),
		mustImportedProviderWithProxy("taiga", productivity.NewTaigaExecutor(), productivity.NewTaigaProxy()),
		mustImportedProvider("tailscale", devtools.NewTailscaleExecutor()),
		mustImportedProvider("talenthr", productivity.NewTalentHRExecutor()),
		mustImportedProvider("terminus_app", marketing.NewTerminusAppExecutor()),
		mustImportedProvider("the_companies_api", marketing.NewTheCompaniesAPIExecutor()),
		mustImportedProvider("threatfox", security.NewThreatfoxExecutor()),
		mustImportedProvider("tinyurl", marketing.NewTinyurlExecutor()),
		mustImportedProvider("tpscheck", comms.NewTpscheckExecutor()),
		mustImportedProvider("trawlingweb", knowledge.NewTrawlingwebExecutor()),
		mustImportedProvider("trent", ai.NewTrentExecutor()),
		mustImportedProvider("triggercmd", devtools.NewTriggercmdExecutor()),
		mustImportedProviderWithProxy("twilio", comms.NewTwilioExecutor(), comms.NewTwilioProxy()),
		mustImportedProviderWithProxy("twitter", social.NewTwitterExecutor(), social.NewTwitterProxy()),
		mustImportedProvider("typesafe_ai", ai.NewTypesafeAIExecutor()),
		mustImportedProviderWithProxy("unpaywall", knowledge.NewUnpaywallExecutor(), knowledge.NewUnpaywallProxy()),
		mustImportedProviderWithProxy("upstash_redis", devtools.NewUpstashRedisExecutor(), devtools.NewUpstashRedisProxy()),
		mustImportedProvider("urlhaus", security.NewUrlhausExecutor()),
		mustImportedProvider("valyu", ai.NewValyuExecutor()),
		mustImportedProvider("veriphone", comms.NewVeriphoneExecutor()),
		mustImportedProvider("voicemaker", ai.NewVoicemakerExecutor()),
		mustImportedProviderWithProxy("vonage", comms.NewVonageExecutor(), comms.NewVonageProxy()),
		mustImportedProviderWithProxy("walmart_marketplace", finance.NewWalmartMarketplaceExecutor(), finance.NewWalmartMarketplaceProxy()),
		mustImportedProvider("weatherbit", geo.NewWeatherbitExecutor()),
		mustImportedProvider("webvizio", devtools.NewWebvizioExecutor()),
		mustImportedProvider("wejam_ai", ai.NewWejamAIExecutor()),
		mustImportedProvider("whatsable", comms.NewWhatsableExecutor()),
		mustImportedProvider("who_gho", knowledge.NewWhoGhoExecutor()),
		mustImportedProvider("writer", ai.NewWriterExecutor()),
		mustImportedProvider("wttr_in", geo.NewWttrInExecutor()),
		mustImportedProviderWithProxy("youzan", finance.NewYouzanExecutor(), finance.NewYouzanProxy()),
		mustImportedProvider("zenscrape", devtools.NewZenscrapeExecutor()),
		mustImportedProvider("zyte_api", devtools.NewZyteAPIExecutor()),
	)
}

// mustImportedProvider fails fast when embedded catalog metadata is invalid;
// the assets are build-time constants, so this is a programming error.
func mustImportedProvider(service string, executor contract.Executor) *contract.Provider {
	provider, err := ImportedProvider(service, executor)
	if err != nil {
		panic(err)
	}

	return provider
}

// mustImportedProviderWithProxy attaches a provider-specific proxy executor,
// for upstream providers that define a proxy alongside their actions.
func mustImportedProviderWithProxy(service string, executor contract.Executor, proxy contract.ProxyExecutor) *contract.Provider {
	provider := mustImportedProvider(service, executor)
	provider.Proxy = proxy

	return provider
}
