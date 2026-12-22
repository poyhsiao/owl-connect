package services

import (
	"context"
	"sort"
	"sync"

	"app/models"
	"app/services/contract"
	"app/services/mail"
)

// mailTransitUploader stores mail attachments as transit files. The mail
// package takes it as a function so it never reaches the service locator.
func mailTransitUploader(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
	return From(ctx).Files.UploadTransit(ctx, token, filename, body, mimeType)
}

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
		defaultCatalog = newDefaultCatalog()
	})

	return defaultCatalog
}

func newDefaultCatalog() *Catalog {
	return NewCatalog(
		ExampleProvider(),
		mail.MailProvider(mail.MailProviderOptions{Protocol: mail.NewIMAPSMTPProtocol(), UploadTransit: mailTransitUploader}),
		mustImportedProvider("abstract", newAbstractExecutor()),
		mustImportedProvider("abuseipdb", newAbuseipdbExecutor()),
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
		mustImportedProvider("documenso", newDocumensoExecutor()),
		mustImportedProvider("doubao_seedream", newDoubaoSeedreamExecutor()),
		mustImportedProvider("drimify", newDrimifyExecutor()),
		mustImportedProvider("dropcontact", newDropcontactExecutor()),
		mustImportedProvider("edenai", newEdenAIExecutor()),
		mustImportedProviderWithProxy("elasticsearch", newElasticsearchExecutor(), newElasticsearchProxy()),
		mustImportedProvider("europe_pmc", newEuropePMCExecutor()),
		mustImportedProvider("fairing", newFairingExecutor()),
		mustImportedProviderWithProxy("fivetran", newFivetranExecutor(), newFivetranProxy()),
		mustImportedProviderWithProxy("flexmail", newFlexmailExecutor(), newFlexmailProxy()),
		mustImportedProviderWithProxy("formstack_documents", newFormstackDocumentsExecutor(), newFormstackDocumentsProxy()),
		mustImportedProvider("fundzwatch", newFundzwatchExecutor()),
		mustImportedProvider("fxmacrodata", newFXMacroDataExecutor()),
		mustImportedProviderWithProxy("gagelist", newGagelistExecutor(), newGagelistProxy()),
		mustImportedProviderWithProxy("gatherup", newGatherupExecutor(), newGatherupProxy()),
		mustImportedProvider("geckoboard", newGeckoboardExecutor()),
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
		mustImportedProvider("indiegogo", newIndieGoGoExecutor()),
		mustImportedProvider("ip2proxy", newIp2proxyExecutor()),
		mustImportedProvider("ip2whois", newIp2whoisExecutor()),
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
		mustImportedProvider("linux_do", newLinuxDoExecutor()),
		mustImportedProvider("livesession", newLivesessionExecutor()),
		mustImportedProvider("lob", newLobExecutor()),
		mustImportedProvider("loomio", newLoomioExecutor()),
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
		mustImportedProvider("openfda", newOpenfdaExecutor()),
		mustImportedProvider("openfootball_worldcup", newOpenFootballWorldCupExecutor()),
		mustImportedProvider("openpagerank", newOpenPageRankExecutor()),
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
		mustImportedProvider("postiz", newPostizExecutor()),
		mustImportedProvider("profileapi", newProfileAPIExecutor()),
		mustImportedProvider("pubmed", newPubmedExecutor()),
		mustImportedProvider("pushinator", newPushinatorExecutor()),
		mustImportedProviderWithProxy("qdrant", newQdrantExecutor(), newQdrantProxy()),
		mustImportedProvider("quickchart", QuickChartExecutor{}),
		mustImportedProvider("reversecontact", newReversecontactExecutor()),
		mustImportedProvider("riveter", newRiveterExecutor()),
		mustImportedProviderWithProxy("rocket_chat", newRocketChatExecutor(), newRocketChatProxy()),
		mustImportedProviderWithProxy("sage_sales_management", newSageSalesManagementExecutor(), newSageSalesManagementProxy()),
		mustImportedProvider("scanmalware", newScanMalwareExecutor()),
		mustImportedProvider("screenshot_fyi", newScreenshotFyiExecutor()),
		mustImportedProvider("signaturely", newSignaturelyExecutor()),
		mustImportedProvider("snipcart", newSnipcartExecutor()),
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
