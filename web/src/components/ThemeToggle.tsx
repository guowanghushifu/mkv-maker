import { Moon, Sun } from 'lucide-react';
import { getMessages, type Locale } from '../i18n';
import { cn } from '../lib/cn';
import type { Theme } from '../theme';
import { Button } from './Button';

type ThemeToggleProps = {
  theme: Theme;
  locale: Locale;
  onToggle: () => void;
  className?: string;
};

/** Renders a localized button to toggle between light and dark themes. */
export function ThemeToggle({ theme, locale, onToggle, className }: ThemeToggleProps) {
  const text = getMessages(locale);
  const isDark = theme === 'dark';
  const ariaLabel = isDark ? text.layout.themeToLight : text.layout.themeToDark;
  const shortLabel = isDark ? text.layout.themeLight : text.layout.themeDark;

  return (
    <Button
      variant="ghost"
      size="sm"
      onClick={onToggle}
      aria-label={ariaLabel}
      title={ariaLabel}
      className={cn('px-2 sm:px-2.5', className)}
    >
      {isDark ? (
        <Sun className="h-3.5 w-3.5" aria-hidden="true" />
      ) : (
        <Moon className="h-3.5 w-3.5" aria-hidden="true" />
      )}
      <span className="hidden sm:inline" aria-hidden="true">
        {shortLabel}
      </span>
    </Button>
  );
}
