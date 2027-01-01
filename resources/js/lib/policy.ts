export type PolicyResource = 'action' | 'proxy' | 'connection';
export type AllowMode = 'unrestricted' | 'restricted';

export type PolicyRules = {
    allowedActions: string[];
    blockedActions: string[];
    allowedProxies: string[];
    blockedProxies: string[];
    allowedTriggers: string[];
    blockedTriggers: string[];
    allowedConnections: string[];
    blockedConnections: string[];
};

export type PolicyLayerSource = 'deployment' | 'runtime' | 'token';

export type PolicyLayer = {
    source: PolicyLayerSource;
    rules: PolicyRules;
};

export type PolicyTraceOutcome = 'unrestricted' | 'allow_match' | 'allow_miss' | 'block_match';

export type PolicyTrace = {
    source: PolicyLayerSource;
    outcome: PolicyTraceOutcome;
    rule?: string;
};

export type PolicyEvaluation = {
    allowed: boolean;
    code?: 'action_not_allowed' | 'action_blocked' | 'proxy_not_allowed' | 'proxy_blocked';
    trace: PolicyTrace[];
};

export type PolicyEditorDraft = {
    rules: PolicyRules;
    actionAllowMode: AllowMode;
    proxyAllowMode: AllowMode;
};

export type PolicyDraftIssue = {
    field: keyof PolicyRules;
    code: 'required' | 'invalid' | 'too_long' | 'too_many';
    rule?: string;
};

export type PolicyProvider = {
    service: string;
    displayName: string;
    actions: { id: string; name: string }[];
};

export type ConnectionOption = {
    name: string;
    provider: string;
    status?: string;
};

export type ConnectionGrantDraft = {
    mode: AllowMode;
    names: string[];
};

export type PolicyToken = {
    id: number;
    name: string;
    tokenPrefix?: string;
    revoked: boolean;
    allowedActions: string[];
    blockedActions: string[];
    allowedProxies: string[];
    allowedTriggers: string[];
    allowedConnections: string[];
    createdAt?: string;
    lastUsedAt?: string;
    revokedAt?: string;
};

export const maxPolicyRules = 128;
export const maxPolicyRuleBytes = 256;
const connectionNamePattern = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;

function emptyPolicyRules(): PolicyRules {
    return {
        allowedActions: [],
        blockedActions: [],
        allowedProxies: [],
        blockedProxies: [],
        allowedTriggers: [],
        blockedTriggers: [],
        allowedConnections: [],
        blockedConnections: [],
    };
}

export function normalizePolicyRules(rules: Partial<PolicyRules> | null | undefined): PolicyRules {
    const base = emptyPolicyRules();
    if (!rules) {
        return base;
    }
    return {
        allowedActions: [...(rules.allowedActions ?? [])],
        blockedActions: [...(rules.blockedActions ?? [])],
        allowedProxies: [...(rules.allowedProxies ?? [])],
        blockedProxies: [...(rules.blockedProxies ?? [])],
        allowedTriggers: [...(rules.allowedTriggers ?? [])],
        blockedTriggers: [...(rules.blockedTriggers ?? [])],
        allowedConnections: [...(rules.allowedConnections ?? [])],
        blockedConnections: [...(rules.blockedConnections ?? [])],
    };
}

export function createPolicyEditorDraft(rules: Partial<PolicyRules> | null | undefined): PolicyEditorDraft {
    const cloned = normalizePolicyRules(rules);
    return {
        rules: cloned,
        actionAllowMode: cloned.allowedActions.length > 0 ? 'restricted' : 'unrestricted',
        proxyAllowMode: cloned.allowedProxies.length > 0 ? 'restricted' : 'unrestricted',
    };
}

export function policyRulesFromEditorDraft(draft: PolicyEditorDraft): PolicyRules {
    return {
        allowedActions: draft.actionAllowMode === 'restricted' ? [...draft.rules.allowedActions] : [],
        blockedActions: [...draft.rules.blockedActions],
        allowedProxies: draft.proxyAllowMode === 'restricted' ? [...draft.rules.allowedProxies] : [],
        blockedProxies: [...draft.rules.blockedProxies],
        allowedTriggers: [...(draft.rules.allowedTriggers ?? [])],
        blockedTriggers: [...(draft.rules.blockedTriggers ?? [])],
        allowedConnections: [...(draft.rules.allowedConnections ?? [])],
        blockedConnections: [...(draft.rules.blockedConnections ?? [])],
    };
}

export function policyEditorDraftEquals(left: PolicyEditorDraft, right: PolicyEditorDraft): boolean {
    if (left.actionAllowMode !== right.actionAllowMode || left.proxyAllowMode !== right.proxyAllowMode) {
        return false;
    }
    const fields: (keyof PolicyRules)[] = [
        'allowedActions',
        'blockedActions',
        'allowedProxies',
        'blockedProxies',
        'allowedTriggers',
        'blockedTriggers',
        'allowedConnections',
        'blockedConnections',
    ];
    return fields.every((field) => {
        const a = left.rules[field] ?? [];
        const b = right.rules[field] ?? [];
        return a.length === b.length && a.every((value, index) => value === b[index]);
    });
}

export function validatePolicyEditorDraft(draft: PolicyEditorDraft, includeProxies: boolean): PolicyDraftIssue[] {
    const rules = policyRulesFromEditorDraft(draft);
    const issues: PolicyDraftIssue[] = [];
    if (draft.actionAllowMode === 'restricted' && rules.allowedActions.length === 0) {
        issues.push({ field: 'allowedActions', code: 'required' });
    }
    if (includeProxies && draft.proxyAllowMode === 'restricted' && rules.allowedProxies.length === 0) {
        issues.push({ field: 'allowedProxies', code: 'required' });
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

export function policyRuleCandidates(providers: PolicyProvider[], resource: 'action' | 'proxy'): string[] {
    if (resource === 'proxy') {
        return ['*', ...providers.map((provider) => provider.service)];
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

export function isKnownPolicyRule(rule: string, resource: 'action' | 'proxy', providers: PolicyProvider[]): boolean {
    if (rule === '*') {
        return true;
    }
    if (resource === 'proxy') {
        const service = rule.endsWith('.*') ? rule.slice(0, -2) : rule;
        return providers.some((provider) => provider.service === service);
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

export function tokenGrantPayload(
    rules: PolicyRules,
    connections: ConnectionGrantDraft,
): {
    allowedActions: string[];
    blockedActions: string[];
    allowedProxies: string[];
    allowedTriggers: string[];
    allowedConnections: string[];
} {
    return {
        allowedActions: [...rules.allowedActions],
        blockedActions: [...rules.blockedActions],
        allowedProxies: [...rules.allowedProxies],
        allowedTriggers: [...(rules.allowedTriggers ?? [])],
        allowedConnections: allowedConnectionsFromDraft(connections),
    };
}
