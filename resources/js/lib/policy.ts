import type {
    ConnectionGrantDraft,
    ConnectionOption,
    PolicyDraftIssue,
    PolicyEditorDraft,
    PolicyEvaluation,
    PolicyLayer,
    PolicyProvider,
    PolicyResource,
    PolicyRules,
    PolicyToken,
    PolicyTrace,
    TokenGrantPayload,
} from '@/types/policy';

export const maxPolicyRules = 128;
export const maxPolicyRuleBytes = 256;
const connectionNamePattern = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;
const policyFields: (keyof PolicyRules)[] = [
    'allowedActions',
    'blockedActions',
    'allowedProxies',
    'blockedProxies',
    'allowedTriggers',
    'blockedTriggers',
    'allowedConnections',
    'blockedConnections',
];

function emptyPolicyRules(): PolicyRules {
    const rules = {} as PolicyRules;
    for (const field of policyFields) {
        rules[field] = [];
    }
    return rules;
}

export function normalizePolicyRules(rules: Partial<PolicyRules> | null | undefined): PolicyRules {
    const normalized = emptyPolicyRules();
    if (!rules) {
        return normalized;
    }
    for (const field of policyFields) {
        normalized[field] = [...(rules[field] ?? [])];
    }
    return normalized;
}

export function createPolicyEditorDraft(rules: Partial<PolicyRules> | null | undefined): PolicyEditorDraft {
    const cloned = normalizePolicyRules(rules);
    return {
        rules: cloned,
        actionAllowMode: cloned.allowedActions.length > 0 ? 'restricted' : 'unrestricted',
        proxyAllowMode: cloned.allowedProxies.length > 0 ? 'restricted' : 'unrestricted',
        connectionAllowMode: cloned.allowedConnections.length > 0 ? 'restricted' : 'unrestricted',
    };
}

export function policyRulesFromEditorDraft(draft: PolicyEditorDraft): PolicyRules {
    const rules = normalizePolicyRules(draft.rules);
    return {
        ...rules,
        allowedActions: draft.actionAllowMode === 'restricted' ? [...rules.allowedActions] : [],
        allowedProxies: draft.proxyAllowMode === 'restricted' ? [...rules.allowedProxies] : [],
        allowedConnections: draft.connectionAllowMode === 'restricted' ? [...rules.allowedConnections] : [],
    };
}

export function policyEditorDraftEquals(left: PolicyEditorDraft, right: PolicyEditorDraft): boolean {
    if (
        left.actionAllowMode !== right.actionAllowMode ||
        left.proxyAllowMode !== right.proxyAllowMode ||
        left.connectionAllowMode !== right.connectionAllowMode
    ) {
        return false;
    }
    return policyFields.every((field) => {
        const a = left.rules[field] ?? [];
        const b = right.rules[field] ?? [];
        return a.length === b.length && a.every((value, index) => value === b[index]);
    });
}

export function validatePolicyEditorDraft(
    draft: PolicyEditorDraft,
    includeProxies: boolean,
    includeConnections = false,
): PolicyDraftIssue[] {
    const rules = policyRulesFromEditorDraft(draft);
    const issues: PolicyDraftIssue[] = [];
    if (draft.actionAllowMode === 'restricted' && rules.allowedActions.length === 0) {
        issues.push({ field: 'allowedActions', code: 'required' });
    }
    if (includeProxies && draft.proxyAllowMode === 'restricted' && rules.allowedProxies.length === 0) {
        issues.push({ field: 'allowedProxies', code: 'required' });
    }
    if (includeConnections && draft.connectionAllowMode === 'restricted' && rules.allowedConnections.length === 0) {
        issues.push({ field: 'allowedConnections', code: 'required' });
    }

    const fields: [keyof PolicyRules, PolicyResource][] = [
        ['allowedActions', 'action'],
        ['blockedActions', 'action'],
        ...(includeProxies
            ? ([
                  ['allowedProxies', 'proxy'],
                  ['blockedProxies', 'proxy'],
              ] as [keyof PolicyRules, PolicyResource][])
            : []),
        ...(includeConnections
            ? ([
                  ['allowedConnections', 'connection'],
                  ['blockedConnections', 'connection'],
              ] as [keyof PolicyRules, PolicyResource][])
            : []),
    ];
    for (const [field, resource] of fields) {
        const values = rules[field] ?? [];
        if (values.length > maxPolicyRules) {
            issues.push({ field, code: 'too_many' });
        }
        for (const rule of values) {
            const code = policyRuleIssue(rule, resource);
            if (code) {
                issues.push({ field, code, rule });
            }
        }
    }
    return issues;
}

