import assert from 'node:assert/strict';
import test from 'node:test';

import {
    buildCliClientSetup,
    buildMcpClientConfig,
    buildPowerShellClientSetup,
    buildSdkClientSetup,
    normalizeGatewayUrl,
    shellSingleQuote,
} from '../resources/js/lib/client-onboarding.ts';

test('normalizeGatewayUrl accepts reverse-proxy prefixes and strips trailing slashes', () => {
    assert.equal(normalizeGatewayUrl('  https://connect.example.com/oomol///  '), 'https://connect.example.com/oomol');
    assert.equal(normalizeGatewayUrl('http://localhost:3000'), 'http://localhost:3000');
});

test('normalizeGatewayUrl rejects non-HTTP, credentials, query and fragment', () => {
    for (const value of [
        'javascript:alert(1)',
        'https://user:pass@example.com',
        'https://example.com?token=secret',
        'https://example.com/#frag',
        'not-a-url',
        '',
    ]) {
        assert.equal(normalizeGatewayUrl(value), undefined, value);
    }
});

test('shellSingleQuote escapes single quotes without evaluating substitutions', () => {
    assert.equal(shellSingleQuote("a'b$(id)"), "'a'\\''b$(id)'");
});

test('client setup snippets switch between token and no-auth modes', () => {
    const url = 'https://connect.example.com';
    const mcpAuth = JSON.parse(buildMcpClientConfig(url, true));
    assert.equal(mcpAuth.mcpServers['open-connector'].headers.Authorization, 'Bearer <RUNTIME_TOKEN>');
    assert.equal(buildMcpClientConfig(url, false).includes('Authorization'), false);

    assert.equal(
        buildCliClientSetup(url, true),
        "export OO_CONNECTOR_URL='https://connect.example.com'\nexport OO_CONNECTOR_TOKEN='<RUNTIME_TOKEN>'",
    );
    assert.equal(
        buildCliClientSetup(url, false),
        "export OO_CONNECTOR_URL='https://connect.example.com'\nunset OO_CONNECTOR_TOKEN",
    );

    assert.equal(
        buildPowerShellClientSetup("https://a'b.example", false),
        "$env:OO_CONNECTOR_URL = 'https://a''b.example'\nRemove-Item Env:OO_CONNECTOR_TOKEN -ErrorAction SilentlyContinue",
    );
    assert.equal(
        buildSdkClientSetup(url, true).includes('runtimeToken: process.env.OOMOL_CONNECT_RUNTIME_TOKEN,'),
        true,
    );
    assert.equal(buildSdkClientSetup(url, false).includes('runtimeToken'), false);
});
