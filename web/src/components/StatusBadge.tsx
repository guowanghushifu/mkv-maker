import type { JobStatus } from '../api/types';
import { getMessages, type Locale } from '../i18n';
import { cn } from '../lib/cn';

type StatusBadgeProps = {
  status: JobStatus;
  locale?: Locale;
};

const statusConfig: Record<JobStatus, { pill: string; dot: string }> = {
  running: {
    pill: 'bg-amber-50 text-amber-700 ring-amber-200/80 dark:bg-amber-950/60 dark:text-amber-300 dark:ring-amber-500/30',
    dot: 'bg-amber-500 animate-pulse',
  },
  succeeded: {
    pill: 'bg-emerald-50 text-emerald-700 ring-emerald-200/80 dark:bg-emerald-950/60 dark:text-emerald-300 dark:ring-emerald-500/30',
    dot: 'bg-emerald-500',
  },
  failed: {
    pill: 'bg-red-50 text-red-700 ring-red-200/80 dark:bg-red-950/60 dark:text-red-300 dark:ring-red-500/30',
    dot: 'bg-red-500',
  },
};

export function StatusBadge({ status, locale = 'zh' }: StatusBadgeProps) {
  const text = getMessages(locale);
  const styles = statusConfig[status];

  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset whitespace-nowrap',
        styles.pill
      )}
    >
      <span className={cn('h-1.5 w-1.5 rounded-full', styles.dot)} aria-hidden="true" />
      {text.status[status]}
    </span>
  );
}