export function parsePolicyLines(value: string): string[] {
    const seen = new Set<string>();
    const rules: string[] = [];
    for (const line of value.split('\n')) {
        const rule = line.trim();
        if (rule && !seen.has(rule)) {
            seen.add(rule);
            rules.push(rule);
        }
    }
    return rules;
}

export function policyRuleIssue(rule: string, resource: PolicyResource): 'invalid' | 'too_long' | undefined {
    if (new TextEncoder().encode(rule).byteLength > maxPolicyRuleBytes) {
        return 'too_long';
    }
    if (rule === '') {
        return 'invalid';
    }
    if (/[ \t\r\n]/.test(rule)) {
        return 'invalid';
    }
    if (rule === '*') {
        return undefined;
    }
    if (resource === 'proxy') {
        if (rule.endsWith('.*')) {
            const service = rule.slice(0, -2);
            return service.length > 0 && !service.includes('*') ? undefined : 'invalid';
        }
        return rule.includes('*') ? 'invalid' : undefined;
    }
    if (resource === 'connection') {
        return connectionNamePattern.test(rule) ? undefined : 'invalid';
    }
    const parts = rule.split('.');
    if (parts.length < 2 || parts.some((part) => part === '')) {
        return 'invalid';
    }
    for (let index = 0; index < parts.length; index++) {
        const part = parts[index];
        if (!part.includes('*')) {
            continue;
        }
        if (part !== '*' || index !== parts.length - 1) {
            return 'invalid';
        }
    }
    return undefined;
}

export function policyRuleCandidates(
    providers: PolicyProvider[],
    resource: PolicyResource,
    connections: ConnectionOption[] = [],
): string[] {
    if (resource === 'proxy') {
        return ['*', ...providers.map((provider) => provider.service)];
    }
    if (resource === 'connection') {
        return ['*', ...connectionOptions(connections, providers).map((option) => option.name)];
    }
    return [
        '*',
        ...providers.map((provider) => `${provider.service}.*`),
        ...providers.flatMap((provider) => provider.actions.map((action) => action.id)),
    ];
}

export function filterPolicyRuleCandidates(candidates: string[], query: string, limit = 12): string[] {
    const normalized = query.trim().toLowerCase();
    const matches: string[][] = [[], [], [], [], []];
    const seen = new Set<string>();
    for (const candidate of candidates) {
        if (seen.has(candidate)) {
            continue;
        }
        seen.add(candidate);
        const value = candidate.toLowerCase();
        if (normalized && !value.includes(normalized)) {
            continue;
        }
        const dot = value.indexOf('.');
        const action = dot >= 0 ? value.slice(dot + 1) : '';
        let rank = 4;
        if (!normalized || value === normalized) {
            rank = 0;
        } else if (value.startsWith(`${normalized}.`)) {
            rank = 1;
        } else if (value.startsWith(normalized)) {
            rank = 2;
        } else if (action.startsWith(normalized)) {
            rank = 3;
        }
        if (matches[rank].length < limit) {
            matches[rank].push(candidate);
        }
    }
    return matches.flat().slice(0, limit);
}

export function isKnownPolicyRule(
    rule: string,
    resource: PolicyResource,
    providers: PolicyProvider[],
    connections: ConnectionOption[] = [],
): boolean {
    if (rule === '*') {
        return true;
    }
    if (resource === 'proxy') {
        const service = rule.endsWith('.*') ? rule.slice(0, -2) : rule;
        return providers.some((provider) => provider.service === service);
    }
    if (resource === 'connection') {
        return connectionOptions(connections, providers).some((option) => option.name === rule);
    }
    if (rule.endsWith('.*')) {
        const service = rule.slice(0, -2);
        return providers.some((provider) => provider.service === service);
    }
    return providers.some((provider) => provider.actions.some((action) => action.id === rule));
}

function matchesActionRule(pattern: string, actionId: string): boolean {
    if (pattern === '*') {
        return true;
    }
    return pattern.endsWith('.*') ? actionId.startsWith(pattern.slice(0, -1)) : actionId === pattern;
}

