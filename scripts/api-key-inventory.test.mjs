import assert from 'node:assert/strict';
import test from 'node:test';

import { classifyInline, classifyProxyAuth, extractProxyAuth } from './api-key-inventory.mjs';

test('proxy authorization prefixes map to bearer, basic, and custom authorization schemes', () => {
    assert.deepEqual(
        classifyProxyAuth({ type: 'api_key_authorization', prefix: 'Bearer ' }).category,
        'authorization_bearer',
    );
    assert.equal(
        classifyProxyAuth({ type: 'api_key_authorization', prefix: 'Token ' }).category,
        'authorization_header',
    );
    assert.equal(classifyProxyAuth({ type: 'api_key_authorization', prefix: 'Basic ' }).category, 'basic_auth');
});

test('proxy header splits standard Authorization from custom header names', () => {
    const authorization = classifyProxyAuth({ type: 'api_key_header', name: 'Authorization' });
    assert.equal(authorization.category, 'authorization_header');
    assert.deepEqual(authorization.headerNames, ['Authorization']);

    const custom = classifyProxyAuth({ type: 'api_key_header', name: 'Key' });
    assert.equal(custom.category, 'custom_header');
    assert.deepEqual(custom.headerNames, ['Key']);
    assert.match(custom.detail, /Key/);
});

test('proxy query, body, and basic auth keep parameter names and fallback notes', () => {
    const query = classifyProxyAuth({ type: 'api_key_query', name: 'api_key' });
    assert.equal(query.category, 'query_parameter');
    assert.deepEqual(query.queryParameterNames, ['api_key']);

    const mixed = classifyProxyAuth({
        type: 'api_key_query_or_json_body',
        name: 'api_key',
        bodyMethods: ['POST'],
    });
    assert.equal(mixed.category, 'request_body');
    assert.match(mixed.detail, /POST/);
    assert.match(mixed.detail, /query/);

    const basic = classifyProxyAuth({ type: 'api_key_basic', suffix: ':' });
    assert.equal(basic.category, 'basic_auth');
    assert.match(basic.detail, /Basic/);
    assert.match(basic.detail, /:/);
});

test('credential_headers reports primary category and every header', () => {
    const bearer = classifyProxyAuth({
        type: 'credential_headers',
        headers: [
            { name: 'authorization', source: { type: 'api_key' }, prefix: 'Bearer ' },
            { name: 'x-workspace-id', source: { type: 'credential_value', name: 'workspaceId' }, optional: true },
        ],
    });
    assert.equal(bearer.category, 'authorization_bearer');
    assert.deepEqual(bearer.headerNames, ['authorization', 'x-workspace-id']);
    assert.match(bearer.detail, /x-workspace-id/);

    const custom = classifyProxyAuth({
        type: 'credential_headers',
        headers: [
            { name: 'X-Api-Key', source: { type: 'api_key' } },
            { name: 'X-Api-Password', source: { type: 'credential_value', name: 'apiPassword' } },
        ],
    });
    assert.equal(custom.category, 'custom_header');
    assert.deepEqual(custom.headerNames, ['X-Api-Key', 'X-Api-Password']);
});

test('extractProxyAuth finds the auth object even with nested braces and strings', () => {
    const source = `
    export const proxy = defineProviderProxy({
      service: "demo",
      baseUrl: "https://example.test",
      customizeRequest({ headers }) {
        headers.set("x-note", "}");
      },
      auth: { type: "api_key_header", name: "X-Demo-Key" },
    });
  `;
    assert.deepEqual(extractProxyAuth(source), {
        type: 'api_key_header',
        name: 'X-Demo-Key',
    });
});

test('inline classification handles common Basic/Bearer helpers and explicit overrides', () => {
    const basic = classifyInline(
        'demo_basic',
        'headers.set("authorization", `Basic ${Buffer.from(`${username}:${credential.apiKey}`).toString("base64")}`);',
    );
    assert.equal(basic.category, 'basic_auth');

    const bearer = classifyInline('demo_bearer', 'headers.set("authorization", `Bearer ${credential.apiKey}`);');
    assert.equal(bearer.category, 'authorization_bearer');

    const exchange = classifyInline('airmeet', 'headers["x-airmeet-access-token"] = auth.token;');
    assert.equal(exchange.category, 'custom_auth');
    assert.match(exchange.detail, /x-airmeet-access-token/);

    assert.throws(() => classifyInline('mystery_provider', 'doSomething(apiKey)'), /unclassified inline provider/);
});
