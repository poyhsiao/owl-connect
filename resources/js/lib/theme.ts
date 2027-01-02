import { useCallback, useEffect, useSyncExternalStore } from 'react';

export type ThemeMode = 'auto' | 'light' | 'dark';
export type ResolvedThemeMode = 'light' | 'dark';

type ThemeSnapshot = {
    theme: ThemeMode;
    resolvedTheme: ResolvedThemeMode;
};

const themeStorageKey = 'oomol-connect.theme-mode';
const darkSchemeQuery = '(prefers-color-scheme: dark)';
const fallbackSnapshot: ThemeSnapshot = { theme: 'auto', resolvedTheme: 'light' };

const listeners = new Set<() => void>();
let snapshot: ThemeSnapshot | null = null;
let listening = false;

function getInitialTheme(): ThemeMode {
    if (typeof window === 'undefined') {
        return 'auto';
    }

    const stored = window.localStorage.getItem(themeStorageKey);
    return stored === 'auto' || stored === 'light' || stored === 'dark' ? stored : 'auto';
}

function getSystemTheme(): ResolvedThemeMode {
    if (typeof window === 'undefined') {
        return 'light';
    }

    return window.matchMedia(darkSchemeQuery).matches ? 'dark' : 'light';
}

function resolveTheme(theme: ThemeMode): ResolvedThemeMode {
    return theme === 'auto' ? getSystemTheme() : theme;
}

function applyTheme(theme: ResolvedThemeMode): void {
    if (typeof document === 'undefined') {
        return;
    }

    document.documentElement.classList.toggle('dark', theme === 'dark');
}

function createSnapshot(): ThemeSnapshot {
    const theme = getInitialTheme();
    return { theme, resolvedTheme: resolveTheme(theme) };
}

function getSnapshot(): ThemeSnapshot {
    snapshot ??= createSnapshot();
    return snapshot;
}

function syncSnapshot(): void {
    const next = createSnapshot();
    const previous = snapshot;
    applyTheme(next.resolvedTheme);
    if (previous?.theme === next.theme && previous.resolvedTheme === next.resolvedTheme) {
        return;
    }
    snapshot = next;
    listeners.forEach((listener) => listener());
}

function ensureListeners(): void {
    if (listening || typeof window === 'undefined') {
        return;
    }

    window.addEventListener('storage', (event) => {
        if (event.key === themeStorageKey) {
            syncSnapshot();
        }
    });
    window.matchMedia(darkSchemeQuery).addEventListener('change', syncSnapshot);
    listening = true;
}

function subscribe(listener: () => void): () => void {
    ensureListeners();
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
}

export function useThemeMode(): {
    theme: ThemeMode;
    resolvedTheme: ResolvedThemeMode;
    setTheme: (nextTheme: ThemeMode) => void;
} {
    const current = useSyncExternalStore(subscribe, getSnapshot, () => fallbackSnapshot);

    useEffect(() => {
        applyTheme(current.resolvedTheme);
    }, [current.resolvedTheme]);

    const setTheme = useCallback((nextTheme: ThemeMode) => {
        if (typeof window === 'undefined') {
            return;
        }
        window.localStorage.setItem(themeStorageKey, nextTheme);
        snapshot = { theme: nextTheme, resolvedTheme: resolveTheme(nextTheme) };
        applyTheme(snapshot.resolvedTheme);
        listeners.forEach((listener) => listener());
    }, []);

    return { theme: current.theme, resolvedTheme: current.resolvedTheme, setTheme };
}
