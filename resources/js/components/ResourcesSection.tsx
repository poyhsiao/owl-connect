import { Link } from '@inertiajs/react';
import { type ReactNode, useState } from 'react';

import {
    buildCliClientSetup,
    buildMcpClientConfig,
    buildPowerShellClientSetup,
    buildSdkClientSetup,
    normalizeGatewayUrl,
} from '@/lib/client-onboarding';

type Translations = Record<string, string>;
type ClientMethod = 'mcp' | 'cli' | 'sdk';
type Platform = 'unix' | 'windows';

type ResourceFile = {
    id: number;
    path: string;
    filename: string;
    mime?: string;
    size: number;
    status: string;
};

type ResourcesSectionProps = {
    files: ResourceFile[];
    locale: string;
    translations: Translations;
};

const cardClass =
    'rounded-lg border border-black/10 bg-white p-4 text-[#1b1b18] dark:border-white/15 dark:bg-[#1f1f1e] dark:text-[#EDEDEC]';
const tabClass = 'rounded-md border px-3 py-1.5 text-sm text-[#1b1b18] dark:text-[#EDEDEC]';
const thClass = 'border-b border-black/10 px-2 py-2 text-left font-medium';
const tdClass = 'border-b border-black/5 px-2 py-2 align-top';

const methodLabels: Record<ClientMethod, string> = { mcp: 'MCP', cli: 'oo CLI', sdk: 'TypeScript' };
const methodFallbackTitles: Record<ClientMethod, string> = {
    mcp: 'Give your agent access to the gateway',
    cli: 'Run actions from your terminal',
    sdk: 'Call actions from your application',
};
const methodStepKeys: Record<ClientMethod, string[]> = {
    mcp: ['mcpConfigure', 'mcpDiscover', 'mcpExecute'],
    cli: ['cliInstall', 'cliConfigure', 'cliExecute'],
    sdk: ['sdkInstall', 'sdkConfigure', 'sdkExecute'],
};
const guideUrls: Record<ClientMethod, string> = {
    mcp: 'https://github.com/oomol-lab/open-connector/blob/main/docs/runtime-api.md#mcp',
    cli: 'https://github.com/oomol-lab/oo-cli/blob/main/docs/self-hosted-connector.md',
    sdk: 'https://github.com/oomol-lab/connector-sdk#self-hosted-runtime',
};

