// Reproducible pure api_key provider inventory (issue #69).
//
// Reads the reference provider definitions read-only. Without --apps it copies
// _reference/{src,scripts,package.json} to a temp directory, symlinks the
// installed node_modules, runs the upstream catalog generator, and parses the
// generated catalog/apps/<service>.json files for exact action counts.
//
// Usage:
//   node scripts/api-key-inventory.mjs            # regenerate docs/api-key-inventory.{md,json}
//   node scripts/api-key-inventory.mjs --check    # fail if checked-in docs differ from _reference
//   node scripts/api-key-inventory.mjs --apps <generated catalog/apps directory>
//   node scripts/api-key-inventory.mjs --reference <_reference dir> --node-modules <dir>

import { spawnSync } from 'node:child_process';
import { cp, mkdtemp, mkdir, readdir, readFile, realpath, rm, symlink, writeFile } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const defaultReference = join(repoRoot, '_reference');

export const CATEGORIES = [
    'authorization_bearer',
    'authorization_header',
    'custom_header',
    'query_parameter',
    'basic_auth',
    'request_body',
    'custom_auth',
];

export const CATEGORY_LABELS = {
    authorization_bearer: 'Authorization: Bearer',
    authorization_header: 'Authorization: custom scheme / raw key',
    custom_header: 'Custom header(s)',
    query_parameter: 'Query parameter',
    basic_auth: 'HTTP Basic',
    request_body: 'Request body',
    custom_auth: 'Custom auth (signing / token exchange / path)',
};

const SPECIAL_NEED_DESCRIPTIONS = {
    transit_file_input: 'Action input uses the local transit-file upload API (`s.transitFile`).',
    local_file_staging: 'Runtime reads or writes local temp files (`node:fs`) while uploading/downloading.',
    multipart_form_data: 'Runtime sends multipart/form-data (`FormData`).',
    binary_bytes_handling: 'Runtime calls `.arrayBuffer()` to handle non-JSON or binary bytes.',
    request_signing: 'Authentication includes request signing, HMAC, MD5/SHA or HTTP Digest.',
    multi_step_auth: 'Authentication performs a login/token exchange before the provider API call.',
    path_embedded_credential: 'The API key is embedded in a URL path segment.',
    private_network_egress: 'Runtime enables `allowPrivateNetwork` (self-hosted or private-network targets).',
    extra_credential_fields: 'Catalog auth declares extra credential fields beyond the api_key.',
    catalog_triggers: 'Catalog includes triggers; trigger portability needs a separate decision.',
};

// Only requested pilots are allowed to claim priority 1. Each must be a
// proxy-injected provider with no extra fields, triggers, or special needs.
const PILOTS = [
    {
        service: 'accuweather',
        rationale:
            'Bearer Authorization proxy; read-only forecast actions; no extra credential fields, triggers, or special requirements.',
    },
    {
        service: 'abuseipdb',
        rationale: 'Single custom header (`Key`); read-only IP reputation actions; no extra credential fields.',
    },
    {
        service: 'abstract',
        rationale: 'Single query parameter (`api_key`); gives the smallest end-to-end query-auth slice.',
    },
    {
        service: 'chartmogul',
        rationale:
            'HTTP Basic with the API key as username and an empty password (`api_key_basic` suffix `:`); read-only JSON actions.',
    },
    {
        service: 'api2pdf',
        rationale:
            'Raw API key in the `Authorization` header (no scheme); returns JSON with a temporary `pdfUrl` (no binary transit).',
    },
];
const PILOT_RANK = new Map(PILOTS.map((pilot, index) => [pilot.service, index + 1]));

// Proxy providers whose primary proxy auth needs an extra note or carries a
// special auth mechanism outside the auth object itself.
const PROXY_NOTES = {
    baidu_maps: {
        suffix: ' (optional MD5 SN signature when the `sk` extra field is configured)',
        flags: { signing: true },
    },
    framejet: {
        suffix: ' (API actions; `create_signed_url` uses an HMAC-SHA256 signed capture URL)',
        flags: { signing: true },
    },
};

