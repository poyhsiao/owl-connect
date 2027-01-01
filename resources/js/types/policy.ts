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
    connectionAllowMode: AllowMode;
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

export type TokenGrantPayload = {
    allowedActions: string[];
    blockedActions: string[];
    allowedProxies: string[];
    allowedTriggers: string[];
    allowedConnections: string[];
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
    lastUsedAt?: string;
};
