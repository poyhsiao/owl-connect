const oauthCompletionChannelName = 'oomol-connect-oauth';

export type OAuthCompletionMessage = {
    type: 'oauth.completed';
    service: string;
};

export function publishOAuthCompletion(service: string): void {
    if (typeof BroadcastChannel === 'undefined') {
        return;
    }

    const channel = new BroadcastChannel(oauthCompletionChannelName);
    channel.postMessage({ type: 'oauth.completed', service } satisfies OAuthCompletionMessage);
    channel.close();
}

export function subscribeToOAuthCompletions(onComplete: (message: OAuthCompletionMessage) => void): () => void {
    if (typeof BroadcastChannel === 'undefined') {
        return () => {};
    }

    const channel = new BroadcastChannel(oauthCompletionChannelName);
    const handleMessage = (event: MessageEvent<unknown>): void => {
        if (isOAuthCompletionMessage(event.data)) {
            onComplete(event.data);
        }
    };
    channel.addEventListener('message', handleMessage);

    return () => channel.close();
}

function isOAuthCompletionMessage(value: unknown): value is OAuthCompletionMessage {
    if (typeof value !== 'object' || value === null) {
        return false;
    }
    const message = value as { type?: unknown; service?: unknown };
    return message.type === 'oauth.completed' && typeof message.service === 'string';
}
