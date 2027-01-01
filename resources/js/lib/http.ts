export async function postJson<T>(url: string, body: unknown): Promise<T> {
    const csrf = document.querySelector('meta[name="csrf-token"]')?.getAttribute('content') ?? '';
    const response = await fetch(url, {
        method: 'POST',
        credentials: 'same-origin',
        headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-Requested-With': 'XMLHttpRequest',
            ...(csrf ? { 'X-CSRF-TOKEN': csrf } : {}),
        },
        body: JSON.stringify(body),
    });
    const text = await response.text();
    let data: Record<string, unknown> | null = null;
    if (text) {
        try {
            data = JSON.parse(text) as Record<string, unknown>;
        } catch {
            data = null;
        }
    }
    if (!response.ok) {
        const errors = data?.errors;
        const errorMessages = errors && typeof errors === 'object' ? Object.values(errors).flat() : [];
        const message =
            (typeof data?.error === 'string' && data.error) ||
            (typeof data?.message === 'string' && data.message) ||
            (errorMessages.find((value): value is string => typeof value === 'string') ?? '') ||
            `Request failed (${response.status})`;
        throw new Error(message);
    }
    return data as T;
}