function matchesProxyRule(pattern: string, service: string): boolean {
    return pattern === '*' || pattern === `${service}.*` || pattern === service;
}

export function policyLayers(
    policy: { deployment: PolicyRules; runtime: PolicyRules },
    token?: PolicyToken,
): PolicyLayer[] {
    const layers: PolicyLayer[] = [
        { source: 'deployment', rules: normalizePolicyRules(policy.deployment) },
        { source: 'runtime', rules: normalizePolicyRules(policy.runtime) },
    ];
    if (token) {
        layers.push({
            source: 'token',
            rules: {
                ...emptyPolicyRules(),
                allowedActions: [...token.allowedActions],
                blockedActions: [...token.blockedActions],
                allowedProxies: [...token.allowedProxies],
                allowedConnections: [...token.allowedConnections],
            },
        });
    }
    return layers;
}

export function evaluatePolicy(value: string, resource: 'action' | 'proxy', layers: PolicyLayer[]): PolicyEvaluation {
    const allowedField = resource === 'action' ? 'allowedActions' : 'allowedProxies';
    const blockedField = resource === 'action' ? 'blockedActions' : 'blockedProxies';
    const matches = resource === 'action' ? matchesActionRule : matchesProxyRule;
    const trace = layers.map((layer): PolicyTrace => {
        const blocked = layer.rules[blockedField].find((rule) => matches(rule, value));
        if (blocked) {
            return { source: layer.source, outcome: 'block_match', rule: blocked };
        }
        const allowRules = layer.rules[allowedField];
        if (allowRules.length === 0) {
            return resource === 'proxy' && layer.source === 'token'
                ? { source: layer.source, outcome: 'allow_miss' }
                : { source: layer.source, outcome: 'unrestricted' };
        }
        const allowed = allowRules.find((rule) => matches(rule, value));
        return allowed
            ? { source: layer.source, outcome: 'allow_match', rule: allowed }
            : { source: layer.source, outcome: 'allow_miss' };
    });
    if (trace.some((check) => check.outcome === 'block_match')) {
        return { allowed: false, code: resource === 'action' ? 'action_blocked' : 'proxy_blocked', trace };
    }
    if (trace.some((check) => check.outcome === 'allow_miss')) {
        return { allowed: false, code: resource === 'action' ? 'action_not_allowed' : 'proxy_not_allowed', trace };
    }
    return { allowed: true, trace };
}

export function createConnectionGrantDraft(names: string[] = []): ConnectionGrantDraft {
    return {
        mode: names.length > 0 ? 'restricted' : 'unrestricted',
        names: [...names],
    };
}

export function allowedConnectionsFromDraft(draft: ConnectionGrantDraft): string[] {
    return draft.mode === 'restricted' ? [...draft.names] : [];
}

export function connectionGrantIssue(draft: ConnectionGrantDraft): 'required' | 'too_many' | 'invalid' | undefined {
    if (draft.mode !== 'restricted') {
        return undefined;
    }
    if (draft.names.length === 0) {
        return 'required';
    }
    if (draft.names.length > maxPolicyRules) {
        return 'too_many';
    }
    if (new Set(draft.names).size !== draft.names.length) {
        return 'invalid';
    }
    return draft.names.some((name) => policyRuleIssue(name, 'connection') != null) ? 'invalid' : undefined;
}

export function connectionOptions(
    connections: ConnectionOption[],
    providers: PolicyProvider[] = [],
): { name: string; providers: string[] }[] {
    const providerNames = new Map(providers.map((provider) => [provider.service, provider.displayName]));
    const grouped = new Map<string, string[]>();
    for (const connection of connections) {
        if (!connection.name) {
            continue;
        }
        const provider = providerNames.get(connection.provider) ?? connection.provider;
        const list = grouped.get(connection.name) ?? [];
        if (!list.includes(provider)) {
            list.push(provider);
        }
        grouped.set(connection.name, list);
    }
    return Array.from(grouped.entries()).map(([name, list]) => ({ name, providers: list }));
}

export function tokenGrantPayload(rules: PolicyRules, connections: ConnectionGrantDraft): TokenGrantPayload {
    return {
        allowedActions: [...rules.allowedActions],
        blockedActions: [...rules.blockedActions],
        allowedProxies: [...rules.allowedProxies],
        allowedTriggers: [...rules.allowedTriggers],
        allowedConnections: allowedConnectionsFromDraft(connections),
    };
}