// Inline/executor-manual injection classifications. The definition.ts auth
// block only declares credential fields; these entries were derived from the
// runtime/executor source (and catalog descriptions as a cross-check).
const INLINE_OVERRIDES = {
    adyntel: {
        category: 'request_body',
        detail: 'JSON body field api_key=<apiKey> (plus required email field)',
        bodyFields: ['api_key'],
    },
    airmeet: {
        category: 'custom_auth',
        detail: 'POST /auth exchange (apiKey + secretKey) -> x-airmeet-access-token header',
        headerNames: ['x-airmeet-access-token'],
        flags: { multiStep: true },
    },
    algolia: {
        category: 'custom_header',
        detail: 'x-algolia-api-key: <apiKey>; x-algolia-application-id: <applicationId>',
        headerNames: ['x-algolia-api-key', 'x-algolia-application-id'],
    },
    appdrag: {
        category: 'query_parameter',
        detail: 'query APIKey=<apiKey>',
        queryParameterNames: ['APIKey'],
    },
    arcgis_online: {
        category: 'custom_header',
        detail: 'X-Esri-Authorization: Bearer <apiKey>',
        headerNames: ['X-Esri-Authorization'],
    },
    autoblogger: {
        category: 'request_body',
        detail: 'JSON body field api_key=<apiKey> (plus required dashboardEmail field)',
        bodyFields: ['api_key'],
    },
    bainiu: {
        category: 'custom_auth',
        detail: 'Authorization: uppercase MD5 signature over clientId-timestamp-clientKey; multipart FormData request',
        headerNames: ['Authorization'],
        flags: { signing: true },
    },
    bark: {
        category: 'request_body',
        detail: 'JSON body field device_key=<apiKey> (optional baseUrl extra field)',
        bodyFields: ['device_key'],
    },
    benchmark_email: {
        category: 'query_parameter',
        detail: 'query token=<apiKey> (required baseUrl extra field)',
        queryParameterNames: ['token'],
    },
    bestbuy: {
        category: 'query_parameter',
        detail: 'query apiKey=<apiKey>',
        queryParameterNames: ['apiKey'],
    },
    blaze_meter_functional: {
        category: 'basic_auth',
        detail: 'Authorization: Basic base64(<apiKeyId>:<apiKey>) via shared BlazeMeter proxy executor',
        headerNames: ['Authorization'],
    },
    blaze_meter_performance: {
        category: 'basic_auth',
        detail: 'Authorization: Basic base64(<apiKeyId>:<apiKey>) via shared BlazeMeter proxy executor',
        headerNames: ['Authorization'],
    },
    blaze_meter_service_virtualization: {
        category: 'basic_auth',
        detail: 'Authorization: Basic base64(<apiKeyId>:<apiKey>) via shared BlazeMeter proxy executor',
        headerNames: ['Authorization'],
    },
    bluesky: {
        category: 'custom_auth',
        detail: 'POST createSession exchange -> Authorization: Bearer <accessJwt>',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    buildium: {
        category: 'custom_header',
        detail: 'x-buildium-client-id: <clientId>; x-buildium-client-secret: <apiKey>',
        headerNames: ['x-buildium-client-id', 'x-buildium-client-secret'],
    },
    canny: {
        category: 'request_body',
        detail: 'JSON body field apiKey=<apiKey>',
        bodyFields: ['apiKey'],
    },
    cin7_core: {
        category: 'custom_header',
        detail: 'api-auth-accountid: <accountId>; api-auth-applicationkey: <apiKey>',
        headerNames: ['api-auth-accountid', 'api-auth-applicationkey'],
    },
    classmarker: {
        category: 'custom_auth',
        detail: 'query api_key=<apiKey> + signature=SHA-256(apiKey+apiSecret+timestamp) + timestamp (required apiSecret)',
        queryParameterNames: ['api_key', 'signature', 'timestamp'],
        flags: { signing: true },
    },
    contentstack_content_delivery: {
        category: 'custom_header',
        detail: 'api_key: <apiKey>; access_token: <deliveryToken> (optional branch header)',
        headerNames: ['api_key', 'access_token', 'branch'],
    },
    dandelion: {
        category: 'request_body',
        detail: 'form body field token=<apiKey>',
        bodyFields: ['token'],
    },
    diffy: {
        category: 'custom_auth',
        detail: 'token exchange -> Authorization: Bearer <token>',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    dingtalk_bot: {
        category: 'custom_auth',
        detail: 'webhook query access_token=<apiKey>; optional timestamp + sign=HMAC-SHA256(signingSecret)',
        queryParameterNames: ['access_token', 'timestamp', 'sign'],
        flags: { signing: true },
    },
    docker_hub: {
        category: 'custom_auth',
        detail: 'POST /v2/users/login exchange -> Authorization: Bearer <JWT>',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    docmosis: {
        category: 'request_body',
        detail: 'JSON body field accessKey=<apiKey>; GET requests use query accessKey=<apiKey> (required apiBaseUrl)',
        bodyFields: ['accessKey'],
        queryParameterNames: ['accessKey'],
    },
    erpnext: {
        category: 'authorization_header',
        detail: 'Authorization: token <apiKey>:<apiSecret> (required baseUrl, apiSecret)',
        headerNames: ['Authorization'],
    },
    expofp: {
        category: 'request_body',
        detail: 'JSON body field token=<apiKey>',
        bodyFields: ['token'],
    },
    feishu_custom_bot: {
        category: 'custom_auth',
        detail: 'webhook path token /open-apis/bot/v2/hook/<apiKey>; optional timestamp + sign=HMAC-SHA256(signingSecret)',
        flags: { signing: true, pathEmbedded: true },
    },
    finerworks: {
        category: 'custom_header',
        detail: 'web_api_key: <apiKey>; app_key: <appKey>',
        headerNames: ['web_api_key', 'app_key'],
    },
    formaloo: {
        category: 'custom_auth',
        detail: 'POST /oauth2/authorization-token/ exchange (Basic apiSecret + x-api-key) -> Authorization: JWT <token> + x-api-key',
        headerNames: ['Authorization', 'x-api-key'],
        flags: { multiStep: true },
    },
    fraudlabspro: {
        category: 'request_body',
        detail: 'POST JSON body field key=<apiKey>; GET requests use query key=<apiKey>',
        bodyFields: ['key'],
        queryParameterNames: ['key'],
    },
    gangtise: {
        category: 'custom_auth',
        detail: 'login session exchange -> Authorization header session token',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    gildata: {
        category: 'query_parameter',
        detail: 'query token=<apiKey>',
        queryParameterNames: ['token'],
    },
    google_maps: {
        category: 'custom_header',
        detail: 'x-goog-api-key: <apiKey> by default; some actions use query key=<apiKey>',
        headerNames: ['x-goog-api-key'],
        queryParameterNames: ['key'],
    },
    habitica: {
        category: 'custom_header',
        detail: 'x-api-key: <apiKey>; x-api-user: <userId>; x-client: <xClient>',
        headerNames: ['x-api-key', 'x-api-user', 'x-client'],
    },
    higgsfield_ai: {
        category: 'authorization_header',
        detail: 'Authorization: Key <apiKey>:<apiSecret> (required apiSecret)',
        headerNames: ['Authorization'],
    },
    hithink_finance: {
        category: 'custom_header',
        detail: 'x-api-key: <apiKey>',
        headerNames: ['x-api-key'],
    },
    hrmos_kintai: {
        category: 'custom_auth',
        detail: 'POST authenticate exchange -> Authorization: Token <token> (required companyUrl)',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    ipinfo_io: {
        category: 'authorization_bearer',
        detail: 'Authorization: Bearer <apiKey>; legacy endpoints use query token=<apiKey>',
        headerNames: ['Authorization'],
        queryParameterNames: ['token'],
    },
    ipqualityscore: {
        category: 'custom_auth',
        detail: 'API key embedded in URL path /api/json/<family>/<apiKey>/<value>',
        flags: { pathEmbedded: true },
    },
    jumpcloud: {
        category: 'custom_header',
        detail: 'x-api-key: <apiKey>; optional x-org-id: <orgId>',
        headerNames: ['x-api-key', 'x-org-id'],
    },
    junglescout: {
        category: 'authorization_header',
        detail: 'Authorization: <keyName>:<apiKey> (raw pair, no scheme; required keyName)',
        headerNames: ['Authorization'],
    },
    klaviyo: {
        category: 'authorization_header',
        detail: 'Authorization: Klaviyo-API-Key <apiKey>',
        headerNames: ['Authorization'],
    },
    kraken_io: {
        category: 'request_body',
        detail: 'JSON body auth.api_key=<apiKey> + auth.api_secret=<apiSecret> (required apiSecret)',
        bodyFields: ['auth.api_key', 'auth.api_secret'],
    },
    kuaidi100: {
        category: 'query_parameter',
        detail: 'query key=<apiKey>',
        queryParameterNames: ['key'],
    },
    linguapop: {
        category: 'request_body',
        detail: 'JSON body field apiKey=<apiKey>',
        bodyFields: ['apiKey'],
    },
    listmonk: {
        category: 'authorization_header',
        detail: 'Authorization: token <apiUser>:<apiKey> (required apiUser extra field)',
        headerNames: ['Authorization'],
    },
    livespace: {
        category: 'custom_auth',
        detail: 'query _api_key=<apiKey> + _api_sha=SHA-1(apiKey+token+apiSecret) handshake (required apiSecret, subdomain)',
        queryParameterNames: ['_api_key', '_api_sha'],
        flags: { signing: true },
    },
    moneyforward_mcp: {
        category: 'custom_header',
        detail: 'mf-api-key: <apiKey>',
        headerNames: ['mf-api-key'],
    },
    mongo_db_atlas_administration: {
        category: 'custom_auth',
        detail: 'Authorization: Digest (buildDigestAuthorization; required privateKey)',
        headerNames: ['Authorization'],
        flags: { signing: true },
    },
    msg91: {
        category: 'custom_header',
        detail: 'authkey: <apiKey> header; some endpoints use query authkey=<apiKey>',
        headerNames: ['authkey'],
        queryParameterNames: ['authkey'],
    },
    northbeam: {
        category: 'authorization_header',
        detail: 'Authorization: <apiKey> (raw) + data-client-id: <clientId>',
        headerNames: ['Authorization', 'data-client-id'],
    },
    oksign: {
        category: 'custom_header',
        detail: 'x-oksign-authorization: <accountNumber>;<authorizationToken>;<organizationalToken>',
        headerNames: ['x-oksign-authorization'],
    },
    pi_hole: {
        category: 'custom_auth',
        detail: 'POST /api/auth session exchange -> x-ftl-sid header (required baseUrl)',
        headerNames: ['x-ftl-sid'],
        flags: { multiStep: true },
    },
    poper: {
        category: 'request_body',
        detail: 'form body field api_key=<apiKey>',
        bodyFields: ['api_key'],
    },
    prerender: {
        category: 'request_body',
        detail: 'JSON body field prerenderToken=<apiKey>; cache-clear-status action embeds <apiKey> in URL path',
        bodyFields: ['prerenderToken'],
        flags: { pathEmbedded: true },
    },
    pushover: {
        category: 'request_body',
        detail: 'form body field token=<apiKey> (optional teamToken; transit file attachment supported)',
        bodyFields: ['token'],
    },
    rollbar: {
        category: 'custom_header',
        detail: 'X-Rollbar-Access-Token: <apiKey>',
        headerNames: ['X-Rollbar-Access-Token'],
    },
    seatable: {
        category: 'custom_auth',
        detail: 'token exchange -> Authorization: Bearer <token> (required serverUrl)',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    segment: {
        category: 'request_body',
        detail: 'JSON body field writeKey=<apiKey>',
        bodyFields: ['writeKey'],
    },
    sendmator: {
        category: 'custom_header',
        detail: 'x-api-key: <apiKey>; optional x-team-id: <teamId>',
        headerNames: ['x-api-key', 'x-team-id'],
    },
    sendspark: {
        category: 'custom_header',
        detail: 'x-api-key: <apiKey>; x-api-secret: <userApiSecret>',
        headerNames: ['x-api-key', 'x-api-secret'],
    },
    shippo: {
        category: 'authorization_header',
        detail: 'Authorization: ShippoToken <apiKey>',
        headerNames: ['Authorization'],
    },
    simplybook_me: {
        category: 'custom_auth',
        detail: 'POST /login exchange -> X-Company-Login + X-Token session headers',
        headerNames: ['X-Company-Login', 'X-Token'],
        flags: { multiStep: true },
    },
    speak_ai: {
        category: 'custom_auth',
        detail: 'x-speakai-key exchange -> x-speakai-key + x-access-token headers',
        headerNames: ['x-speakai-key', 'x-access-token'],
        flags: { multiStep: true },
    },
    tanium: {
        category: 'custom_header',
        detail: 'session: <apiKey> (required gatewayUrl)',
        headerNames: ['session'],
    },
    telegram: {
        category: 'custom_auth',
        detail: 'API key embedded in URL path /bot<apiKey>/<method>',
        flags: { pathEmbedded: true },
    },
    tendata: {
        category: 'custom_auth',
        detail: 'token exchange -> Authorization: Bearer <accessToken>',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    timem_space: {
        category: 'custom_header',
        detail: 'X-API-Key: <apiKey>',
        headerNames: ['X-API-Key'],
    },
    tomba: {
        category: 'custom_header',
        detail: 'x-tomba-key: <apiKey>; x-tomba-secret: <apiSecret>',
        headerNames: ['x-tomba-key', 'x-tomba-secret'],
    },
    tushare: {
        category: 'request_body',
        detail: 'JSON body field token=<apiKey>',
        bodyFields: ['token'],
    },
    uploadcare: {
        category: 'custom_auth',
        detail: 'Authorization: Uploadcare <publicKey>:<HMAC-SHA1 signature> + Date header (required publicKey)',
        headerNames: ['Authorization', 'Date'],
        flags: { signing: true },
    },
    uptimerobot: {
        category: 'request_body',
        detail: 'form body field api_key=<apiKey>',
        bodyFields: ['api_key'],
    },
    vtex: {
        category: 'custom_header',
        detail: 'x-vtex-api-appkey: <apiKey>; x-vtex-api-apptoken: <appToken> (required accountName)',
        headerNames: ['x-vtex-api-appkey', 'x-vtex-api-apptoken'],
    },
    wachete: {
        category: 'custom_auth',
        detail: 'token exchange -> Authorization: Bearer <token> (required userId)',
        headerNames: ['Authorization'],
        flags: { multiStep: true },
    },
    wbiztool: {
        category: 'request_body',
        detail: 'JSON body field api_key=<apiKey> (required clientId)',
        bodyFields: ['api_key'],
    },
    workiz: {
        category: 'custom_auth',
        detail: 'API key embedded in URL path /<apiKey>/<endpoint>',
        flags: { pathEmbedded: true },
    },
    wp_maps: {
        category: 'query_parameter',
        detail: 'query access_token=<apiKey> + client_id=<clientId>',
        queryParameterNames: ['access_token', 'client_id'],
    },
    z_api: {
        category: 'custom_header',
        detail: 'client-token: <apiKey>; instance URL path carries instanceId and instanceToken',
        headerNames: ['client-token'],
    },
    zorus: {
        category: 'authorization_header',
        detail: 'Authorization: Impersonation <apiKey>',
        headerNames: ['Authorization'],
    },
    zyhub: {
        category: 'custom_header',
        detail: 'X-Auth-Token: <apiKey>',
        headerNames: ['X-Auth-Token'],
    },
};

// ---------------------------------------------------------------------------
// Small JS source scanner helpers (strings, comments, balanced braces).

function skipQuoted(text, start, quote) {
    let i = start + 1;
    while (i < text.length) {
        if (text[i] === '\\') {
            i += 2;
            continue;
        }
        if (text[i] === quote) return i + 1;
        i += 1;
    }
    return text.length;
}

function skipTemplate(text, start) {
    let i = start + 1;
    while (i < text.length) {
        if (text[i] === '\\') {
            i += 2;
            continue;
        }
        if (text[i] === '`') return i + 1;
        if (text[i] === '$' && text[i + 1] === '{') {
            i = findClosing(text, i + 1) ?? text.length;
            continue;
        }
        i += 1;
    }
    return text.length;
}

function skipComment(text, start) {
    if (text[start] === '/' && text[start + 1] === '/') {
        const end = text.indexOf('\n', start + 2);
        return end < 0 ? text.length : end + 1;
    }
    if (text[start] === '/' && text[start + 1] === '*') {
        const end = text.indexOf('*/', start + 2);
        return end < 0 ? text.length : end + 2;
    }
    return null;
}

function findClosing(text, openIndex) {
    const open = text[openIndex];
    const close = { '{': '}', '[': ']', '(': ')' }[open];
    if (!close) return null;
    let depth = 0;
    let i = openIndex;
    while (i < text.length) {
        const c = text[i];
        if (c === '"' || c === "'") {
            i = skipQuoted(text, i, c);
            continue;
        }
        if (c === '`') {
            i = skipTemplate(text, i);
            continue;
        }
        if (c === '/' && (text[i + 1] === '/' || text[i + 1] === '*')) {
            i = skipComment(text, i);
            continue;
        }
        if (c === open) depth += 1;
        else if (c === close) {
            depth -= 1;
            if (depth === 0) return i + 1;
        }
        i += 1;
    }
    return null;
}

export function stripComments(text) {
    let out = '';
    let i = 0;
    while (i < text.length) {
        const c = text[i];
        if (c === '"' || c === "'") {
            const end = skipQuoted(text, i, c);
            out += text.slice(i, end);
            i = end;
            continue;
        }
        if (c === '`') {
            const end = skipTemplate(text, i);
            out += text.slice(i, end);
            i = end;
            continue;
        }
        if (c === '/' && (text[i + 1] === '/' || text[i + 1] === '*')) {
            i = skipComment(text, i);
            continue;
        }
        out += c;
        i += 1;
    }
    return out;
}

function parseStringLiteral(text, start) {
    const quote = text[start];
    if (quote === '`') {
        const end = skipTemplate(text, start);
        const raw = text.slice(start, end);
        if (!raw.includes('${')) return { value: raw.slice(1, -1), next: end };
        return { value: raw, next: end };
    }
    let value = '';
    let i = start + 1;
    while (i < text.length) {
        const c = text[i];
        if (c === '\\') {
            const n = text[i + 1];
            value += n === 'n' ? '\n' : n === 't' ? '\t' : (n ?? '');
            i += 2;
            continue;
        }
        if (c === quote) return { value, next: i + 1 };
        value += c;
        i += 1;
    }
    return { value, next: i };
}

function skipWhitespaceAndComments(text, start) {
    let i = start;
    while (i < text.length) {
        if (/\s/.test(text[i])) {
            i += 1;
            continue;
        }
        if (text[i] === '/' && (text[i + 1] === '/' || text[i + 1] === '*')) {
            i = skipComment(text, i);
            continue;
        }
        break;
    }
    return i;
}

function skipValue(text, start) {
    const i = skipWhitespaceAndComments(text, start);
    if (i >= text.length) return i;
    if (text[i] === '"' || text[i] === "'" || text[i] === '`') {
        return text[i] === '`' ? skipTemplate(text, i) : skipQuoted(text, i, text[i]);
    }
    if (text[i] === '{' || text[i] === '[' || text[i] === '(') {
        return findClosing(text, i) ?? text.length;
    }
    let j = i;
    while (j < text.length && !/[,}\]\n]/.test(text[j])) j += 1;
    return j;
}

function parseValue(text, start) {
    const i = skipWhitespaceAndComments(text, start);
    const c = text[i];
    if (c === '"' || c === "'" || c === '`') {
        const { value, next } = parseStringLiteral(text, i);
        return { value, next };
    }
    if (c === '{') {
        const end = findClosing(text, i);
        return { value: parseObjectLiteral(text.slice(i, end), text, i), next: end };
    }
    if (c === '[') {
        const end = findClosing(text, i);
        return { value: parseArrayLiteral(text.slice(i, end)), next: end };
    }
    let j = i;
    while (j < text.length && !/[,}\]\s]/.test(text[j])) j += 1;
    const token = text.slice(i, j);
    if (token === 'true') return { value: true, next: j };
    if (token === 'false') return { value: false, next: j };
    if (token === 'null') return { value: null, next: j };
    if (/^-?\d+(\.\d+)?$/.test(token)) return { value: Number(token), next: j };
    if (/^[A-Za-z_$][\w$]*$/.test(token)) return { value: { __identifier: token }, next: j };
    return { value: undefined, next: j };
}

function parseArrayLiteral(slice) {
    const out = [];
    let i = 1;
    while (i < slice.length - 1) {
        i = skipWhitespaceAndComments(slice, i);
        if (slice[i] === ',') {
            i += 1;
            continue;
        }
        if (i >= slice.length - 1) break;
        if (slice[i] === '{') {
            const end = findClosing(slice, i);
            out.push(parseObjectLiteral(slice.slice(i, end)));
            i = end;
        } else {
            const parsed = parseValue(slice, i);
            out.push(parsed.value);
            i = parsed.next;
        }
        i = skipWhitespaceAndComments(slice, i);
        if (slice[i] === ',') i += 1;
    }
    return out;
}

function parseObjectLiteral(slice) {
    const out = {};
    let i = 1;
    while (i < slice.length - 1) {
        i = skipWhitespaceAndComments(slice, i);
        if (slice[i] === ',') {
            i += 1;
            continue;
        }
        if (i >= slice.length - 1) break;
        if (slice[i] === '.' && slice[i + 1] === '.' && slice[i + 2] === '.') {
            i = skipValue(slice, i + 3);
            i = skipWhitespaceAndComments(slice, i);
            if (slice[i] === ',') i += 1;
            continue;
        }
        let key;
        if (slice[i] === '"' || slice[i] === "'") {
            const parsed = parseStringLiteral(slice, i);
            key = parsed.value;
            i = parsed.next;
        } else {
            const m = /^[A-Za-z_$][\w$]*/.exec(slice.slice(i));
            if (!m) {
                i += 1;
                continue;
            }
            key = m[0];
            i += m[0].length;
        }
        i = skipWhitespaceAndComments(slice, i);
        if (slice[i] === '(' || slice[i] === '<') {
            // Method shorthand: skip parameters and body.
            while (i < slice.length && slice[i] !== '{') i += 1;
            if (slice[i] === '{') i = findClosing(slice, i) ?? slice.length;
            continue;
        }
        if (slice[i] !== ':') {
            // Shorthand property or unsupported syntax; skip to next comma.
            i = skipValue(slice, i);
            i = skipWhitespaceAndComments(slice, i);
            if (slice[i] === ',') i += 1;
            continue;
        }
        i += 1;
        const afterColon = skipWhitespaceAndComments(slice, i);
        if (/^(async\s+)?function\b/.test(slice.slice(afterColon))) {
            // Function-valued property: skip its body.
            let j = i;
            while (j < slice.length && slice[j] !== '{') j += 1;
            if (slice[j] === '{') j = findClosing(slice, j) ?? slice.length;
            out[key] = undefined;
            i = j;
            i = skipWhitespaceAndComments(slice, i);
            if (slice[i] === ',') i += 1;
            continue;
        }
        const valueStart = skipWhitespaceAndComments(slice, i);
        if (/^(async\s*)?\(/.test(slice.slice(valueStart, valueStart + 20))) {
            // Method shorthand with async or computed prefix.
            let j = valueStart;
            const paren = slice.indexOf('(', j);
            const afterParen = findClosing(slice, paren) ?? slice.length;
            j = skipWhitespaceAndComments(slice, afterParen);
            if (slice[j] === '=' && slice[j + 1] === '>') {
                j = skipValue(slice, j + 2);
            } else if (slice[j] === '{') {
                j = findClosing(slice, j) ?? slice.length;
            }
            out[key] = undefined;
            i = j;
            i = skipWhitespaceAndComments(slice, i);
            if (slice[i] === ',') i += 1;
            continue;
        }
        const parsed = parseValue(slice, i);
        out[key] = parsed.value;
        i = parsed.next;
        i = skipWhitespaceAndComments(slice, i);
        if (slice[i] === ',') i += 1;
    }
    return out;
}

function resolveConstants(value, source) {
    if (Array.isArray(value)) return value.map((item) => resolveConstants(item, source));
    if (value && typeof value === 'object') {
        if (Object.keys(value).length === 1 && typeof value.__identifier === 'string') {
            const name = value.__identifier;
            const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
            const m =
                new RegExp(`(?:export\\s+)?const\\s+${escaped}\\s*(?::\\s*[^=]+)?=\\s*(["'\`])([^"'\`]+)\\1`).exec(
                    source,
                ) || new RegExp(`(?:export\\s+)?const\\s+${escaped}\\s*=\\s*(["'])([^"']+)\\1`).exec(source);
            if (m) return m[2];
            return name;
        }
        const out = {};
        for (const [key, item] of Object.entries(value)) out[key] = resolveConstants(item, source);
        return out;
    }
    return value;
}

export function extractProxyAuth(source, extraSource = '') {
    const call = source.indexOf('defineProviderProxy(');
    if (call < 0) return null;
    const open = source.indexOf('{', call);
    if (open < 0) return null;
    const end = findClosing(source, open);
    if (!end) return null;
    const objectText = source.slice(open, end);
    // Find top-level auth property in the proxy object.
    let i = 1;
    while (i < objectText.length - 1) {
        i = skipWhitespaceAndComments(objectText, i);
        if (objectText[i] === ',') {
            i += 1;
            continue;
        }
        if (/^[A-Za-z_$][\w$]*/.test(objectText.slice(i)) && /^auth\s*:/.test(objectText.slice(i))) {
            const colon = objectText.indexOf(':', i);
            const valueStart = skipWhitespaceAndComments(objectText, colon + 1);
            if (objectText[valueStart] === '{') {
                const valueEnd = findClosing(objectText, valueStart);
                const raw = parseObjectLiteral(objectText.slice(valueStart, valueEnd));
                return resolveConstants(raw, `${source}\n${extraSource}`);
            }
        }
        // Skip this property key/value.
        const m = /^[A-Za-z_$][\w$]*/.exec(objectText.slice(i));
        if (m) {
            i += m[0].length;
            i = skipWhitespaceAndComments(objectText, i);
            if (objectText[i] === '(') {
                // method shorthand
                const parenEnd = findClosing(objectText, i) ?? objectText.length;
                let j = skipWhitespaceAndComments(objectText, parenEnd);
                if (objectText[j] === '{') j = findClosing(objectText, j) ?? objectText.length;
                i = j;
            } else if (objectText[i] === ':') {
                i = skipValue(objectText, i + 1);
            }
            i = skipWhitespaceAndComments(objectText, i);
            if (objectText[i] === ',') i += 1;
        } else {
            i += 1;
        }
    }
    return null;
}

// ---------------------------------------------------------------------------
// Classification.

function classifyProxyAuthorization(type, auth) {
    const prefix = auth.prefix ?? '';
    const suffix = auth.suffix ?? '';
    const scheme = prefix.trim().toLowerCase();
    const detail = `Authorization: ${prefix}<apiKey>${suffix}`;
    const headerNames = ['Authorization'];
    if (type === 'api_key_basic') {
        return {
            category: 'basic_auth',
            detail: `Authorization: Basic base64(<apiKey>${suffix})`,
            headerNames,
            queryParameterNames: [],
            bodyFields: [],
            flags: {},
        };
    }
    if (scheme === 'bearer') {
        return {
            category: 'authorization_bearer',
            detail,
            headerNames,
            queryParameterNames: [],
            bodyFields: [],
            flags: {},
        };
    }
    if (scheme === 'basic') {
        return { category: 'basic_auth', detail, headerNames, queryParameterNames: [], bodyFields: [], flags: {} };
    }
    return {
        category: 'authorization_header',
        detail,
        headerNames,
        queryParameterNames: [],
        bodyFields: [],
        flags: {},
    };
}

function credentialSourceValue(header) {
    const source = header.source;
    if (!source || typeof source !== 'object') return '<credential>';
    if (source.type === 'api_key') {
        return `${header.prefix ?? ''}<apiKey>${header.suffix ?? ''}`;
    }
    if (source.type === 'credential_value') return `<${source.name}>`;
    if (source.type === 'credential_metadata') return `<metadata:${source.name}>`;
    return `<credential:${source.type}>`;
}

export function classifyProxyAuth(auth) {
    switch (auth.type) {
        case 'api_key_authorization':
            return classifyProxyAuthorization('api_key_authorization', auth);
        case 'api_key_basic':
            return classifyProxyAuthorization('api_key_basic', auth);
        case 'api_key_header': {
            const name = String(auth.name);
            const isAuthorization = name.toLowerCase() === 'authorization';
            return {
                category: isAuthorization ? 'authorization_header' : 'custom_header',
                detail: isAuthorization ? 'Authorization: <apiKey>' : `header ${name}: <apiKey>`,
                headerNames: [name],
                queryParameterNames: [],
                bodyFields: [],
                flags: {},
            };
        }
        case 'api_key_query': {
            const name = String(auth.name);
            return {
                category: 'query_parameter',
                detail: `query ${name}=<apiKey>`,
                headerNames: [],
                queryParameterNames: [name],
                bodyFields: [],
                flags: {},
            };
        }
        case 'api_key_json_body': {
            const name = String(auth.name);
            return {
                category: 'request_body',
                detail: `JSON body field ${name}=<apiKey>`,
                headerNames: [],
                queryParameterNames: [],
                bodyFields: [name],
                flags: {},
            };
        }
        case 'api_key_query_or_json_body': {
            const name = String(auth.name);
            const methods = (auth.bodyMethods ?? []).join('/') || 'configured methods';
            return {
                category: 'request_body',
                detail: `query ${name}=<apiKey> on GET; JSON body ${name}=<apiKey> on ${methods}`,
                headerNames: [],
                queryParameterNames: [name],
                bodyFields: [name],
                flags: {},
            };
        }
        case 'api_key_query_or_form_body': {
            const name = String(auth.name);
            const methods = (auth.bodyMethods ?? []).join('/') || 'configured methods';
            return {
                category: 'request_body',
                detail: `query ${name}=<apiKey> on GET; form body ${name}=<apiKey> on ${methods}`,
                headerNames: [],
                queryParameterNames: [name],
                bodyFields: [name],
                flags: {},
            };
        }
        case 'credential_headers': {
            const headers = Array.isArray(auth.headers) ? auth.headers : [];
            const apiKeyHeader = headers.find((header) => header?.source?.type === 'api_key') ?? headers[0];
            const headerNames = headers.map((header) => String(header.name));
            const nameLower = String(apiKeyHeader?.name ?? '').toLowerCase();
            const scheme = String(apiKeyHeader?.prefix ?? '')
                .trim()
                .toLowerCase();
            let category = 'custom_header';
            if (nameLower === 'authorization') {
                if (scheme === 'bearer') category = 'authorization_bearer';
                else if (scheme === 'basic') category = 'basic_auth';
                else category = 'authorization_header';
            }
            const parts = headers.map((header) => {
                const value = credentialSourceValue(header);
                return `${header.name}: ${value}${header.optional ? ' (optional)' : ''}`;
            });
            return {
                category,
                detail: `headers: ${parts.join('; ')}`,
                headerNames,
                queryParameterNames: [],
                bodyFields: [],
                flags: {},
            };
        }
        case 'bearer':
            return {
                category: 'authorization_bearer',
                detail: 'Authorization: Bearer <apiKey> (api_key credential accepted as Bearer token)',
                headerNames: ['Authorization'],
                queryParameterNames: [],
                bodyFields: [],
                flags: {},
            };
        case 'bearer_resolver':
            return {
                category: 'custom_auth',
                detail: 'token exchange (bearer_resolver) -> Authorization: Bearer <token>',
                headerNames: ['Authorization'],
                queryParameterNames: [],
                bodyFields: [],
                flags: { multiStep: true },
            };
        default:
            throw new Error(`unsupported proxy auth type: ${String(auth.type)}`);
    }
}

function basicDetail(source) {
    if (/`api:\$\{/.test(source)) return 'Authorization: Basic base64("api:<apiKey>")';
    if (/:api_token`/.test(source)) return 'Authorization: Basic base64("<apiKey>:api_token")';
    if (/`:\$\{[^}]*apiKey/.test(source)) return 'Authorization: Basic base64(":<apiKey>")';
    if (/Buffer\.from\(`\$\{[^}]*apiKey[^}]*\}:`/.test(source) || /`\$\{[^}]*apiKey[^}]*\}:`/.test(source)) {
        return 'Authorization: Basic base64("<apiKey>:")';
    }
    return 'Authorization: Basic (HTTP Basic;  username/id or secret supplied by extra credential fields)';
}

export function classifyInline(service, rawSource) {
    const override = INLINE_OVERRIDES[service];
    if (override) {
        return {
            category: override.category,
            detail: override.detail,
            headerNames: override.headerNames ?? [],
            queryParameterNames: override.queryParameterNames ?? [],
            bodyFields: override.bodyFields ?? [],
            flags: override.flags ?? {},
        };
    }
    const source = stripComments(rawSource);
    if (
        /Basic\s+\$\{/.test(source) ||
        /["'`]Basic\s+/.test(source) ||
        /basicAuthorizationHeader\s*\(/.test(source) ||
        /buildBasicAuth(?:orization)?\w*\s*\(/.test(source) ||
        /build\w*Basic\w*\s*\(/.test(source)
    ) {
        return {
            category: 'basic_auth',
            detail: basicDetail(source),
            headerNames: ['Authorization'],
            queryParameterNames: [],
            bodyFields: [],
            flags: {},
        };
    }
    if (/Bearer\s+\$\{/.test(source)) {
        return {
            category: 'authorization_bearer',
            detail: 'Authorization: Bearer <apiKey>',
            headerNames: ['Authorization'],
            queryParameterNames: [],
            bodyFields: [],
            flags: {},
        };
    }
    throw new Error(`unclassified inline provider: ${service}`);
}

// customizeRequest runs after the declared auth is applied and may delete or
// rewrite that header. The auth object cannot describe this, so read the header
// mutations and record the effective injection instead.
function extractFunctionBody(source, name) {
    const match = new RegExp(`\\b${name}\\s*\\(`).exec(source);
    if (!match) return null;
    const openParen = source.indexOf('(', match.index);
    const closeParen = findClosing(source, openParen);
    if (closeParen === null) return null;
    const open = source.indexOf('{', closeParen);
    if (open < 0) return null;
    const end = findClosing(source, open);
    return end === null ? null : source.slice(open, end);
}

function headerMutations(body) {
    const deletes = [...body.matchAll(/headers\.delete\(\s*["'`]([^"'`]+)["'`]\s*\)/g)].map((match) => match[1]);
    const sets = [...body.matchAll(/headers\.set\(\s*["'`]([^"'`]+)["'`]\s*,\s*([^\n]+)/g)].map((match) => ({
        name: match[1],
        value: match[2].trim().replace(/\);\s*$/, ''),
    }));
    return { deletes, sets };
}

function summarizeAuthValue(value) {
    return value
        .replace(/`/g, '')
        .replace(/\$\{([^}]+)\}/g, (_, expression) => {
            const identifier = expression
                .trim()
                .split(/[.(:\s]/)
                .filter(Boolean)
                .pop();
            return `<${identifier ?? 'value'}>`;
        })
        .replace(/(?:credential|input|context)\.(?:values\.)?apiKey/g, '<apiKey>')
        .trim();
}

function applyCustomizeRequest(injection, source) {
    const body = extractFunctionBody(source, 'customizeRequest');
    if (!body) return injection;
    const { deletes, sets } = headerMutations(body);
    const declared = injection.headerNames.map((name) => name.toLowerCase());
    const deletedDeclared = deletes.filter((name) => declared.includes(name.toLowerCase()));
    const overwritesDeclared = sets.filter(({ name }) => declared.includes(name.toLowerCase()));
    if (deletedDeclared.length === 0 && overwritesDeclared.length === 0) return injection;

    const awaited = new Set(
        [...body.matchAll(/(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*await\s+/g)].map((match) => match[1]),
    );
    const remaining = new Map(declared.map((name) => [name, name === 'authorization' ? 'Authorization' : name]));
    for (const name of deletes) remaining.delete(name.toLowerCase());

    const transportHeaders = new Set(['accept', 'content-type', 'user-agent']);
    let category = injection.category;
    let multiStep = injection.flags.multiStep === true;
    const details = [];
    for (const { name, value } of sets) {
        const lower = name.toLowerCase();
        if (transportHeaders.has(lower)) continue;
        if (deletedDeclared.length === 0 && lower !== 'authorization' && lower !== declared[0]) continue;
        remaining.set(lower, lower === 'authorization' ? 'Authorization' : name);
        const summary = /[()]/.test(value) ? null : summarizeAuthValue(value);
        if (lower !== 'authorization') {
            category = 'custom_header';
            details.push(`header ${name}: ${summary ?? '<value from customizeRequest>'}`);
            continue;
        }
        if (/bearer/i.test(value)) {
            category = 'authorization_bearer';
            details.push(
                `Authorization: Bearer ${summary?.replace(/^Bearer\s*/i, '') ?? '<token from customizeRequest>'}`,
            );
            if ([...awaited].some((identifier) => value.includes(identifier))) multiStep = true;
        } else if (/basic/i.test(value)) {
            category = 'basic_auth';
            details.push('Authorization: Basic <base64 from customizeRequest>');
        } else {
            if (summary !== null) category = 'authorization_header';
            details.push(`Authorization: ${summary ?? '<value from customizeRequest>'}`);
        }
    }
    if (details.length === 0) return injection;
    return {
        ...injection,
        category,
        detail: `${details.join('; ')} (customizeRequest)`,
        headerNames: [...remaining.values()],
        flags: { ...injection.flags, multiStep },
    };
}

// A credential interpolated into a URL path segment cannot be expressed by the
// auth object. Detect the common template shape: an apiKey interpolation whose
// string prefix has a path slash after the last query or fragment separator.
function usesCredentialInUrlPath(source) {
    const code = stripComments(source);
    for (const match of code.matchAll(/\$\{[^}]*\bapiKey\b[^}]*\}/g)) {
        const boundary = Math.max(
            code.lastIndexOf('\n', match.index),
            code.lastIndexOf('`', match.index),
            code.lastIndexOf('"', match.index),
            code.lastIndexOf("'", match.index),
        );
        const prefix = code.slice(boundary + 1, match.index);
        const slash = prefix.lastIndexOf('/');
        if (slash < 0) continue;
        if (prefix.lastIndexOf('?') > slash || prefix.lastIndexOf('#') > slash) continue;
        return true;
    }
    return false;
}

// ---------------------------------------------------------------------------
// Inventory assembly.

function parseArgs(argv) {
    const options = {
        apps: null,
        reference: defaultReference,
        nodeModules: null,
        outDir: join(repoRoot, 'docs'),
        check: false,
        keepTemp: false,
    };
    for (let i = 0; i < argv.length; i += 1) {
        const arg = argv[i];
        if (arg === '--apps') options.apps = resolve(argv[++i]);
        else if (arg === '--reference') options.reference = resolve(argv[++i]);
        else if (arg === '--node-modules') options.nodeModules = resolve(argv[++i]);
        else if (arg === '--out-dir') options.outDir = resolve(argv[++i]);
        else if (arg === '--check') options.check = true;
        else if (arg === '--keep-temp') options.keepTemp = true;
        else if (arg === '--help' || arg === '-h') {
            console.log(
                'Usage: node scripts/api-key-inventory.mjs [--apps <catalog/apps dir>] [--reference <_reference>] [--node-modules <dir>] [--out-dir <dir>] [--check] [--keep-temp]',
            );
            process.exit(0);
        } else {
            throw new Error(`unknown argument: ${arg}`);
        }
    }
    return options;
}

function findNodeModules(reference, explicit) {
    const candidates = explicit
        ? [explicit]
        : [join(reference, 'node_modules'), join(reference, '..', 'node_modules'), join(repoRoot, 'node_modules')];
    for (const candidate of candidates) {
        if (existsSync(join(candidate, 'oxfmt'))) return candidate;
    }
    throw new Error(
        `could not find node_modules containing oxfmt (tried: ${candidates.join(', ')}); run npm ci in the repo or pass --node-modules`,
    );
}

async function generateCatalogApps(reference, explicitNodeModules, keepTemp) {
    const ref = await realpath(reference);
    for (const required of ['src/providers', 'scripts/generate-catalog.ts', 'package.json']) {
        if (!existsSync(join(ref, required))) {
            throw new Error(`reference directory is missing ${required}: ${ref}`);
        }
    }
    const nodeModules = findNodeModules(ref, explicitNodeModules);
    const temp = await mkdtemp(join(tmpdir(), 'owl-api-key-inventory-'));
    try {
        for (const entry of ['src', 'scripts', 'package.json']) {
            await cp(join(ref, entry), join(temp, entry), { recursive: true });
        }
        await symlink(nodeModules, join(temp, 'node_modules'), 'dir');
        const result = spawnSync(process.execPath, ['scripts/generate-catalog.ts'], {
            cwd: temp,
            encoding: 'utf8',
            maxBuffer: 64 * 1024 * 1024,
        });
        if (result.status !== 0) {
            throw new Error(
                `upstream catalog generator failed (exit ${result.status}):\n${result.stdout ?? ''}\n${result.stderr ?? ''}`,
            );
        }
        const appsDir = join(temp, 'catalog', 'apps');
        if (!existsSync(appsDir)) throw new Error(`generator did not create ${appsDir}`);
        return { appsDir, temp };
    } catch (error) {
        if (!keepTemp) await rm(temp, { recursive: true, force: true });
        throw error;
    }
}

async function readRuntimeSource(reference, service) {
    const dir = join(reference, 'src', 'providers', service);
    const files = await readdir(dir);
    let runtime = '';
    let actions = '';
    for (const file of files.sort()) {
        if (!file.endsWith('.ts') || file.endsWith('.test.ts')) continue;
        if (file === 'generate.ts') continue; // codegen helper, not runtime
        const text = await readFile(join(dir, file), 'utf8');
        if (file === 'definition.ts') continue;
        if (file === 'actions.ts') {
            actions = text;
            continue;
        }
        runtime += `${text}\n`;
    }
    return { runtime, actions };
}

function countMatches(text, regex) {
    return (text.match(regex) ?? []).length;
}

function extraFieldsSummary(provider) {
    const fields = provider.auth?.flatMap((auth) => auth.extraFields ?? []) ?? [];
    return fields.map((field) => ({
        key: field.key,
        required: field.required !== false,
        secret: field.secret === true,
    }));
}

async function buildInventory(options) {
    const reference = await realpath(options.reference);
    let appsDir = options.apps;
    let temp = null;
    if (!appsDir) {
        const generated = await generateCatalogApps(reference, options.nodeModules, options.keepTemp);
        appsDir = generated.appsDir;
        temp = generated.temp;
    }
    try {
        const files = (await readdir(appsDir)).filter((file) => file.endsWith('.json')).sort();
        const providers = [];
        for (const file of files) {
            providers.push(JSON.parse(await readFile(join(appsDir, file), 'utf8')));
        }

        const authTypeDistribution = {};
        for (const provider of providers) {
            const key = [...(provider.authTypes ?? [])].sort((a, b) => a.localeCompare(b)).join('+') || '(none)';
            authTypeDistribution[key] = (authTypeDistribution[key] ?? 0) + 1;
        }

        const pureApiKey = providers.filter(
            (provider) => provider.authTypes?.length === 1 && provider.authTypes[0] === 'api_key',
        );

        let naiveActionsTotal = 0;
        let naiveAllSourceTotal = 0;
        let providersWithOutsideActionsTs = 0;
        const zeroParseCases = [];
        const rows = [];

        for (const provider of pureApiKey) {
            const service = provider.service;
            const { runtime, actions } = await readRuntimeSource(reference, service);
            const naiveCount = countMatches(actions, /defineProviderAction\s*\(/g);
            const naiveAllCount = naiveCount + countMatches(runtime, /defineProviderAction\s*\(/g);
            naiveActionsTotal += naiveCount;
            naiveAllSourceTotal += naiveAllCount;
            if (naiveCount !== provider.actions.length) providersWithOutsideActionsTs += 1;
            if (naiveCount === 0) {
                zeroParseCases.push({
                    service,
                    catalogActions: provider.actions.length,
                    actionsTsMatches: 0,
                    allSourceMatches: naiveAllCount,
                });
            }

            const proxyAuth = extractProxyAuth(runtime);
            let injection;
            let mechanism;
            let proxyAuthType = null;
            if (proxyAuth && proxyAuth.type !== 'none') {
                injection = classifyProxyAuth(proxyAuth);
                mechanism = 'proxy';
                proxyAuthType = proxyAuth.type;
                const note = PROXY_NOTES[service];
                if (note) {
                    injection.detail += note.suffix;
                    injection.flags = { ...injection.flags, ...note.flags };
                }
            } else {
                injection = classifyInline(service, runtime);
                mechanism = 'inline';
            }
            injection = applyCustomizeRequest(injection, runtime);
            if (!injection.flags.pathEmbedded && usesCredentialInUrlPath(`${actions}\n${runtime}`)) {
                injection.flags.pathEmbedded = true;
            }

            const specialNeeds = [];
            // Action modules beyond actions.ts (actions-*.ts, schemas.ts) live in runtime.
            if (/\btransitFile\s*\(/.test(stripComments(`${actions}\n${runtime}`))) {
                specialNeeds.push('transit_file_input');
            }
            if (/from\s+["'](?:node:)?fs(?:\/promises)?["']/.test(stripComments(runtime))) {
                specialNeeds.push('local_file_staging');
            }
            if (/\bFormData\b/.test(stripComments(runtime))) specialNeeds.push('multipart_form_data');
            if (/\.arrayBuffer\s*\(/.test(stripComments(runtime))) specialNeeds.push('binary_bytes_handling');
            if (injection.flags.signing) specialNeeds.push('request_signing');
            if (injection.flags.multiStep) specialNeeds.push('multi_step_auth');
            if (injection.flags.pathEmbedded) specialNeeds.push('path_embedded_credential');
            if (/allowPrivateNetwork/.test(stripComments(runtime))) specialNeeds.push('private_network_egress');
            const extraFields = extraFieldsSummary(provider);
            if (extraFields.length > 0) specialNeeds.push('extra_credential_fields');
            const triggerCount = provider.triggers?.length ?? 0;
            if (triggerCount > 0) specialNeeds.push('catalog_triggers');

            const blockReasons = [];
            if (specialNeeds.includes('transit_file_input')) {
                blockReasons.push(
                    'file transit: action input uses transitFile (host-local file upload); needs a file-path testing strategy',
                );
            }
            if (specialNeeds.includes('local_file_staging')) {
                blockReasons.push(
                    'local file staging: runtime reads/writes temporary files via node:fs; needs a file-path testing strategy',
                );
            }
            const blocked = blockReasons.length > 0;

            let priority;
            if (PILOT_RANK.has(service)) priority = 1;
            else if (blocked) priority = 4;
            else if (mechanism === 'proxy' && specialNeeds.length === 0) priority = 2;
            else priority = 3;

            rows.push({
                service,
                displayName: provider.displayName,
                actionCount: provider.actions.length,
                triggerCount,
                categories: provider.categories ?? [],
                injection: {
                    category: injection.category,
                    detail: injection.detail,
                    mechanism,
                    proxyAuthType,
                    headerNames: injection.headerNames,
                    queryParameterNames: injection.queryParameterNames,
                    bodyFields: injection.bodyFields,
                },
                extraCredentialFields: extraFields,
                specialNeeds,
                blocked,
                blockReasons,
                priority,
            });
        }

        rows.sort((a, b) => a.service.localeCompare(b.service));
        zeroParseCases.sort((a, b) => a.service.localeCompare(b.service));

        for (const pilot of PILOTS) {
            const row = rows.find((candidate) => candidate.service === pilot.service);
            if (!row) throw new Error(`pilot provider missing from inventory: ${pilot.service}`);
            if (row.priority !== 1) throw new Error(`pilot provider does not satisfy priority 1: ${pilot.service}`);
            if (row.injection.mechanism !== 'proxy')
                throw new Error(`pilot provider must use proxy auth: ${pilot.service}`);
            if (row.specialNeeds.length || row.blocked)
                throw new Error(`pilot provider has special needs: ${pilot.service}`);
            if (row.extraCredentialFields.length)
                throw new Error(`pilot provider has extra credential fields: ${pilot.service}`);
            if (row.triggerCount) throw new Error(`pilot provider has triggers: ${pilot.service}`);
        }

        const categoryStats = CATEGORIES.map((category) => {
            const categoryRows = rows.filter((row) => row.injection.category === category);
            return {
                category,
                providers: categoryRows.length,
                actions: categoryRows.reduce((sum, row) => sum + row.actionCount, 0),
                proxyProviders: categoryRows.filter((row) => row.injection.mechanism === 'proxy').length,
                inlineProviders: categoryRows.filter((row) => row.injection.mechanism === 'inline').length,
            };
        });

        const specialNeedStats = Object.keys(SPECIAL_NEED_DESCRIPTIONS)
            .map((code) => {
                const services = rows.filter((row) => row.specialNeeds.includes(code)).map((row) => row.service);
                return { code, providers: services.length, services };
            })
            .sort((a, b) => b.providers - a.providers || a.code.localeCompare(b.code));

        const headerCounts = new Map();
        for (const row of rows) {
            for (const name of new Set(row.injection.headerNames.map((header) => header.toLowerCase()))) {
                headerCounts.set(name, (headerCounts.get(name) ?? 0) + 1);
            }
        }
        const queryCounts = new Map();
        for (const row of rows) {
            for (const name of new Set(row.injection.queryParameterNames)) {
                queryCounts.set(name, (queryCounts.get(name) ?? 0) + 1);
            }
        }
        const priorityStats = [1, 2, 3, 4].map((priority) => {
            const priorityRows = rows.filter((row) => row.priority === priority);
            return {
                priority,
                providers: priorityRows.length,
                actions: priorityRows.reduce((sum, row) => sum + row.actionCount, 0),
            };
        });

        const totalActions = rows.reduce((sum, row) => sum + row.actionCount, 0);

        const report = {
            schemaVersion: 1,
            scope: "Pure api_key providers: provider definitions whose authTypes is exactly ['api_key'], measured from the generated catalog of _reference.",
            method: {
                command: 'node scripts/api-key-inventory.mjs',
                upstreamGenerator:
                    'node scripts/generate-catalog.ts (run in a temp copy of _reference/{src,scripts,package.json})',
                referenceSnapshot: '_reference/src/providers (read-only symlink), provider definitions read from disk',
                actionCountSource:
                    'Exact action counts and triggers come from generated catalog/apps/<service>.json; a naive actions.ts defineProviderAction( count is kept only as a discrepancy check.',
                injectionSource:
                    'definition.ts auth only declares credential fields/validation, not injection. Injection is read from defineProviderProxy({ auth }) in executors/runtime or, when proxy auth is absent/none, from inline executor/runtime code.',
                blockedCriteria:
                    'Blocked means the runtime needs host-local file transit (s.transitFile input) or local temp-file staging (node:fs) with no test path yet; binary/multipart/private-network/extra-field/signing providers are tracked as special needs, not blocked.',
            },
            totals: {
                providerDefinitions: providers.length,
                pureApiKeyProviders: rows.length,
                pureApiKeyActions: totalActions,
                proxyAuthProviders: rows.filter((row) => row.injection.mechanism === 'proxy').length,
                inlineAuthProviders: rows.filter((row) => row.injection.mechanism === 'inline').length,
                blockedProviders: rows.filter((row) => row.blocked).length,
                blockedActions: rows.filter((row) => row.blocked).reduce((sum, row) => sum + row.actionCount, 0),
                providersWithExtraCredentialFields: rows.filter((row) => row.extraCredentialFields.length > 0).length,
                providersWithRequiredExtraCredentialFields: rows.filter((row) =>
                    row.extraCredentialFields.some((field) => field.required),
                ).length,
                providersWithTriggers: rows.filter((row) => row.triggerCount > 0).length,
            },
            pilot: PILOTS.map((pilot) => {
                const row = rows.find((candidate) => candidate.service === pilot.service);
                return {
                    rank: PILOT_RANK.get(pilot.service),
                    service: row.service,
                    displayName: row.displayName,
                    category: row.injection.category,
                    detail: row.injection.detail,
                    actionCount: row.actionCount,
                    rationale: `${pilot.rationale} (${row.actionCount} actions)`,
                };
            }),
            priorityDefinitions: {
                1: 'Requested pilot (G1 approval); proxy auth, no extra credential fields, no triggers, no special needs.',
                2: 'Proxy-injected standard provider with no special needs (no extra fields, no blockers, no signing/exchange/path embed).',
                3: 'Inline auth, custom auth, request-body/binary/multipart/private-network/extra-field/trigger provider, or signing/exchange/path embed; not blocked.',
                4: 'Blocked pending a file-path testing strategy (transit file input or local temp-file staging).',
            },
            authTypeDistribution: Object.fromEntries(
                Object.entries(authTypeDistribution).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])),
            ),
            categoryStats,
            priorityStats,
            headerNameCounts: Object.fromEntries(
                [...headerCounts.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])),
            ),
            queryParameterNameCounts: Object.fromEntries(
                [...queryCounts.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])),
            ),
            specialNeedStats,
            actionCountCheck: {
                exactCatalogActions: totalActions,
                naiveActionsTsMatches: naiveActionsTotal,
                naiveAllSourceMatches: naiveAllSourceTotal,
                providersWithActionsOutsideActionsTs: providersWithOutsideActionsTs,
                issueRoughEstimate: 10015,
                zeroParseCases,
            },
            providers: rows,
        };
        return report;
    } finally {
        if (temp && !options.keepTemp) await rm(temp, { recursive: true, force: true });
    }
}

// ---------------------------------------------------------------------------
// Markdown rendering.

function escapeCell(value) {
    return String(value).replace(/\|/g, '\\|').replace(/\n/g, ' ');
}

function renderMarkdown(report) {
    const lines = [];
    lines.push('# Pure api_key Provider Inventory');
    lines.push('');
    lines.push(
        'Generated by `node scripts/api-key-inventory.mjs` (issue #69). Do not edit by hand; rerun the command and check with `node scripts/api-key-inventory.mjs --check`.',
    );
    lines.push('');
    lines.push('## Summary');
    lines.push('');
    lines.push(`- Provider definitions scanned: **${report.totals.providerDefinitions}**`);
    lines.push(`- Pure \`authTypes: ["api_key"]\` providers: **${report.totals.pureApiKeyProviders}**`);
    lines.push(`- Exact actions in those providers: **${report.totals.pureApiKeyActions}**`);
    lines.push(
        `- Auth source: **${report.totals.proxyAuthProviders}** proxy-defined providers, **${report.totals.inlineAuthProviders}** inline/manual providers (no proxy auth or proxy \`auth: { type: "none" }\`)`,
    );
    lines.push(
        `- Extra credential fields: **${report.totals.providersWithExtraCredentialFields}** providers (of which **${report.totals.providersWithRequiredExtraCredentialFields}** have at least one required extra field)`,
    );
    lines.push(
        `- Blocked: **${report.totals.blockedProviders}** providers / **${report.totals.blockedActions}** actions`,
    );
    lines.push('');
    lines.push('### Auth type distribution across all provider definitions');
    lines.push('');
    lines.push('| authTypes | Providers |');
    lines.push('|---|---:|');
    for (const [types, count] of Object.entries(report.authTypeDistribution)) {
        lines.push(`| ${escapeCell(types)} | ${count} |`);
    }
    lines.push('');
    lines.push(
        'Mixed `api_key` combinations (for example `oauth2+api_key`, `no_auth+api_key`, `api_key+custom_credential`) are excluded by the pure `api_key` scope.',
    );
    lines.push('');
    lines.push('## Injection categories');
    lines.push('');
    lines.push('| Category | Meaning | Providers | Actions | Proxy auth | Inline auth |');
    lines.push('|---|---|---:|---:|---:|---:|');
    for (const stat of report.categoryStats) {
        lines.push(
            `| \`${stat.category}\` | ${CATEGORY_LABELS[stat.category]} | ${stat.providers} | ${stat.actions} | ${stat.proxyProviders} | ${stat.inlineProviders} |`,
        );
    }
    lines.push('');
    lines.push('### Priority');
    lines.push('');
    lines.push('| Priority | Providers | Actions | Rule |');
    lines.push('|---|---:|---:|---|');
    for (const stat of report.priorityStats) {
        lines.push(
            `| ${stat.priority} | ${stat.providers} | ${stat.actions} | ${escapeCell(report.priorityDefinitions[stat.priority])} |`,
        );
    }
    lines.push('');
    lines.push('## Pilot recommendation (G1 approval)');
    lines.push('');
    lines.push('| # | Provider | Service | Category | Injection | Actions | Rationale |');
    lines.push('|---:|---|---|---|---|---:|---|');
    for (const pilot of report.pilot) {
        lines.push(
            `| ${pilot.rank} | ${escapeCell(pilot.displayName)} | \`${pilot.service}\` | \`${pilot.category}\` | ${escapeCell(pilot.detail)} | ${pilot.actionCount} | ${escapeCell(pilot.rationale)} |`,
        );
    }
    lines.push('');
    lines.push(
        'All five pilots are proxy-injected, declare no extra credential fields, have no triggers, and have no special needs. They cover Bearer Authorization, a custom header, a query parameter, HTTP Basic, and a raw Authorization header.',
    );
    lines.push('');
    lines.push('## Blocked providers');
    lines.push('');
    const blockedRows = report.providers.filter((row) => row.blocked);
    lines.push('| Provider | Service | Actions | Reason |');
    lines.push('|---|---|---:|---|');
    for (const row of blockedRows) {
        lines.push(
            `| ${escapeCell(row.displayName)} | \`${row.service}\` | ${row.actionCount} | ${escapeCell(row.blockReasons.join('; '))} |`,
        );
    }
    lines.push('');
    lines.push('## Special needs');
    lines.push('');
    lines.push('| Code | Providers | Meaning | Services |');
    lines.push('|---|---:|---|---|');
    for (const stat of report.specialNeedStats) {
        const services = stat.services.map((service) => `\`${service}\``).join(', ');
        lines.push(
            `| \`${stat.code}\` | ${stat.providers} | ${escapeCell(SPECIAL_NEED_DESCRIPTIONS[stat.code])} | ${escapeCell(services)} |`,
        );
    }
    lines.push('');
    lines.push('## Header and query parameter names');
    lines.push('');
    lines.push(
        'Header names are case-insensitive (normalized to lowercase); a provider with several headers is counted once per header.',
    );
    lines.push('');
    lines.push('| Header | Providers |');
    lines.push('|---|---:|');
    for (const [name, count] of Object.entries(report.headerNameCounts)) {
        lines.push(`| \`${name}\` | ${count} |`);
    }
    lines.push('');
    lines.push('| Query parameter | Providers |');
    lines.push('|---|---:|');
    for (const [name, count] of Object.entries(report.queryParameterNameCounts)) {
        lines.push(`| \`${name}\` | ${count} |`);
    }
    lines.push('');
    lines.push('## Method and caveats');
    lines.push('');
    lines.push(
        `- **Reproduce:** \`${report.method.command}\` copies \`_reference/{src,scripts,package.json}\` to a temp directory (the \`_reference\` link is never written), symlinks the installed \`node_modules\` (needs \`oxfmt\`), runs \`${report.method.upstreamGenerator.split(' (')[0]}\`, then parses generated \`catalog/apps/*.json\`.`,
    );
    const matchesIssueEstimate =
        report.actionCountCheck.naiveActionsTsMatches === report.actionCountCheck.issueRoughEstimate;
    lines.push(
        `- **Worktree and action counts:** exact counts come from the generated catalog JSON, not from parsing TypeScript. ` +
            `A naive \`actions.ts\` regex (\`defineProviderAction(\`) matches **${report.actionCountCheck.naiveActionsTsMatches}** actions${matchesIssueEstimate ? " — the same number as the issue's rough estimate" : ''} while the generated catalog has **${report.actionCountCheck.exactCatalogActions}** actions (**${report.actionCountCheck.exactCatalogActions - report.actionCountCheck.naiveActionsTsMatches}** more). ` +
            `**${report.actionCountCheck.providersWithActionsOutsideActionsTs}** providers define actions differently from a direct \`actions.ts\` count (sibling \`actions-*.ts\`/helper modules, \`transitFile\` schemas, loop-built action lists); counting every provider \`.ts\` file raises the naive total only to **${report.actionCountCheck.naiveAllSourceMatches}**. ` +
            'Use the generated catalog count for planning and flag the discrepancy at G1.',
    );
    lines.push(
        `- **Issue estimate:** issue #69 rough estimate was ~${report.actionCountCheck.issueRoughEstimate.toLocaleString('en-US')} actions. The measured catalog count is **${report.actionCountCheck.exactCatalogActions}** actions; use the measured number for planning and flag the discrepancy at G1.`,
    );
    lines.push(
        '- **Auth declaration:** `definition.ts` declares `authTypes` and api_key fields (`label`, `placeholder`, `description`, `extraFields`) but not the injection method. Injection is read from `defineProviderProxy({ auth })` or from inline executor/runtime code.',
    );
    lines.push(
        '- **Blocked definition:** blocked means a host-local file dependency with no test strategy yet: `s.transitFile` action inputs (`' +
            'file transit`) or runtime `node:fs` temp-file staging (`local file staging`). Multipart, `.arrayBuffer()` bytes, signing, token exchange, path embedding, private-network egress, extra credential fields, and catalog triggers are recorded as special needs instead of being hidden.',
    );
    lines.push(
        '- **No OAuth mixes intentionally:** providers with any auth type besides `api_key` are excluded (see auth type distribution); there is no OAuth mix in this inventory.',
    );
    lines.push(
        '- **Zero-parse cases** (`actions.ts` has no `defineProviderAction(`; exact counts come from the generated catalog):',
    );
    lines.push('');
    lines.push('| Service | actions.ts matches | All source matches | Exact catalog actions |');
    lines.push('|---|---:|---:|---:|');
    for (const item of report.actionCountCheck.zeroParseCases) {
        lines.push(
            `| \`${item.service}\` | ${item.actionsTsMatches} | ${item.allSourceMatches ?? '—'} | ${item.catalogActions} |`,
        );
    }
    lines.push('');
    lines.push(
        '- **Scope guard:** this script only reads `_reference`; it does not write `_reference`, does not add `services/catalog/*.json`, and does not add executors or tests.',
    );
    lines.push('');
    lines.push('## Full inventory');
    lines.push('');
    lines.push(
        '`Extra credential fields` uses `!` for required and `?` for optional. `Special needs` lists codes from the table above. `Blocked` lists reasons; blank means not blocked.',
    );
    lines.push('');
    lines.push(
        '| Service | Display name | Actions | Triggers | Category | Injection | Mechanism | Extra credential fields | Special needs | Priority | Blocked |',
    );
    lines.push('|---|---|---:|---:|---|---|---|---|---|---:|---|');
    for (const row of report.providers) {
        const extra = row.extraCredentialFields.length
            ? row.extraCredentialFields.map((field) => `${field.key}${field.required ? '!' : '?'}`).join(', ')
            : '—';
        lines.push(
            `| \`${row.service}\` | ${escapeCell(row.displayName)} | ${row.actionCount} | ${row.triggerCount} | \`${row.injection.category}\` | ${escapeCell(row.injection.detail)} | ${row.injection.mechanism}${row.injection.proxyAuthType ? ` (${row.injection.proxyAuthType})` : ''} | ${escapeCell(extra)} | ${escapeCell(row.specialNeeds.join(', ') || '—')} | ${row.priority} | ${escapeCell(row.blockReasons.join('; ') || '')} |`,
        );
    }
    lines.push('');
    return `${lines.join('\n')}\n`;
}

// ---------------------------------------------------------------------------
// CLI.

async function main() {
    const options = parseArgs(process.argv.slice(2));
    const report = await buildInventory(options);
    const markdown = renderMarkdown(report);
    const json = `${JSON.stringify(report, null, 2)}\n`;
    const markdownPath = join(options.outDir, 'api-key-inventory.md');
    const jsonPath = join(options.outDir, 'api-key-inventory.json');

    if (options.check) {
        const mismatches = [];
        for (const [path, expected] of [
            [markdownPath, markdown],
            [jsonPath, json],
        ]) {
            if (!existsSync(path)) {
                mismatches.push(`${path} is missing`);
                continue;
            }
            const actual = await readFile(path, 'utf8');
            if (actual !== expected) mismatches.push(`${path} is out of date`);
        }
        if (mismatches.length) {
            console.error(mismatches.join('\n'));
            process.exitCode = 1;
            return;
        }
        console.log(
            `Inventory is up to date: ${report.totals.pureApiKeyProviders} providers, ${report.totals.pureApiKeyActions} actions.`,
        );
        return;
    }

    await mkdir(options.outDir, { recursive: true });
    await writeFile(markdownPath, markdown);
    await writeFile(jsonPath, json);
    console.log(
        `Wrote ${markdownPath} and ${jsonPath}: ${report.totals.pureApiKeyProviders} pure api_key providers, ${report.totals.pureApiKeyActions} actions, ${report.totals.blockedProviders} blocked.`,
    );
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    main().catch((error) => {
        console.error(error.message);
        process.exit(1);
    });
}
