export type Theme = 'light' | 'dark';

export const themeStorageKey = 'mkv-maker-theme';

export const THEME_COLORS: Record<Theme, string> = {
  light: '#fafafa',
  dark: '#09090b',
};

/** Loads an explicitly saved theme preference from localStorage, if valid. */
export function loadStoredTheme(): Theme | null {
  if (typeof window === 'undefined') {
    return null;
  }
  try {
    const stored = window.localStorage.getItem(themeStorageKey);
    if (stored === 'light' || stored === 'dark') {
      return stored;
    }
    return null;
  } catch {
    return null;
  }
}

/** Persists the user's explicit theme preference to localStorage. */
export function saveStoredTheme(theme: Theme): void {
  if (typeof window === 'undefined') {
    return;
  }
  try {
    window.localStorage.setItem(themeStorageKey, theme);
  } catch {
    // Ignore storage quota or privacy-mode restrictions.
  }
}

/** Detects the operating system's preferred color scheme, defaulting to light. */
export function getSystemTheme(): Theme {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  return 'light';
}

/** Resolves the initial theme from stored preference or OS fallback. */
export function resolveInitialTheme(): Theme {
  return loadStoredTheme() ?? getSystemTheme();
}

/** Applies the active theme class and theme-color metadata to the document. */
export function applyTheme(theme: Theme): void {
  if (typeof document === 'undefined') {
    return;
  }
  document.documentElement.classList.toggle('dark', theme === 'dark');
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    meta.setAttribute('content', THEME_COLORS[theme]);
  }
}