export default function ResourcesSection({ files, locale, translations }: ResourcesSectionProps): ReactNode {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;
    const [method, setMethod] = useState<ClientMethod>('mcp');
    const [authenticated, setAuthenticated] = useState(true);
    const [platform, setPlatform] = useState<Platform>('unix');
    const [copiedKey, setCopiedKey] = useState<string | null>(null);
    const [gatewayUrl, setGatewayUrl] = useState<string>(() =>
        typeof window === 'undefined' ? '' : window.location.origin,
    );

    const baseUrl = normalizeGatewayUrl(gatewayUrl);
    const exampleUrl = baseUrl ?? 'https://connect.example.com';
    const exampleAction = 'hackernews.get_top_stories';
    const sdkCode = [
        buildSdkClientSetup(exampleUrl, authenticated),
        '',
        'await gateway.health();',
        'const matches = await gateway.catalog.search("top stories");',
        `const action = await gateway.catalog.action("${exampleAction}");`,
        `const result = await gateway.execute("${exampleAction}", {});`,
        'console.log(result);',
    ].join('\n');
    const href = (path: string): string => `${path}?locale=${locale}`;

    async function copy(key: string, value: string): Promise<void> {
        await navigator.clipboard.writeText(value);
        setCopiedKey(key);
        window.setTimeout(() => setCopiedKey((current) => (current === key ? null : current)), 1500);
    }

    const mcpFirstAction = JSON.stringify({ actionId: exampleAction, input: {} }, null, 2);
    const cliInstallCode =
        platform === 'unix'
            ? 'curl -fsSL https://cli.oomol.com/install.sh | bash'
            : 'irm https://cli.oomol.com/install.ps1 | iex';
    const cliSetupCode =
        platform === 'unix'
            ? buildCliClientSetup(exampleUrl, authenticated)
            : buildPowerShellClientSetup(exampleUrl, authenticated);
    const cliFirstActionCode = `oo connector search "top stories"\noo connector schema ${exampleAction}\noo connector run hackernews --action get_top_stories --data '{}'`;
    const sdkTokenEnvCode =
        platform === 'unix'
            ? "export OOMOL_CONNECT_RUNTIME_TOKEN='<RUNTIME_TOKEN>'"
            : '$env:OOMOL_CONNECT_RUNTIME_TOKEN = "<RUNTIME_TOKEN>"';

    function snippet(copyKey: string, title: string, code: string, disabled = false): ReactNode {
        const copied = copiedKey === copyKey;
        const copyLabel = t('resources.onboarding.copy', 'Copy code');
        const copiedLabel = t('resources.onboarding.copied', 'Code copied');
        return (
            <section key={copyKey} className="overflow-hidden rounded-md border border-black/10 dark:border-white/15">
                <div className="flex items-center justify-between gap-2 bg-black/5 px-3 py-1.5 dark:bg-white/5">
                    <strong className="text-xs font-medium">{title}</strong>
                    <button
                        type="button"
                        disabled={disabled}
                        onClick={() => void copy(copyKey, code)}
                        aria-label={`${copied ? copiedLabel : copyLabel} · ${title}`}
                        className="text-xs text-[#706f6c] dark:text-[#a1a1a0] hover:underline disabled:opacity-40"
                    >
                        {copied ? '✓' : '⧉'} {copied ? copiedLabel : copyLabel}
                    </button>
                </div>
                <pre className="overflow-x-auto px-3 py-2 text-xs leading-relaxed">
                    <code>{code}</code>
                </pre>
            </section>
        );
    }

    const methods: { key: ClientMethod; label: string; audience: string }[] = [
        {
            key: 'mcp',
            label: 'MCP',
            audience: t('resources.onboarding.mcpAudience', 'Agent clients'),
        },
        {
            key: 'cli',
            label: 'CLI',
            audience: t('resources.onboarding.cliAudience', 'Terminal and scripts'),
        },
        {
            key: 'sdk',
            label: 'SDK',
            audience: t('resources.onboarding.sdkAudience', 'Application code'),
        },
    ];

    return (
        <div className="space-y-5">
            <header className={cardClass}>
                <span className="text-xs font-medium uppercase tracking-wide text-[#706f6c] dark:text-[#a1a1a0]">
                    {t('resources.onboarding.eyebrow', 'Your gateway is ready. Connect a client.')}
                </span>
                <h2 className="mt-1 text-lg font-medium">
                    {t('resources.onboarding.title', 'Bring your gateway to your apps and agents')}
                </h2>
                <p className="mt-1 text-sm text-[#706f6c] dark:text-[#a1a1a0]">
                    {t(
                        'resources.onboarding.description',
                        'Choose how you want to use this self-hosted gateway. Start with one action, then explore the services you have connected.',
                    )}
                </p>
                <ol className="mt-3 flex flex-wrap gap-x-5 gap-y-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                    {[
                        t('resources.onboarding.stepAddress', 'Confirm the gateway address'),
                        t('resources.onboarding.stepClient', 'Choose a client'),
                        t('resources.onboarding.stepAction', 'Run your first action'),
                    ].map((step, index) => (
                        <li key={step} className="flex items-center gap-1.5">
                            <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-black/10 text-[11px] dark:bg-white/15">
                                {index + 1}
                            </span>
                            {step}
                        </li>
                    ))}
                </ol>
            </header>

            <section className={cardClass} aria-labelledby="gateway-setup-title">
                <div className="flex items-start gap-3">
                    <StepNumber value={1} />
                    <div>
                        <h3 id="gateway-setup-title" className="text-base font-medium">
                            {t('resources.onboarding.prepare', 'Confirm your connection details')}
                        </h3>
                        <p className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t(
                                'resources.onboarding.prepareHelp',
                                'Set the address once. Every example below uses your gateway.',
                            )}
                        </p>
                    </div>
                </div>
                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                    <div>
                        <label htmlFor="client-gateway-url" className="mb-1 block text-sm font-medium">
                            {t('resources.onboarding.gatewayUrl', 'Your gateway base URL')}
                        </label>
                        <input
                            id="client-gateway-url"
                            type="url"
                            value={gatewayUrl}
                            onChange={(event) => setGatewayUrl(event.target.value)}
                            spellCheck={false}
                            autoComplete="off"
                            aria-invalid={!baseUrl}
                            aria-describedby="client-gateway-help"
                            className="w-full rounded-md border border-[#1b1b18]/15 bg-transparent px-2.5 py-1.5 text-sm dark:border-white/20"
                        />
                        <p id="client-gateway-help" className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t(
                                baseUrl ? 'resources.onboarding.gatewayHelp' : 'resources.onboarding.urlError',
                                baseUrl
                                    ? 'Use an address reachable from the client. Do not append /v1 or /mcp.'
                                    : 'Enter a full HTTP or HTTPS URL without credentials, query parameters, or a fragment.',
                            )}
                        </p>
                    </div>
                    <div>
                        <span className="mb-1 block text-sm font-medium">
                            {t('resources.onboarding.authLabel', 'Runtime authentication')}
                        </span>
                        <div className="inline-flex rounded-md border border-black/15 p-0.5 dark:border-white/20">
                            {[
                                { value: true, label: t('resources.onboarding.tokenAuth', 'Use a Runtime Token') },
                                { value: false, label: t('resources.onboarding.noAuth', 'Authentication is off') },
                            ].map((option) => (
                                <button
                                    key={String(option.value)}
                                    type="button"
                                    aria-pressed={authenticated === option.value}
                                    onClick={() => setAuthenticated(option.value)}
                                    className={`rounded px-2.5 py-1 text-xs ${
                                        authenticated === option.value
                                            ? 'bg-[#1b1b18] text-white dark:bg-[#EDEDEC] dark:text-[#1b1b18]'
                                            : 'text-[#706f6c] dark:text-[#a1a1a0]'
                                    }`}
                                >
                                    {option.label}
                                </button>
                            ))}
                        </div>
                        <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t(
                                'resources.onboarding.tokenHelp',
                                'Create a token, then replace <RUNTIME_TOKEN> in the examples. Tokens are never stored on this page.',
                            )}
                        </p>
                        {authenticated ? (
                            <Link
                                href={href('/console/access')}
                                target="_blank"
                                className="mt-2 inline-flex items-center gap-1 text-xs underline"
                            >
                                🔑 {t('resources.onboarding.createToken', 'Create a Runtime Token')} ↗
                            </Link>
                        ) : null}
                    </div>
                </div>
                <details className="mt-3 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                    <summary className="cursor-pointer font-medium">
                        {t('resources.onboarding.tokenDifferenceTitle', 'Which key do I need?')}
                    </summary>
                    <p className="mt-1">
                        {t(
                            'resources.onboarding.tokenDifference',
                            'A Runtime Token authorizes clients to call your gateway. An OOMOL Key enables hosted services inside the gateway. Provider credentials stay on the gateway.',
                        )}
                    </p>
                    <p className="mt-1">
                        {t(
                            'resources.onboarding.localhostHelp',
                            'localhost refers to the client’s own device. Use your server address when the gateway runs on another machine.',
                        )}
                    </p>
                </details>
            </section>

            <section className={cardClass} aria-labelledby="client-method-title">
                <div className="flex items-start gap-3">
                    <StepNumber value={2} />
                    <div>
                        <h3 id="client-method-title" className="text-base font-medium">
                            {t('resources.onboarding.clientTitle', 'Choose how you will use the gateway')}
                        </h3>
                        <p className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t(
                                'resources.onboarding.clientHelp',
                                'All three clients discover and execute the same actions. Pick the workflow that fits your client.',
                            )}
                        </p>
                    </div>
                </div>
                <div
                    role="tablist"
                    aria-label={t('resources.onboarding.clientTitle', 'Choose how you will use the gateway')}
                    className="mt-4 flex flex-wrap gap-2"
                >
                    {methods.map((item) => (
                        <button
                            key={item.key}
                            type="button"
                            role="tab"
                            aria-selected={method === item.key}
                            onClick={() => setMethod(item.key)}
                            className={`${tabClass} flex items-center gap-2 ${
                                method === item.key
                                    ? 'border-[#1b1b18] font-medium dark:border-white'
                                    : 'border-black/10 text-[#706f6c] dark:text-[#a1a1a0] dark:border-white/15'
                            }`}
                        >
                            {item.label}
                            <span className="text-xs font-normal">{item.audience}</span>
                        </button>
                    ))}
                </div>

                <div className="mt-4 grid gap-4 lg:grid-cols-2" role="tabpanel">
                    <div className="space-y-2 text-sm">
                        <span className="inline-block rounded bg-black/5 px-2 py-0.5 text-xs font-medium dark:bg-white/10">
                            {methodLabels[method]}
                        </span>
                        <h4 className="text-base font-medium">
                            {t(`resources.onboarding.${method}Title`, methodFallbackTitles[method])}
                        </h4>
                        <p className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t(`resources.onboarding.${method}Help`, 'Connect your client to this gateway.')}
                        </p>
                        <ol className="list-decimal space-y-1 pl-5 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {methodStepKeys[method].map((key) => (
                                <li key={key}>{t(`resources.onboarding.${key}`, key)}</li>
                            ))}
                        </ol>
                        {method === 'mcp' ? (
                            <code className="block overflow-x-auto rounded bg-black/5 px-2 py-1 text-xs dark:bg-white/10">
                                {exampleUrl}/mcp
                            </code>
                        ) : null}
                        <a
                            href={guideUrls[method]}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-block text-xs underline"
                        >
                            {t('resources.onboarding.fullGuide', 'Read the complete guide')} ↗
                        </a>
                    </div>
                    <div className="space-y-3">
                        {method === 'cli' || (method === 'sdk' && authenticated) ? (
                            <PlatformToggle
                                value={platform}
                                onChange={setPlatform}
                                label={t('resources.onboarding.platform', 'Client operating system')}
                            />
                        ) : null}
                        {method === 'mcp'
                            ? [
                                  snippet(
                                      'mcp-config',
                                      t('resources.onboarding.configure', 'Connect to your gateway'),
                                      buildMcpClientConfig(exampleUrl, authenticated),
                                      !baseUrl,
                                  ),
                                  snippet(
                                      'mcp-action',
                                      t('resources.onboarding.firstAction', `Try ${exampleAction}`),
                                      mcpFirstAction,
                                      !baseUrl,
                                  ),
                              ]
                            : null}
                        {method === 'cli'
                            ? [
                                  snippet(
                                      'cli-install',
                                      t('resources.onboarding.install', 'Install the client'),
                                      cliInstallCode,
                                  ),
                                  snippet(
                                      'cli-config',
                                      t('resources.onboarding.configure', 'Connect to your gateway'),
                                      cliSetupCode,
                                      !baseUrl,
                                  ),
                                  snippet(
                                      'cli-action',
                                      t('resources.onboarding.firstAction', `Try ${exampleAction}`),
                                      cliFirstActionCode,
                                      !baseUrl,
                                  ),
                              ]
                            : null}
                        {method === 'sdk'
                            ? [
                                  snippet(
                                      'sdk-install',
                                      t('resources.onboarding.install', 'Install the client'),
                                      'npm install @oomol-lab/connector',
                                  ),
                                  authenticated
                                      ? snippet(
                                            'sdk-token',
                                            t(
                                                'resources.onboarding.tokenEnv',
                                                'Runtime Token in your application environment',
                                            ),
                                            sdkTokenEnvCode,
                                        )
                                      : null,
                                  snippet(
                                      'sdk-code',
                                      t('resources.onboarding.firstAction', `Try ${exampleAction}`),
                                      sdkCode,
                                      !baseUrl,
                                  ),
                                  <p key="sdk-run-help" className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                      {t(
                                          'resources.onboarding.sdkRunHelp',
                                          'Save the code above as client.mjs, then run it from the same terminal.',
                                      )}
                                  </p>,
                                  snippet(
                                      'sdk-run',
                                      t('resources.onboarding.runExample', 'Run the example'),
                                      'node client.mjs',
                                      !baseUrl,
                                  ),
                              ]
                            : null}
                    </div>
                </div>
            </section>

            <section className={cardClass} aria-labelledby="onboarding-next-title">
                <div className="flex items-start gap-3">
                    <StepNumber value={3} />
                    <div>
                        <h3 id="onboarding-next-title" className="text-base font-medium">
                            {t('resources.onboarding.nextTitle', 'Ready for your own workflow?')}
                        </h3>
                        <p className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t(
                                'resources.onboarding.nextHelp',
                                'Hacker News needs no provider credentials. Next, choose one of your connected services. Every action has CLI and SDK examples.',
                            )}
                        </p>
                    </div>
                </div>
                <div className="mt-3 flex flex-wrap gap-2">
                    <Link
                        href={href('/console/actions')}
                        className="rounded-md bg-[#1b1b18] px-3 py-1.5 text-sm text-white dark:bg-[#EDEDEC] dark:text-[#1b1b18]"
                    >
                        {t('resources.onboarding.browseActions', 'Explore actions')} →
                    </Link>
                    <Link
                        href={`${href('/console/actions')}&action=${encodeURIComponent(exampleAction)}`}
                        className="rounded-md border border-black/15 px-3 py-1.5 text-sm dark:border-white/20"
                    >
                        {t('resources.onboarding.actionDetails', 'View this action')}
                    </Link>
                </div>
            </section>

            <section aria-labelledby="onboarding-references-title">
                <h3
                    id="onboarding-references-title"
                    className="mb-2 text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]"
                >
                    {t('resources.onboarding.moreTitle', 'Protocol references')}
                </h3>
                <div className="grid gap-3 sm:grid-cols-2">
                    <DocCard
                        title={t('resources.apiReference.title', 'API Reference')}
                        description={t('resources.apiReference.description', 'Browse the runtime routes and examples.')}
                        href="/docs"
                    />
                    <DocCard
                        title={t('resources.openapi.title', 'OpenAPI JSON')}
                        description={t(
                            'resources.openapi.description',
                            'Use the generated spec from scripts or tool importers.',
                        )}
                        href="/openapi.json"
                    />
                </div>
            </section>

            <details className={cardClass}>
                <summary className="cursor-pointer text-sm font-medium">
                    {t('resources.files.title', 'Stored files')} ({files.length})
                </summary>
                {files.length === 0 ? (
                    <p className="mt-2 text-sm text-[#706f6c] dark:text-[#a1a1a0]">
                        {t('common.empty', 'Nothing here yet.')}
                    </p>
                ) : (
                    <div className="mt-3 overflow-x-auto">
                        <table className="w-full text-sm">
                            <thead>
                                <tr>
                                    <th scope="col" className={thClass}>
                                        Filename
                                    </th>
                                    <th scope="col" className={thClass}>
                                        Path
                                    </th>
                                    <th scope="col" className={thClass}>
                                        MIME
                                    </th>
                                    <th scope="col" className={thClass}>
                                        Size
                                    </th>
                                    <th scope="col" className={thClass}>
                                        Status
                                    </th>
                                </tr>
                            </thead>
                            <tbody>
                                {files.map((file) => (
                                    <tr key={file.id}>
                                        <td className={tdClass}>{file.filename}</td>
                                        <td className={tdClass}>
                                            <code>{file.path}</code>
                                        </td>
                                        <td className={tdClass}>{file.mime ?? '—'}</td>
                                        <td className={tdClass}>{file.size}</td>
                                        <td className={tdClass}>{file.status}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}
            </details>
        </div>
    );
}

function StepNumber({ value }: { value: number }): ReactNode {
    return (
        <span className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-[#1b1b18] text-xs text-white dark:bg-[#EDEDEC] dark:text-[#1b1b18]">
            {value}
        </span>
    );
}

function PlatformToggle({
    value,
    onChange,
    label,
}: {
    value: Platform;
    onChange: (value: Platform) => void;
    label: string;
}): ReactNode {
    return (
        <div>
            <span className="mb-1 block text-xs font-medium text-[#706f6c] dark:text-[#a1a1a0]">{label}</span>
            <div className="inline-flex rounded-md border border-black/15 p-0.5 dark:border-white/20">
                {(['unix', 'windows'] as const).map((option) => (
                    <button
                        key={option}
                        type="button"
                        aria-pressed={value === option}
                        onClick={() => onChange(option)}
                        className={`rounded px-2.5 py-1 text-xs ${
                            value === option
                                ? 'bg-[#1b1b18] text-white dark:bg-[#EDEDEC] dark:text-[#1b1b18]'
                                : 'text-[#706f6c] dark:text-[#a1a1a0]'
                        }`}
                    >
                        {option === 'unix' ? 'macOS / Linux' : 'Windows PowerShell'}
                    </button>
                ))}
            </div>
        </div>
    );
}

function DocCard({ title, description, href }: { title: string; description: string; href: string }): ReactNode {
    return (
        <a
            href={href}
            target="_blank"
            rel="noreferrer"
            className={`${cardClass} flex items-start justify-between gap-2 hover:border-black/30 dark:hover:border-white/35`}
        >
            <div>
                <strong className="text-sm font-medium">{title}</strong>
                <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">{description}</p>
            </div>
            <span aria-hidden="true">↗</span>
        </a>
    );
}
