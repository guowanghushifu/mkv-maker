import type { PropsWithChildren } from 'react';
import { Check, ChevronRight, Disc, Disc3, FileVideo, Languages, ListVideo, RotateCcw } from 'lucide-react';
import { Button } from './Button';
import { ThemeToggle } from './ThemeToggle';
import { getMessages, type Locale } from '../i18n';
import { cn } from '../lib/cn';
import type { Theme } from '../theme';

export type WorkflowStep = 'login' | 'scan' | 'bdinfo' | 'editor' | 'review';

type LayoutProps = PropsWithChildren<{
  currentStep: WorkflowStep;
  locale: Locale;
  onToggleLocale: () => void;
  theme?: Theme;
  onToggleTheme?: () => void;
  onBackToScan?: () => Promise<void> | void;
  backToScanDisabled?: boolean;
  showViewActiveJob?: boolean;
  onViewActiveJob?: () => void;
  context: {
    source: string;
    playlist: string;
    output: string;
    task: string;
  };
}>;

const shellSteps: Exclude<WorkflowStep, 'login'>[] = ['scan', 'bdinfo', 'editor', 'review'];

export function Layout({
  currentStep,
  locale,
  onToggleLocale,
  theme = 'light',
  onToggleTheme,
  onBackToScan,
  backToScanDisabled = false,
  showViewActiveJob = false,
  onViewActiveJob,
  context,
  children,
}: LayoutProps) {
  const text = getMessages(locale);
  const buildTime = import.meta.env.VITE_BUILD_TIME || text.layout.buildTimeFallback;
  const activeStep = currentStep === 'login' ? 'scan' : currentStep;
  const activeIndex = shellSteps.indexOf(activeStep);
  const showBackToScan =
    !!onBackToScan && (currentStep === 'bdinfo' || currentStep === 'editor' || currentStep === 'review');

  const hasSource = Boolean(context.source && context.source !== text.layout.pendingValue);
  const hasPlaylist = Boolean(context.playlist && context.playlist !== text.layout.pendingValue);
  const hasOutput = Boolean(context.output && context.output !== text.layout.pendingValue);
  const hasActiveTask = Boolean(
    context.task && context.task !== text.layout.readyState && context.task !== text.layout.lockedState
  );
  const showContextStrip = hasSource || hasPlaylist || hasOutput || hasActiveTask;

  return (
    <div className="min-h-dvh flex flex-col bg-zinc-50 dark:bg-zinc-950 overflow-x-clip">
      <header className="sticky top-0 z-30 border-b border-zinc-200/80 dark:border-zinc-800/80 bg-white/85 dark:bg-zinc-900/85 backdrop-blur-md pt-[env(safe-area-inset-top)]">
        <div className="max-w-6xl mx-auto px-2.5 sm:px-6 min-h-14 py-2 sm:py-0 flex flex-wrap items-center justify-between gap-x-2 sm:gap-x-3 gap-y-2">
          <div className="flex items-center gap-2 shrink-0">
            <Disc3 className="h-5 w-5 shrink-0 text-zinc-900 dark:text-zinc-100" aria-hidden="true" />
            <span className="font-semibold tracking-tight text-zinc-900 dark:text-zinc-100 text-sm sm:text-[15px] whitespace-nowrap">
              {text.layout.appTitle}
            </span>
          </div>

          <nav aria-label={text.layout.shellNavAria} className="hidden md:flex items-center">
            <ol className="flex items-center gap-1">
              {shellSteps.map((step, index) => {
                const isActive = step === activeStep;
                const isCompleted = index < activeIndex;
                return (
                  <li key={step} className="flex items-center">
                    {index > 0 ? (
                      <ChevronRight className="mx-1 h-3.5 w-3.5 text-zinc-300 dark:text-zinc-700 shrink-0" aria-hidden="true" />
                    ) : null}
                    <span
                      aria-current={isActive ? 'step' : undefined}
                      className={cn(
                        'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                        isActive && 'bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900',
                        !isActive && isCompleted && 'bg-zinc-100 text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300',
                        !isActive && !isCompleted && 'text-zinc-400 dark:text-zinc-500'
                      )}
                    >
                      {isCompleted ? (
                        <Check className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                      ) : (
                        <span className="tabular-nums opacity-75">{index + 1}</span>
                      )}
                      <span>{text.layout.steps[step]}</span>
                    </span>
                  </li>
                );
              })}
            </ol>
          </nav>

          <div className="flex flex-wrap items-center justify-end gap-1.5 sm:gap-2 ml-auto md:ml-0">
            {showViewActiveJob && onViewActiveJob ? (
              <Button
                variant="subtle"
                size="sm"
                onClick={onViewActiveJob}
                className="border-amber-200 bg-amber-50/90 text-amber-800 hover:bg-amber-100 hover:border-amber-300 dark:border-amber-800/70 dark:bg-amber-950/60 dark:text-amber-300 dark:hover:bg-amber-900/60 dark:hover:border-amber-700"
              >
                <span className="h-1.5 w-1.5 rounded-full bg-amber-500 animate-pulse" aria-hidden="true" />
                <span>{text.layout.viewActiveJob}</span>
              </Button>
            ) : null}
            {showBackToScan ? (
              <Button
                variant="subtle"
                size="sm"
                onClick={() => void onBackToScan()}
                disabled={backToScanDisabled}
              >
                <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
                <span>{text.layout.backToScan}</span>
              </Button>
            ) : null}
            {onToggleTheme ? <ThemeToggle theme={theme} locale={locale} onToggle={onToggleTheme} /> : null}
            <Button variant="ghost" size="sm" onClick={onToggleLocale}>
              <Languages className="h-3.5 w-3.5" aria-hidden="true" />
              <span>{text.layout.localeToggle}</span>
            </Button>
          </div>
        </div>

        <div className="md:hidden border-t border-zinc-100 dark:border-zinc-800 px-2.5 py-1.5">
          <ol className="grid grid-cols-4 gap-1" aria-label={text.layout.shellNavAria}>
            {shellSteps.map((step, index) => {
              const isActive = step === activeStep;
              const isCompleted = index < activeIndex;
              return (
                <li key={step}>
                  <span
                    aria-current={isActive ? 'step' : undefined}
                    className={cn(
                      'flex items-center justify-center gap-1 rounded-sm py-1 px-1.5 text-[11px] font-medium truncate',
                      isActive && 'bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900',
                      !isActive && isCompleted && 'bg-zinc-100 text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300',
                      !isActive && !isCompleted && 'text-zinc-400 dark:text-zinc-500'
                    )}
                  >
                    {isCompleted ? (
                      <Check className="h-3 w-3 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                    ) : (
                      <span className="tabular-nums opacity-75">{index + 1}</span>
                    )}
                    <span className="truncate">{text.layout.steps[step]}</span>
                  </span>
                </li>
              );
            })}
          </ol>
        </div>
      </header>

      {showContextStrip ? (
        <section aria-label={text.layout.contextAria} className="max-w-6xl mx-auto w-full px-2.5 sm:px-6 pt-2.5 sm:pt-4">
          <div className="flex flex-wrap items-center gap-x-3 sm:gap-x-4 gap-y-1 sm:gap-y-1.5 rounded-md border border-zinc-200/70 dark:border-zinc-800 bg-white/80 dark:bg-zinc-900/80 px-2.5 sm:px-3.5 py-1.5 sm:py-2 text-xs text-zinc-600 dark:text-zinc-400">
            {hasSource ? (
              <div className="flex items-center gap-1.5 min-w-0" title={context.source}>
                <Disc className="h-3.5 w-3.5 shrink-0 text-zinc-400 dark:text-zinc-500" aria-hidden="true" />
                <span className="sr-only">{text.layout.contextLabels.source}:</span>
                <span className="font-medium text-zinc-800 dark:text-zinc-200 truncate max-w-[13rem] sm:max-w-xs">
                  {context.source}
                </span>
              </div>
            ) : null}
            {hasPlaylist ? (
              <div className="flex items-center gap-1.5 min-w-0" title={context.playlist}>
                <ListVideo className="h-3.5 w-3.5 shrink-0 text-zinc-400 dark:text-zinc-500" aria-hidden="true" />
                <span className="sr-only">{text.layout.contextLabels.playlist}:</span>
                <span className="font-mono text-zinc-700 dark:text-zinc-300">{context.playlist}</span>
              </div>
            ) : null}
            {hasOutput ? (
              <div className="flex items-center gap-1.5 min-w-0" title={context.output}>
                <FileVideo className="h-3.5 w-3.5 shrink-0 text-zinc-400 dark:text-zinc-500" aria-hidden="true" />
                <span className="sr-only">{text.layout.contextLabels.output}:</span>
                <span className="font-mono text-zinc-700 dark:text-zinc-300 truncate max-w-[14rem] sm:max-w-sm">
                  {context.output}
                </span>
              </div>
            ) : null}
            {hasActiveTask ? (
              <span className="ml-auto inline-flex items-center rounded-full bg-zinc-100 dark:bg-zinc-800 px-2 py-0.5 text-[11px] font-medium text-zinc-700 dark:text-zinc-300">
                {context.task}
              </span>
            ) : null}
          </div>
        </section>
      ) : null}

      <main className="flex-1 w-full max-w-6xl mx-auto px-2.5 sm:px-6 py-3 sm:py-6">{children}</main>

      <footer className="w-full max-w-6xl mx-auto px-2.5 sm:px-6 py-3 sm:py-4 pb-[max(1rem,env(safe-area-inset-bottom))] text-right text-xs text-zinc-400 dark:text-zinc-500 tabular-nums">
        {text.layout.buildTimeTitle}: {buildTime}
      </footer>
    </div>
  );
}
