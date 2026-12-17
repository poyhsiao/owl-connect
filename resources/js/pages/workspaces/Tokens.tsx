import { Form, Link, usePage } from '@inertiajs/react';

type Token = {
    id: number;
    name: string;
    token_prefix: string;
    revoked_at: string | null;
    last_used_at: string | null;
    created_at: string;
};

type Workspace = { id: number; name: string };

type PageProps = {
    workspace: Workspace;
    tokens: Token[];
    newToken: string | null;
    status?: string | null;
};

export default function Tokens() {
    const { workspace, tokens, newToken, status } = usePage<PageProps>().props;

    return (
        <main style={{ maxWidth: 720, margin: '40px auto', fontFamily: 'sans-serif' }}>
            <h1>Runtime tokens — {workspace.name}</h1>
            {status ? <p>{status}</p> : null}
            {newToken ? (
                <div style={{ border: '1px solid #b00', padding: 12, marginBottom: 16 }}>
                    <strong>New token (shown once — copy it now):</strong>
                    <code style={{ display: 'block', marginTop: 8, wordBreak: 'break-all' }}>{newToken}</code>
                </div>
            ) : null}
            <ul>
                {tokens.map((t) => (
                    <li key={t.id}>
                        {t.name} <code>{t.token_prefix}…</code>
                        {t.revoked_at ? ' (revoked)' : ''}
                        {t.last_used_at ? ` · last used ${t.last_used_at}` : ''}
                        {!t.revoked_at ? (
                            <Form
                                method="post"
                                action={`/workspaces/${workspace.id}/tokens/${t.id}/revoke`}
                                style={{ display: 'inline', marginLeft: 8 }}
                            >
                                <button type="submit">Revoke</button>
                            </Form>
                        ) : null}
                    </li>
                ))}
            </ul>
            <Form method="post" action={`/workspaces/${workspace.id}/tokens`}>
                {({ processing }: { processing: boolean }) => (
                    <>
                        <label>
                            Name <input name="name" required placeholder="e.g. CI pipeline" />
                        </label>{' '}
                        <button type="submit" disabled={processing}>
                            Create token
                        </button>
                    </>
                )}
            </Form>
            <p>
                <Link href="/dashboard">Back to dashboard</Link>
            </p>
        </main>
    );
}
