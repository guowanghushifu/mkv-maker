import { useMemo, useState } from 'react';
import {
  AlertCircle,
  ArrowRight,
  ArrowUpDown,
  Check,
  Clock,
  HardDrive,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import type { SourceEntry } from '../../api/types';
import { Button } from '../../components/Button';
import { getMessages, type Locale } from '../../i18n';
import { cn } from '../../lib/cn';

type ScanPageProps = {
  locale?: Locale;
  loading: boolean;
  error?: string | null;
  sources: SourceEntry[];
  selectedSourceId: string | null;
  onScan: () => Promise<void> | void;
  onSelectSource: (sourceId: string) => void;
  onNext: () => void;
};

function formatBytes(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  if (bytes < 1024 * 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
}

function formatModifiedDate(value: string, locale: Locale): string {
  return new Date(value).toLocaleString(locale === 'zh' ? 'zh-CN' : 'en-US', {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function ScanPage({
  locale = 'zh',
  loading,
  error,
  sources,
  selectedSourceId,
  onScan,
  onSelectSource,
  onNext,
}: ScanPageProps) {
  const text = getMessages(locale);
  const [searchQuery, setSearchQuery] = useState('');
  const [sortBy, setSortBy] = useState<'modified' | 'name'>('modified');

  const visibleSources = useMemo(() => {
    const query = searchQuery.trim().toLowerCase();
    const filtered = query
      ? sources.filter(
          (source) =>
            source.name.toLowerCase().includes(query) ||
            source.path.toLowerCase().includes(query)
        )
      : [...sources];

    filtered.sort((a, b) => {
      if (sortBy === 'name') {
        return a.name.localeCompare(b.name);
      }
      const timeA = Date.parse(a.modifiedAt);
      const timeB = Date.parse(b.modifiedAt);
      return (Number.isFinite(timeB) ? timeB : 0) - (Number.isFinite(timeA) ? timeA : 0);
    });
    return filtered;
  }, [searchQuery, sortBy, sources]);

  const typeLabel = (type: SourceEntry['type']) => {
    if (type === 'bdmv') {
      return text.scan.typeBDMV;
    }
    if (type === 'iso') {
      return text.scan.typeISO;
    }
    return type;
  };

  return (
    <section className="space-y-3 sm:space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 sm:gap-3">
        <div className="flex items-center gap-2 min-w-0">
          <h1 className="text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-100">{text.scan.title}</h1>
          {sources.length > 0 ? (
            <span className="inline-flex items-center rounded-full bg-zinc-100 dark:bg-zinc-800 px-2 py-0.5 text-xs font-medium text-zinc-600 dark:text-zinc-300 tabular-nums">
              {sources.length}
            </span>
          ) : null}
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant={sources.length === 0 ? 'primary' : 'subtle'}
            onClick={() => void onScan()}
            disabled={loading}
          >
            <RefreshCw className={cn('h-4 w-4', loading && 'animate-spin')} aria-hidden="true" />
            <span>{loading ? text.scan.scanningButton : text.scan.scanButton}</span>
          </Button>
          <Button variant="primary" onClick={onNext} disabled={!selectedSourceId}>
            <span>{text.scan.nextButton}</span>
            <ArrowRight className="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
      </div>

      {error ? (
        <div
          role="alert"
          className="flex items-start gap-2 rounded-md border border-red-200 dark:border-red-900/70 bg-red-50/70 dark:bg-red-950/50 px-2.5 sm:px-3.5 py-2 sm:py-2.5 text-xs text-red-700 dark:text-red-300"
        >
          <AlertCircle className="h-4 w-4 shrink-0 mt-0.5" aria-hidden="true" />
          <span className="break-words">{error}</span>
        </div>
      ) : null}

      {sources.length === 0 ? (
        <div className="rounded-lg border border-dashed border-zinc-200 dark:border-zinc-800 bg-white/70 dark:bg-zinc-900/60 px-4 sm:px-6 py-8 sm:py-12 text-center">
          <HardDrive className="h-8 w-8 text-zinc-300 dark:text-zinc-600 mx-auto mb-2.5" aria-hidden="true" />
          <p className="text-sm text-zinc-500 dark:text-zinc-400">{text.scan.empty}</p>
        </div>
      ) : (
        <>
          <div className="flex flex-col sm:flex-row gap-2 sm:gap-2.5">
            <div className="relative flex-1">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-zinc-400 dark:text-zinc-500"
                aria-hidden="true"
              />
              <input
                type="search"
                value={searchQuery}
                onChange={(event) => setSearchQuery(event.target.value)}
                placeholder={text.scan.searchPlaceholder}
                aria-label={text.scan.searchPlaceholder}
                className="w-full h-9 rounded-md border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 pl-9 pr-8 text-base sm:text-sm text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-500 appearance-none focus:border-blue-500 dark:focus:border-blue-400 focus:ring-3 focus:ring-blue-500/15 dark:focus:ring-blue-400/20 focus:outline-none transition"
              />
              {searchQuery ? (
                <button
                  type="button"
                  onClick={() => setSearchQuery('')}
                  aria-label={text.scan.clearSearch}
                  className="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-zinc-400 hover:text-zinc-700 dark:text-zinc-500 dark:hover:text-zinc-200 cursor-pointer"
                >
                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              ) : null}
            </div>
            <Button
              variant="subtle"
              onClick={() => setSortBy((current) => (current === 'modified' ? 'name' : 'modified'))}
            >
              <ArrowUpDown className="h-3.5 w-3.5 text-zinc-500 dark:text-zinc-400" aria-hidden="true" />
              <span>{sortBy === 'modified' ? text.scan.sortByModified : text.scan.sortByName}</span>
            </Button>
          </div>

          {visibleSources.length === 0 ? (
            <div className="rounded-lg border border-zinc-200/80 dark:border-zinc-800 bg-white dark:bg-zinc-900 px-4 sm:px-6 py-8 sm:py-10 text-center text-sm text-zinc-500 dark:text-zinc-400">
              {text.scan.noSearchMatches}
            </div>
          ) : (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-2 sm:gap-3">
              {visibleSources.map((source) => {
                const isSelected = source.id === selectedSourceId;
                return (
                  <label
                    key={source.id}
                    className={cn(
                      'group relative flex flex-col gap-1.5 sm:gap-2 rounded-lg border p-3 sm:p-4 cursor-pointer transition-all',
                      isSelected
                        ? 'border-blue-600 dark:border-blue-500 bg-blue-50/30 dark:bg-blue-950/35 ring-1 ring-blue-600/20 dark:ring-blue-500/30'
                        : 'border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 hover:border-zinc-300 dark:hover:border-zinc-700 hover:bg-zinc-50/40 dark:hover:bg-zinc-800/50'
                    )}
                  >
                    <input
                      type="radio"
                      name="source"
                      className="sr-only"
                      checked={isSelected}
                      onChange={() => onSelectSource(source.id)}
                      aria-label={text.scan.selectSource(source.name)}
                    />
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <span
                          className={cn(
                            'inline-flex items-center rounded-sm px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset',
                            source.type === 'iso'
                              ? 'bg-violet-50 text-violet-700 ring-violet-200/70 dark:bg-violet-950/60 dark:text-violet-300 dark:ring-violet-500/30'
                              : 'bg-sky-50 text-sky-700 ring-sky-200/70 dark:bg-sky-950/60 dark:text-sky-300 dark:ring-sky-500/30'
                          )}
                        >
                          {typeLabel(source.type)}
                        </span>
                        <span className="text-xs text-zinc-500 dark:text-zinc-400 tabular-nums">{formatBytes(source.size)}</span>
                      </div>
                      <span
                        aria-hidden="true"
                        className={cn(
                          'h-4 w-4 rounded-full border flex items-center justify-center transition-colors shrink-0',
                          isSelected
                            ? 'border-blue-600 bg-blue-600 dark:border-blue-500 dark:bg-blue-500 text-white'
                            : 'border-zinc-300 dark:border-zinc-600 bg-white dark:bg-zinc-900 group-hover:border-zinc-400 dark:group-hover:border-zinc-500'
                        )}
                      >
                        {isSelected ? <Check className="h-2.5 w-2.5 stroke-[3]" /> : null}
                      </span>
                    </div>

                    <div className="space-y-1 min-w-0">
                      <div
                        className="text-sm font-medium text-zinc-900 dark:text-zinc-100 leading-snug line-clamp-2 break-all"
                        title={source.name}
                      >
                        {source.name}
                      </div>
                      <div className="font-mono text-xs text-zinc-400 dark:text-zinc-500 truncate" title={source.path}>
                        {source.path}
                      </div>
                    </div>

                    <div className="flex items-center gap-1.5 text-xs text-zinc-400 dark:text-zinc-500 tabular-nums pt-0.5">
                      <Clock className="h-3 w-3 shrink-0" aria-hidden="true" />
                      <span>{formatModifiedDate(source.modifiedAt, locale)}</span>
                    </div>
                  </label>
                );
              })}
            </div>
          )}
        </>
      )}
    </section>
  );
}
