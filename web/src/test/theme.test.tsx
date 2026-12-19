import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ThemeToggle } from '../components/ThemeToggle';
import {
  THEME_COLORS,
  applyTheme,
  loadStoredTheme,
  resolveInitialTheme,
  saveStoredTheme,
  themeStorageKey,
} from '../theme';
import { useTheme } from '../useTheme';

function installMatchMediaMock(initialMatches: boolean) {
  let matches = initialMatches;
  const listeners = new Set<(event: MediaQueryListEvent) => void>();

  const mediaQuery = {
    get matches() {
      return matches;
    },
    media: '(prefers-color-scheme: dark)',
    onchange: null,
    addEventListener: vi.fn((type: string, listener: EventListenerOrEventListenerObject) => {
      if (type === 'change' && typeof listener === 'function') {
        listeners.add(listener as (event: MediaQueryListEvent) => void);
      }
    }),
    removeEventListener: vi.fn((type: string, listener: EventListenerOrEventListenerObject) => {
      if (type === 'change' && typeof listener === 'function') {
        listeners.delete(listener as (event: MediaQueryListEvent) => void);
      }
    }),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  };

  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    writable: true,
    value: vi.fn().mockImplementation(() => mediaQuery),
  });

  return {
    triggerChange(nextMatches: boolean) {
      matches = nextMatches;
      const event = { matches: nextMatches, media: '(prefers-color-scheme: dark)' } as MediaQueryListEvent;
      for (const listener of listeners) {
        listener(event);
      }
    },
  };
}

afterEach(() => {
  window.localStorage.clear();
  document.documentElement.classList.remove('dark');
  document.querySelector('meta[name="theme-color"]')?.remove();
  // @ts-expect-error test cleanup for optional matchMedia in jsdom
  delete window.matchMedia;
  vi.restoreAllMocks();
});

describe('theme utilities', () => {
  it('loads and saves valid themes and rejects invalid stored values', () => {
    expect(loadStoredTheme()).toBeNull();

    saveStoredTheme('dark');
    expect(window.localStorage.getItem(themeStorageKey)).toBe('dark');
    expect(loadStoredTheme()).toBe('dark');

    saveStoredTheme('light');
    expect(loadStoredTheme()).toBe('light');

    window.localStorage.setItem(themeStorageKey, 'sepia');
    expect(loadStoredTheme()).toBeNull();
  });

  it('resolves initial theme from stored preference, OS preference, or light fallback', () => {
    // Without matchMedia or stored value, falls back to light
    expect(resolveInitialTheme()).toBe('light');

    // System dark preference is used when nothing valid is stored
    installMatchMediaMock(true);
    expect(resolveInitialTheme()).toBe('dark');

    // Invalid stored value still falls back to system preference
    window.localStorage.setItem(themeStorageKey, 'invalid');
    expect(resolveInitialTheme()).toBe('dark');

    // Explicit light preference overrides system dark preference
    saveStoredTheme('light');
    expect(resolveInitialTheme()).toBe('light');

    // System light preference when nothing stored
    window.localStorage.clear();
    installMatchMediaMock(false);
    expect(resolveInitialTheme()).toBe('light');
  });

  it('applies dark class on html and updates theme-color meta tag', () => {
    const meta = document.createElement('meta');
    meta.setAttribute('name', 'theme-color');
    meta.setAttribute('content', THEME_COLORS.light);
    document.head.appendChild(meta);

    applyTheme('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(meta.getAttribute('content')).toBe(THEME_COLORS.dark);

    applyTheme('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(meta.getAttribute('content')).toBe(THEME_COLORS.light);
  });
});

describe('useTheme', () => {
  it('toggles theme, updates html class, and persists preference to localStorage', () => {
    installMatchMediaMock(false);
    const { result } = renderHook(() => useTheme());

    expect(result.current.theme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(window.localStorage.getItem(themeStorageKey)).toBeNull();

    act(() => {
      result.current.toggleTheme();
    });

    expect(result.current.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(window.localStorage.getItem(themeStorageKey)).toBe('dark');

    act(() => {
      result.current.toggleTheme();
    });

    expect(result.current.theme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(window.localStorage.getItem(themeStorageKey)).toBe('light');
  });

  it('tracks OS color scheme changes until user explicitly toggles a preference', () => {
    const media = installMatchMediaMock(false);
    const { result } = renderHook(() => useTheme());

    expect(result.current.theme).toBe('light');

    act(() => {
      media.triggerChange(true);
    });
    expect(result.current.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    // Explicit toggle persists preference and stops following OS changes
    act(() => {
      result.current.toggleTheme();
    });
    expect(result.current.theme).toBe('light');
    expect(window.localStorage.getItem(themeStorageKey)).toBe('light');

    act(() => {
      media.triggerChange(true);
    });
    expect(result.current.theme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
  });
});

describe('ThemeToggle', () => {
  it('renders localized accessible labels for light and dark states and invokes onToggle', () => {
    const onToggle = vi.fn();
    const { rerender } = render(<ThemeToggle theme="light" locale="zh" onToggle={onToggle} />);

    const zhLightBtn = screen.getByRole('button', { name: '切换到深色主题' });
    expect(zhLightBtn).toHaveTextContent('深色');
    fireEvent.click(zhLightBtn);
    expect(onToggle).toHaveBeenCalledTimes(1);

    rerender(<ThemeToggle theme="dark" locale="zh" onToggle={onToggle} />);
    const zhDarkBtn = screen.getByRole('button', { name: '切换到浅色主题' });
    expect(zhDarkBtn).toHaveTextContent('浅色');

    rerender(<ThemeToggle theme="light" locale="en" onToggle={onToggle} />);
    const enLightBtn = screen.getByRole('button', { name: 'Switch to dark theme' });
    expect(enLightBtn).toHaveTextContent('Dark');

    rerender(<ThemeToggle theme="dark" locale="en" onToggle={onToggle} />);
    const enDarkBtn = screen.getByRole('button', { name: 'Switch to light theme' });
    expect(enDarkBtn).toHaveTextContent('Light');
  });
});
