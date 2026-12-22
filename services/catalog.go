package services

import (
	"context"
	"sort"
	"sync"

	"app/models"
)

// Provider is one entry in the runtime catalog. Only providers registered in
// DefaultCatalog appear in any public interface; unmigrated providers are
// indistinguishable from nonexistent ones (ADR-0001).
type Provider struct {
	Service         string                      `json:"service"`
	DisplayName     string                      `json:"displayName"`
	Description     string                      `json:"description,omitempty"`
	AuthTypes       []models.ConnectionAuthType `json:"authTypes"`
	Actions         []ActionDefinition          `json:"actions,omitempty"`
	Triggers        []TriggerDefinition         `json:"triggers,omitempty"`
	Executor        Executor                    `json:"-"`
	TriggerExecutor TriggerExecutor             `json:"-"`
	Proxy           ProxyExecutor               `json:"-"`
}

// ActionDefinition describes one executable action of a provider.
type ActionDefinition struct {
	ID             string         `json:"id"`
	Service        string         `json:"service"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	OperationType  string         `json:"operationType,omitempty"`
	RequiredScopes []string       `json:"requiredScopes,omitempty"`
	InputSchema    map[string]any `json:"inputSchema,omitempty"`
	OutputSchema   map[string]any `json:"outputSchema,omitempty"`
}

// TriggerDefinition describes one trigger exposed by a provider.
type TriggerDefinition struct {
	ID          string                    `json:"id"`
	Service     string                    `json:"service"`
	Name        string                    `json:"name"`
	Description string                    `json:"description,omitempty"`
	Operations  []models.TriggerOperation `json:"operations"`
}

// TriggerExecutor runs one trigger operation.
type TriggerExecutor interface {
	Execute(ctx context.Context, req TriggerExecuteRequest) (any, error)
}

// TriggerExecuteRequest is the input handed to a provider trigger executor.
type TriggerExecuteRequest struct {
	TriggerID      string
	Operation      models.TriggerOperation
	Input          map[string]any
	Credentials    string
	ConnectionName string
}

// Executor runs one action. Credentials is the decrypted credential payload
// of the resolved connection (empty for no_auth).
type Executor interface {
	Execute(ctx context.Context, req ExecuteRequest) (any, error)
}

// ExecuteRequest is the input handed to a provider executor.
type ExecuteRequest struct {
	ActionID    string
	Input       map[string]any
	Credentials string
	// ConnectionName is the resolved connection name ("default" when unnamed).
	ConnectionName string
	// Token is the runtime token that authorized the action. File-producing
	// actions use it to scope transit files to the workspace.
	Token *models.RuntimeToken
}

// ProxyExecutor forwards a request to the provider's API.
type ProxyExecutor interface {
	Proxy(ctx context.Context, req ProxyRequest) (*ProxyResponse, error)
}

// ProxyFile is a transit file handed to a proxy executor as execution input.
type ProxyFile struct {
	ID       int64
	Name     string
	MimeType string
	Body     []byte
}

// ProxyRequest describes one proxied call.
type ProxyRequest struct {
	Service     string
	Method      string
	Path        string
	Query       map[string][]string
	Headers     map[string][]string
	Body        []byte
	ContentType string
	Credentials string
	File        *ProxyFile
}

// ProxyResponse is the upstream reply, returned verbatim to the caller.
type ProxyResponse struct {
	Status      int
	ContentType string
	Body        []byte
}

// Catalog is the set of migrated providers visible to callers.
type Catalog struct {
	providers map[string]*Provider
}

// NewCatalog builds a catalog from providers; later duplicates win.
func NewCatalog(providers ...*Provider) *Catalog {
	c := &Catalog{providers: make(map[string]*Provider, len(providers))}
	for _, p := range providers {
		if p == nil || p.Service == "" {
			continue
		}
		c.providers[p.Service] = p
	}

	return c
}

// Provider returns the provider for a service, if migrated.
func (c *Catalog) Provider(service string) (*Provider, bool) {
	p, ok := c.providers[service]

	return p, ok
}

// Action returns the definition and owning provider for an action id.
func (c *Catalog) Action(actionID string) (ActionDefinition, *Provider, bool) {
	for _, p := range c.providers {
		for _, a := range p.Actions {
			if a.ID == actionID {
				return a, p, true
			}
		}
	}

	return ActionDefinition{}, nil, false
}

// Trigger returns the definition and owning provider for a trigger id.
func (c *Catalog) Trigger(triggerID string) (TriggerDefinition, *Provider, bool) {
	for _, p := range c.providers {
		for _, t := range p.Triggers {
			if t.ID == triggerID {
				return t, p, true
			}
		}
	}

	return TriggerDefinition{}, nil, false
}

// Providers lists migrated providers sorted by service.
func (c *Catalog) Providers() []*Provider {
	out := make([]*Provider, 0, len(c.providers))
	for _, p := range c.providers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Service < out[j].Service })

	return out
}

// Actions lists migrated actions sorted by id.
func (c *Catalog) Actions() []ActionDefinition {
	var out []ActionDefinition
	for _, p := range c.providers {
		out = append(out, p.Actions...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	return out
}

// Triggers lists migrated triggers sorted by id.
func (c *Catalog) Triggers() []TriggerDefinition {
	var out []TriggerDefinition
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
		defaultCatalog = newDefaultCatalog()
	})

	return defaultCatalog
}

func newDefaultCatalog() *Catalog {
	return NewCatalog(
		ExampleProvider(),
		MailProvider(MailProviderOptions{Protocol: NewIMAPSMTPProtocol()}),
		mustImportedProvider("abstract", newAbstractExecutor()),
		mustImportedProvider("abuseipdb", newAbuseipdbExecutor()),
		mustImportedProvider("addresszen", newAddresszenExecutor()),
		mustImportedProvider("accuweather", newAccuweatherExecutor()),
		mustImportedProvider("aeroleads", newAeroleadsExecutor()),
		mustImportedProvider("aivoov", newAivoovExecutor()),
		mustImportedProvider("allratestoday", newAllRatesTodayExecutor()),
		mustImportedProvider("alt_text_generator_ai", newAltTextGeneratorAIExecutor()),
		mustImportedProvider("api2pdf", newAPI2PDFExecutor()),
		mustImportedProvider("api_route", newAPIRouteExecutor()),
		mustImportedProvider("appledb", newAppledbExecutor()),
		mustImportedProvider("arxiv", newArxivExecutor()),
		mustImportedProvider("ashby", newAshbyExecutor()),
		mustImportedProviderWithProxy("avochato", newAvochatoExecutor(), newAvochatoProxy()),
		mustImportedProvider("beebole", newBeeboleExecutor()),
		mustImportedProvider("bigpicture_io", newBigPictureIOExecutor()),
		mustImportedProvider("biorxiv_medrxiv", newBiorxivMedrxivExecutor()),
		mustImportedProvider("bitquery", newBitqueryExecutor()),
		mustImportedProvider("bitrise", newBitriseExecutor()),
		mustImportedProvider("bitwarden", newBitwardenExecutor()),
		mustImportedProvider("blocknative", newBlocknativeExecutor()),
		mustImportedProvider("bookingmood", newBookingmoodExecutor()),
		mustImportedProvider("brandfetch", newBrandfetchExecutor()),
		mustImportedProvider("byteforms", newByteformsExecutor()),
		mustImportedProvider("calendarific", newCalendarificExecutor()),
		mustImportedProvider("callerapi", newCallerapiExecutor()),
		mustImportedProviderWithProxy("captainbi", newCaptainBiExecutor(), newCaptainBiProxy()),
		mustImportedProvider("censys", newCensysExecutor()),
		mustImportedProvider("chartmogul", newChartMogulExecutor()),
		mustImportedProvider("cheaperinference", newCheaperInferenceExecutor()),
		mustImportedProvider("claid_ai", newClaidAIExecutor()),
		mustImportedProviderWithProxy("clickhouse", newClickhouseExecutor(), newClickhouseProxy()),
		mustImportedProvider("clinicaltrials_gov", newClinicalTrialsExecutor()),
		mustImportedProviderWithProxy("cloudflare_docs", newCloudflareDocsExecutor(), newCloudflareDocsProxy()),
		mustImportedProviderWithProxy("cloudflare_email_routing", newCloudflareEmailRoutingExecutor(), newCloudflareEmailRoutingProxy()),
		mustImportedProviderWithProxy("cloudflare_worker", newCloudflareWorkerExecutor(), newCloudflareWorkerProxy()),
		mustImportedProviderWithProxy("cochrane", newCochraneExecutor(), newCochraneProxy()),
		mustImportedProvider("collegiate", newCollegiateExecutor()),
		mustImportedProvider("consensus", newConsensusExecutor()),
		mustImportedProvider("context7", newContext7Executor()),
		mustImportedProvider("countdown_api", newCountdownAPIExecutor()),
		mustImportedProvider("crtsh", newCrtshExecutor()),
		mustImportedProvider("crossref", newCrossrefExecutor()),
		mustImportedProvider("cubox", newCuboxExecutor()),
		mustImportedProviderWithProxy("customerio", newCustomerioExecutor(), newCustomerioProxy()),
		mustImportedProvider("cutt_ly", newCuttlyExecutor()),
		mustImportedProvider("datacite", newDataCiteExecutor()),
		mustImportedProviderWithProxy("dataforseo", newDataForSeoExecutor(), newDataForSeoProxy()),
		mustImportedProvider("dealnews", newDealNewsExecutor()),
		mustImportedProvider("dealroom", newDealroomExecutor()),
		mustImportedProvider("diffbot", newDiffbotExecutor()),
		mustImportedProvider("encharge", newEnchargeExecutor()),
		mustImportedProvider("deepl", newDeepLExecutor()),
		mustImportedProvider("defillama", newDefillamaExecutor()),
		mustImportedProvider("docraptor", newDocRaptorExecutor()),
		mustImportedProvider("docsend_2_pdf", newDocsend2PDFExecutor()),
		mustImportedProvider("documenso", newDocumensoExecutor()),
		mustImportedProvider("doubao_seedream", newDoubaoSeedreamExecutor()),
		mustImportedProvider("drimify", newDrimifyExecutor()),
		mustImportedProvider("dropcontact", newDropcontactExecutor()),
		mustImportedProvider("edenai", newEdenAIExecutor()),
		mustImportedProviderWithProxy("elasticsearch", newElasticsearchExecutor(), newElasticsearchProxy()),
		mustImportedProvider("europe_pmc", newEuropePMCExecutor()),
		mustImportedProvider("fairing", newFairingExecutor()),
		mustImportedProvider("fixer", newFixerExecutor()),
		mustImportedProviderWithProxy("fivetran", newFivetranExecutor(), newFivetranProxy()),
		mustImportedProviderWithProxy("flexmail", newFlexmailExecutor(), newFlexmailProxy()),
		mustImportedProviderWithProxy("formstack_documents", newFormstackDocumentsExecutor(), newFormstackDocumentsProxy()),
		mustImportedProvider("fundzwatch", newFundzwatchExecutor()),
		mustImportedProvider("fxmacrodata", newFXMacroDataExecutor()),
		mustImportedProviderWithProxy("gagelist", newGagelistExecutor(), newGagelistProxy()),
		mustImportedProviderWithProxy("gatherup", newGatherupExecutor(), newGatherupProxy()),
		mustImportedProvider("geckoboard", newGeckoboardExecutor()),
		mustImportedProvider("genderapi_io", newGenderapiIOExecutor()),
		mustImportedProvider("genderize", newGenderizeExecutor()),
		mustImportedProvider("geokeo", newGeokeoExecutor()),
		mustImportedProvider("getform", newGetformExecutor()),
		mustImportedProvider("google_address_validation", newGoogleAddressValidationExecutor()),
		mustImportedProvider("gptzero", newGptzeroExecutor()),
		mustImportedProvider("greynoise", newGreyNoiseExecutor()),
		mustImportedProvider("hackernews", newHackerNewsExecutor()),
		mustImportedProvider("hamsa", newHamsaExecutor()),
		mustImportedProvider("handelsregister_ai", newHandelsregisterAIExecutor()),
		mustImportedProvider("hasdata", newHasdataExecutor()),
		mustImportedProvider("helloleads", newHelloleadsExecutor()),
		mustImportedProviderWithProxy("hotjar", newHotjarExecutor(), newHotjarProxy()),
		mustImportedProvider("html_to_image", newHtmlToImageExecutor()),
		mustImportedProvider("imagetranslate_ai", newImageTranslateExecutor()),
		mustImportedProvider("indiegogo", newIndieGoGoExecutor()),
		mustImportedProvider("ip2location", newIp2locationExecutor()),
		mustImportedProvider("ip2proxy", newIp2proxyExecutor()),
		mustImportedProvider("ip2whois", newIp2whoisExecutor()),
		mustImportedProvider("ipgeolocation_io", newIpgeolocationIOExecutor()),
		mustImportedProvider("ipstack", newIpstackExecutor()),
		mustImportedProvider("ipqualityscore", newIPQualityScoreExecutor()),
		mustImportedProvider("itunes_search", newITunesSearchExecutor()),
		mustImportedProvider("jina_ai", newJinaAIExecutor()),
		mustImportedProvider("kagi", newKagiExecutor()),
		mustImportedProvider("keenable", newKeenableExecutor()),
		mustImportedProvider("kickbox", newKickboxExecutor()),
		mustImportedProvider("kie_ai", newKieAIExecutor()),
		mustImportedProvider("kling", newKlingExecutor()),
		mustImportedProviderWithProxy("krispcall", newKrispcallExecutor(), newKrispcallProxy()),
		mustImportedProvider("lacuna", newLacunaExecutor()),
		mustImportedProvider("latchshot", newLatchshotExecutor()),
		mustImportedProvider("leadiq", newLeadiqExecutor()),
		mustImportedProvider("linguapop", newLinguapopExecutor()),
		mustImportedProvider("lingvanex_translation_api", newLingvanexTranslationAPIExecutor()),
		mustImportedProvider("linux_do", newLinuxDoExecutor()),
		mustImportedProvider("livesession", newLivesessionExecutor()),
		mustImportedProvider("lob", newLobExecutor()),
		mustImportedProvider("loomio", newLoomioExecutor()),
		mustImportedProvider("mailbox_validator", newMailboxValidatorExecutor()),
		mustImportedProvider("mailboxlayer", newMailboxlayerExecutor()),
		mustImportedProviderWithProxy("mautic", newMauticExecutor(), newMauticProxy()),
		mustImportedProvider("mcdonalds_cn_mcp", newMcdonaldsCnMcpExecutor()),
		mustImportedProvider("mediastack", newMediastackExecutor()),
		mustImportedProvider("meituan", newMeituanExecutor()),
		mustImportedProvider("microsoft_clarity", newMicrosoftClarityExecutor()),
		mustImportedProvider("microsoft_teams_bot", newTeamsBotExecutor()),
		mustImportedProvider("mindbody", newMindbodyExecutor()),
		mustImportedProvider("nationalize", newNationalizeExecutor()),
		mustImportedProvider("nightfall_ai", newNightfallAIExecutor()),
		mustImportedProvider("npm", newNpmExecutor()),
		mustImportedProvider("ntfy", newNtfyExecutor()),
		mustImportedProvider("numverify", newNumverifyExecutor()),
		mustImportedProviderWithProxy("ocr_web_service", newOcrWebServiceExecutor(), newOcrWebServiceProxy()),
		mustImportedProvider("odoo", newOdooExecutor()),
		mustImportedProviderWithProxy("okta", newOktaExecutor(), newOktaProxy()),
		mustImportedProviderWithProxy("one_page_crm", newOnePageCrmExecutor(), newOnePageCrmProxy()),
		mustImportedProvider("opencage", newOpencageExecutor()),
		mustImportedProvider("openfda", newOpenfdaExecutor()),
		mustImportedProvider("openfootball_worldcup", newOpenFootballWorldCupExecutor()),
		mustImportedProvider("openpagerank", newOpenPageRankExecutor()),
		mustImportedProvider("optimoroute", newOptimorouteExecutor()),
		mustImportedProvider("orimon", newOrimonExecutor()),
		mustImportedProvider("ossinsight", newOssinsightExecutor()),
		mustImportedProvider("osv", newOSVExecutor()),
		mustImportedProviderWithProxy("ozon", newOzonExecutor(), newOzonProxy()),
		mustImportedProvider("parsehub", newParsehubExecutor()),
		mustImportedProvider("passcreator", newPasscreatorExecutor()),
		mustImportedProviderWithProxy("paypal", newPaypalExecutor(), newPaypalProxy()),
		mustImportedProvider("photoroom", newPhotoroomExecutor()),
		mustImportedProvider("pod_ai", newPodAIExecutor()),
		mustImportedProvider("poper", newPoperExecutor()),
		mustImportedProvider("positionstack", newPositionstackExecutor()),
		mustImportedProvider("postiz", newPostizExecutor()),
		mustImportedProvider("profileapi", newProfileAPIExecutor()),
		mustImportedProvider("pubmed", newPubmedExecutor()),
		mustImportedProvider("pushinator", newPushinatorExecutor()),
		mustImportedProviderWithProxy("qdrant", newQdrantExecutor(), newQdrantProxy()),
		mustImportedProvider("quickchart", QuickChartExecutor{}),
		mustImportedProvider("realphonevalidation", newRealPhoneValidationExecutor()),
		mustImportedProvider("reversecontact", newReversecontactExecutor()),
		mustImportedProvider("riveter", newRiveterExecutor()),
		mustImportedProviderWithProxy("rocket_chat", newRocketChatExecutor(), newRocketChatProxy()),
		mustImportedProvider("route4me", newRoute4meExecutor()),
		mustImportedProviderWithProxy("sage_sales_management", newSageSalesManagementExecutor(), newSageSalesManagementProxy()),
		mustImportedProvider("scanmalware", newScanMalwareExecutor()),
		mustImportedProvider("scraperapi", newScraperapiExecutor()),
		mustImportedProvider("scrapfly", newScrapflyExecutor()),
		mustImportedProvider("scrapingbee", newScrapingbeeExecutor()),
		mustImportedProvider("screenshot_fyi", newScreenshotFyiExecutor()),
		mustImportedProvider("signaturely", newSignaturelyExecutor()),
		mustImportedProvider("snipcart", newSnipcartExecutor()),
		mustImportedProvider("similarweb_digitalrank_api", newSimilarwebExecutor()),
		mustImportedProviderWithProxy("stack_ai", newStackAiExecutor(), newStackAiProxy()),
		mustImportedProvider("stormglass_io", newStormglassExecutor()),
		mustImportedProvider("streak", newStreakExecutor()),
		mustImportedProviderWithProxy("taiga", newTaigaExecutor(), newTaigaProxy()),
		mustImportedProvider("tailscale", newTailscaleExecutor()),
		mustImportedProvider("threatfox", newThreatfoxExecutor()),
		mustImportedProvider("talenthr", newTalentHRExecutor()),
		mustImportedProvider("terminus_app", newTerminusAppExecutor()),
		mustImportedProvider("the_companies_api", newTheCompaniesAPIExecutor()),
		mustImportedProvider("tinyurl", newTinyurlExecutor()),
		mustImportedProvider("tpscheck", newTpscheckExecutor()),
		mustImportedProvider("trawlingweb", newTrawlingwebExecutor()),
		mustImportedProvider("trent", newTrentExecutor()),
		mustImportedProvider("triggercmd", newTriggercmdExecutor()),
		mustImportedProviderWithProxy("twilio", newTwilioExecutor(), newTwilioProxy()),
		mustImportedProviderWithProxy("twitter", newTwitterExecutor(), newTwitterProxy()),
		mustImportedProvider("typesafe_ai", newTypesafeAIExecutor()),
		mustImportedProviderWithProxy("unpaywall", newUnpaywallExecutor(), newUnpaywallProxy()),
		mustImportedProviderWithProxy("upstash_redis", newUpstashRedisExecutor(), newUpstashRedisProxy()),
		mustImportedProvider("urlhaus", newUrlhausExecutor()),
		mustImportedProvider("valyu", newValyuExecutor()),
		mustImportedProvider("veriphone", newVeriphoneExecutor()),
		mustImportedProvider("voicemaker", newVoicemakerExecutor()),
		mustImportedProviderWithProxy("vonage", newVonageExecutor(), newVonageProxy()),
		mustImportedProviderWithProxy("walmart_marketplace", newWalmartMarketplaceExecutor(), newWalmartMarketplaceProxy()),
		mustImportedProvider("weatherbit", newWeatherbitExecutor()),
		mustImportedProvider("webvizio", newWebvizioExecutor()),
		mustImportedProvider("wejam_ai", newWejamAIExecutor()),
		mustImportedProvider("whatsable", newWhatsableExecutor()),
		mustImportedProvider("who_gho", newWhoGhoExecutor()),
		mustImportedProvider("writer", newWriterExecutor()),
		mustImportedProvider("zyte_api", newZyteAPIExecutor()),
		mustImportedProvider("wttr_in", newWttrInExecutor()),
		mustImportedProviderWithProxy("youzan", newYouzanExecutor(), newYouzanProxy()),
		mustImportedProvider("zenscrape", newZenscrapeExecutor()),
	)
}

// mustImportedProvider fails fast when embedded catalog metadata is invalid;
// the assets are build-time constants, so this is a programming error.
func mustImportedProvider(service string, executor Executor) *Provider {
	provider, err := ImportedProvider(service, executor)
	if err != nil {
		panic(err)
	}

	return provider
}

// mustImportedProviderWithProxy attaches a provider-specific proxy executor,
// for upstream providers that define a proxy alongside their actions.
func mustImportedProviderWithProxy(service string, executor Executor, proxy ProxyExecutor) *Provider {
	provider := mustImportedProvider(service, executor)
	provider.Proxy = proxy

	return provider
}
