import { Form, Link, usePage } from '@inertiajs/react';

type Workspace = { id: number; name: string };

type Connection = {
    id: number;
    provider: string;
    name: string;
    auth_type: string;
    status: string;
    revision: number;
};

type Request = {
    id: number;
    provider: string;
    name: string;
    kind: string;
    status: string;
    expires_at: string;
    error_code: string | null;
};

type Retirement = {
    id: number;
    provider: string;
    name: string;
    generation: number;
    reason: string | null;
    retired_by: number | null;
    revocation_outcome?: string | null;
};

type PageProps = {
    workspace: Workspace;
    connections: Connection[];
    requests: Request[];
    retirements: Retirement[];
    requestState: string | null;
    status?: string;
    errors?: Record<string, string>;
};

const cell = { borderBottom: '1px solid #eee', padding: '6px 8px', textAlign: 'left' as const };

export default function Connections() {
    const page = usePage<PageProps>();
    const { workspace, connections, requests, retirements, requestState, errors } = page.props;
    const statusMessage = typeof page.flash?.status === 'string' ? page.flash.status : page.props.status;
    const errorMessage = typeof page.flash?.error === 'string' ? page.flash.error : undefined;

    return (
        <main style={{ maxWidth: 860, margin: '40px auto', fontFamily: 'sans-serif' }}>
            <h1>Connections — {workspace.name}</h1>
            {statusMessage ? <p role="status">{statusMessage}</p> : null}
            {errorMessage ? (
                <p role="alert" style={{ color: '#b00' }}>
                    {errorMessage}
                </p>
            ) : null}
            {errors?.connection ? <p style={{ color: '#b00' }}>{errors.connection}</p> : null}
            {errors?.credentials ? <p style={{ color: '#b00' }}>{errors.credentials}</p> : null}

            <h2>Connections</h2>
            <table style={{ width: '100%', borderCollapse: 'collapse' }}>
                <thead>
                    <tr>
                        <th style={cell}>Provider</th>
                        <th style={cell}>Name</th>
                        <th style={cell}>Status</th>
                        <th style={cell}>Revision</th>
                        <th style={cell}>Rotate</th>
                        <th style={cell}>Retire</th>
                    </tr>
                </thead>
                <tbody>
                    {connections.map((c) => (
                        <tr key={c.id}>
                            <td style={cell}>{c.provider}</td>
                            <td style={cell}>{c.name}</td>
                            <td style={cell}>
                                <span
                                    style={
                                        c.status === 'reauth_required' ? { color: '#b00', fontWeight: 600 } : undefined
                                    }
                                >
                                    {c.status}
                                </span>
                            </td>
                            <td style={cell}>{c.revision}</td>
                            <td style={cell}>
                                {c.status === 'retired' ? null : (
                                    <Form method="post" action={`/console/connections/${c.id}/credential`}>
                                        <input type="hidden" name="revision" value={c.revision} />
                                        <input name="credentials" required placeholder="new credential" />
                                        <button type="submit">Rotate</button>
                                    </Form>
                                )}
                            </td>
                            <td style={cell}>
                                {c.status === 'retired' ? null : (
                                    <Form method="post" action={`/console/connections/${c.id}/retire`}>
                                        <button type="submit">Retire</button>
                                    </Form>
                                )}
                            </td>
                        </tr>
                    ))}
                </tbody>
            </table>

            <h2 style={{ marginTop: 32 }}>Connection requests</h2>
            {requestState ? (
                <Form method="post" action="/console/connections/requests/complete" style={{ marginBottom: 12 }}>
                    <input type="hidden" name="state" value={requestState} />
                    <button type="submit">Complete pending request</button>
                </Form>
            ) : null}
            <ul>
                {requests.map((req) => (
                    <li key={req.id}>
                        {req.provider}/{req.name} · {req.kind} · {req.status}
                        {req.error_code ? ` (${req.error_code})` : ''}
                        {req.status === 'initiated' ? ` · expires ${req.expires_at}` : ''}
                    </li>
                ))}
            </ul>
            <Form method="post" action="/console/connections/requests">
                <label>
                    Provider <input name="provider" required placeholder="example" />
                </label>{' '}
                <label>
                    Name <input name="name" placeholder="default" />
                </label>{' '}
                <label>
                    Credential <input name="value" placeholder="leave empty for OAuth2" />
                </label>{' '}
                <label>
                    Authorization options <input name="authorization_options[]" placeholder="comma-separated" />
                </label>{' '}
                <button type="submit">Start request</button>
            </Form>

            <h2 style={{ marginTop: 32 }}>Retirement records</h2>
            {retirements.length === 0 ? (
                <p>No retirement records.</p>
            ) : (
                <ul>
                    {retirements.map((r) => (
                        <li key={r.id}>
                            {r.provider}/{r.name} · generation {r.generation}
                            {r.revocation_outcome ? ` · revocation ${r.revocation_outcome}` : ''}
                            {r.reason ? ` · ${r.reason}` : ''}
                        </li>
                    ))}
                </ul>
            )}

            <p>
                <Link href="/dashboard">Back to dashboard</Link>
            </p>
        </main>
    );
}
