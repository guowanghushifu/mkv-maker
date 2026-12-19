import { useEffect, useRef } from 'react';
import { AlertCircle, ArrowLeft, Loader2, Play, RotateCcw, Square } from 'lucide-react';
import type { Draft, DraftTrack, Job, ParsedBDInfo, SourceEntry } from '../../api/types';
import { Button } from '../../components/Button';
import { StatusBadge } from '../../components/StatusBadge';
import { getMessages, type Locale } from '../../i18n';
import { cn } from '../../lib/cn';

type ReviewPageProps = {
  locale?: Locale;
  source?: SourceEntry | null;
  bdinfo?: ParsedBDInfo | null;
  draft?: Draft | null;
  outputFilename?: string;
  outputPath?: string;
  submitting: boolean;
  stoppingJob?: boolean;
  startDisabled: boolean;
  submitError: string | null;
  overwriteConflictPath?: string | null;
  currentJob: Job | null;
  currentLog: string;
  onBack: () => void;
  onStartNextRemux: () => Promise<void> | void;
  onStopCurrentJob?: () => Promise<void> | void;
  onSubmit: () => Promise<void> | void;
  onConfirmOverwrite?: () => Promise<void> | void;
  onCancelOverwrite?: () => void;
};

type TrackRowItem = {
  key: string;
  kind: 'video' | 'audio' | 'subtitle';
  kindLabel: string;
  name: string;
  language?: string;
  isDefault?: boolean;
  isForced?: boolean;
};

function buildTrackRows(draft: Draft, locale: Locale): TrackRowItem[] {
  const text = getMessages(locale);
  const rows: TrackRowItem[] = [
    {
      key: 'video',
      kind: 'video',
      kindLabel: text.review.video,
      name: draft.video.name,
    },
  ];

  const pushTrack = (track: DraftTrack, kind: 'audio' | 'subtitle', kindLabel: string) => {
    rows.push({
      key: `${kind}-${track.id}`,
      kind,
      kindLabel,
      name: track.name,
      language: track.language,
      isDefault: track.default,
      isForced: Boolean(track.forced),
    });
  };

  for (const track of draft.audio) {
    if (track.selected) {
      pushTrack(track, 'audio', text.review.audio);
    }
  }
  for (const track of draft.subtitles) {
    if (track.selected) {
      pushTrack(track, 'subtitle', text.review.subtitle);
    }
  }

  return rows;
}

export function ReviewPage({
  locale = 'zh',
  draft,
  submitting,
  stoppingJob = false,
  startDisabled,
  submitError,
  overwriteConflictPath = null,
  currentJob,
  currentLog,
  onBack,
  onStartNextRemux,
  onStopCurrentJob = () => {},
  onSubmit,
  onConfirmOverwrite = () => {},
  onCancelOverwrite = () => {},
}: ReviewPageProps) {
  const text = getMessages(locale);
  const logRef = useRef<HTMLPreElement | null>(null);
  const trackRows = draft ? buildTrackRows(draft, locale) : [];
  const progressPercent =
    currentJob?.status === 'succeeded'
      ? 100
      : Math.max(0, Math.min(100, currentJob?.progressPercent ?? 0));

  useEffect(() => {
    if (!logRef.current) {
      return;
    }
    logRef.current.scrollTop = logRef.current.scrollHeight;
  }, [currentLog, currentJob?.id]);

  return (
    <section className="space-y-3 sm:space-y-5">
      <h1 className="text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-100">{text.review.title}</h1>

      {draft ? (
        <section className="rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 shadow-xs overflow-hidden">
          <div className="flex items-center justify-between px-2.5 sm:px-5 py-2.5 sm:py-3.5 border-b border-zinc-100 dark:border-zinc-800">
            <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">{text.review.finalTrackList}</h2>
            <span className="inline-flex items-center rounded-full bg-zinc-100 dark:bg-zinc-800 px-2 py-0.5 text-[11px] font-medium text-zinc-600 dark:text-zinc-300 tabular-nums">
              {trackRows.length}
            </span>
          </div>
          <ol className="divide-y divide-zinc-100 dark:divide-zinc-800">
            {trackRows.map((row, index) => (
              <li
                key={row.key}
                className="flex flex-wrap items-center gap-1.5 sm:gap-3 px-2.5 sm:px-5 py-2 sm:py-2.5 text-sm"
              >
                <span className="w-5 text-xs font-mono text-zinc-400 dark:text-zinc-500 tabular-nums">{index + 1}</span>
                <span
                  className={cn(
                    'inline-flex items-center rounded-sm px-2 py-0.5 text-[11px] font-medium',
                    row.kind === 'video' && 'bg-zinc-100 text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300',
                    row.kind === 'audio' && 'bg-blue-50 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300',
                    row.kind === 'subtitle' && 'bg-violet-50 text-violet-700 dark:bg-violet-950/60 dark:text-violet-300'
                  )}
                >
                  {row.kindLabel}
                </span>
                <span className="font-medium text-zinc-900 dark:text-zinc-100 break-words">{row.name}</span>
                {row.language ? (
                  <span className="rounded-sm bg-zinc-100 dark:bg-zinc-800 px-1.5 py-0.5 font-mono text-xs text-zinc-600 dark:text-zinc-300">
                    {row.language}
                  </span>
                ) : null}
                {row.isDefault ? (
                  <span className="rounded-full bg-emerald-50 dark:bg-emerald-950/60 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
                    {text.review.defaultFlag}
                  </span>
                ) : null}
                {row.isForced ? (
                  <span className="rounded-full bg-amber-50 dark:bg-amber-950/60 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">
                    {text.review.forcedFlag}
                  </span>
                ) : null}
              </li>
            ))}
          </ol>
        </section>
      ) : (
        <div className="rounded-lg border border-zinc-200/80 dark:border-zinc-800 bg-white dark:bg-zinc-900 px-3 sm:px-4 py-2.5 sm:py-3 text-sm text-zinc-600 dark:text-zinc-300">
          {text.review.monitorOnlyHint}
        </div>
      )}

      {overwriteConflictPath ? (
        <section
          role="alert"
          className="rounded-lg border border-red-200 dark:border-red-900/70 bg-red-50/70 dark:bg-red-950/50 p-2.5 sm:p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 sm:gap-3"
        >
          <div className="space-y-1 min-w-0">
            <strong className="block text-sm font-semibold text-red-900 dark:text-red-200">
              {text.review.overwriteConflictTitle}
            </strong>
            <p className="text-xs text-red-800 dark:text-red-300 break-all">
              {text.review.overwriteConflictHint(overwriteConflictPath)}
            </p>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <Button
              variant="danger"
              size="sm"
              onClick={() => void onConfirmOverwrite()}
              disabled={submitting || startDisabled || stoppingJob}
            >
              {text.review.confirmOverwriteButton}
            </Button>
            <Button variant="subtle" size="sm" onClick={onCancelOverwrite} disabled={submitting}>
              {text.review.cancelOverwriteButton}
            </Button>
          </div>
        </section>
      ) : null}

      <div className="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center sm:gap-2">
        {draft ? (
          <>
            <Button
              variant="subtle"
              onClick={onBack}
              className="order-3 sm:order-1 w-full sm:w-auto px-2.5 sm:px-3.5"
            >
              <ArrowLeft className="h-4 w-4 shrink-0" aria-hidden="true" />
              <span>{text.review.backButton}</span>
            </Button>
            <Button
              onClick={() => void onSubmit()}
              disabled={submitting || startDisabled || stoppingJob}
              className="order-1 sm:order-2 w-full sm:w-auto px-2.5 sm:px-3.5"
            >
              {submitting ? (
                <Loader2 className="h-4 w-4 shrink-0 animate-spin" aria-hidden="true" />
              ) : (
                <Play className="h-4 w-4 shrink-0" aria-hidden="true" />
              )}
              <span>{submitting ? text.review.startingRemuxButton : text.review.startRemuxButton}</span>
            </Button>
          </>
        ) : null}
        <Button
          variant="danger"
          onClick={() => void onStopCurrentJob()}
          disabled={submitting || stoppingJob || currentJob?.status !== 'running'}
          className="order-2 sm:order-3 w-full sm:w-auto px-2.5 sm:px-3.5"
        >
          {stoppingJob ? (
            <Loader2 className="h-4 w-4 shrink-0 animate-spin" aria-hidden="true" />
          ) : (
            <Square className="h-3.5 w-3.5 shrink-0 fill-current" aria-hidden="true" />
          )}
          <span>{stoppingJob ? text.review.stoppingRemuxButton : text.review.stopRemuxButton}</span>
        </Button>
        <Button
          variant="subtle"
          onClick={() => void onStartNextRemux()}
          disabled={currentJob?.status === 'running'}
          className="order-4 sm:order-4 sm:ml-auto w-full sm:w-auto px-2.5 sm:px-3.5"
        >
          <RotateCcw className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>{text.review.startNextRemuxButton}</span>
        </Button>
      </div>

      {submitError ? (
        <div
          role="alert"
          className="flex items-start gap-2 rounded-md border border-red-200 dark:border-red-900/70 bg-red-50/70 dark:bg-red-950/50 px-2.5 sm:px-3.5 py-2 sm:py-2.5 text-xs text-red-700 dark:text-red-300"
        >
          <AlertCircle className="h-4 w-4 shrink-0 mt-0.5" aria-hidden="true" />
          <span className="break-words">{submitError}</span>
        </div>
      ) : null}

      {currentJob ? (
        <section className="rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 p-2.5 sm:p-5 shadow-xs space-y-3 sm:space-y-4">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0 space-y-0.5">
              <p className="text-[11px] font-medium uppercase tracking-wider text-zinc-400 dark:text-zinc-500">
                {text.review.currentRemux}
              </p>
              <h2 className="text-sm sm:text-base font-semibold text-zinc-900 dark:text-zinc-100 break-all">
                {currentJob.outputName}
              </h2>
            </div>
            <StatusBadge status={currentJob.status} locale={locale} />
          </div>

          {currentJob.outputPath ? (
            <div className="rounded-md bg-zinc-50 dark:bg-zinc-950/70 border border-zinc-200/70 dark:border-zinc-800 px-2.5 sm:px-3.5 py-2 sm:py-2.5 flex flex-col sm:flex-row sm:items-center gap-1 sm:gap-2.5 text-xs">
              <span className="font-medium text-zinc-500 dark:text-zinc-400 shrink-0">{text.review.path}</span>
              <span className="font-mono text-zinc-800 dark:text-zinc-200 break-all">{currentJob.outputPath}</span>
            </div>
          ) : null}

          <div className="space-y-1.5">
            <div className="flex items-center justify-between text-xs">
              <span className="font-medium text-zinc-600 dark:text-zinc-400">{text.review.progress}</span>
              <strong className="font-mono text-zinc-900 dark:text-zinc-100 tabular-nums">{progressPercent}%</strong>
            </div>
            <div
              className="h-2 w-full rounded-full bg-zinc-100 dark:bg-zinc-800 overflow-hidden"
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={progressPercent}
            >
              <div
                className={cn(
                  'h-full rounded-full transition-[width] duration-300',
                  currentJob.status === 'succeeded' && 'bg-emerald-500',
                  currentJob.status === 'failed' && 'bg-red-500',
                  currentJob.status === 'running' && 'bg-blue-600 dark:bg-blue-500'
                )}
                style={{ width: `${progressPercent}%` }}
              />
            </div>
          </div>

          {currentJob.message ? (
            <p className="text-xs text-red-600 dark:text-red-400 break-words">{currentJob.message}</p>
          ) : null}

          {currentJob.commandPreview ? (
            <div className="space-y-1.5">
              <h3 className="text-xs font-medium text-zinc-500 dark:text-zinc-400">{text.review.commandPreview}</h3>
              <pre className="rounded-md bg-zinc-950 text-zinc-300 dark:border dark:border-zinc-800 font-mono text-xs leading-relaxed p-2.5 sm:p-3.5 overflow-auto max-h-40">
                {currentJob.commandPreview}
              </pre>
            </div>
          ) : null}

          <div className="space-y-1.5">
            <h3 className="text-xs font-medium text-zinc-500 dark:text-zinc-400">{text.review.logOutput}</h3>
            <pre
              ref={logRef}
              className="rounded-md bg-zinc-950 text-zinc-200 dark:border dark:border-zinc-800 font-mono text-xs leading-relaxed p-2.5 sm:p-3.5 overflow-auto max-h-72 sm:max-h-96"
            >
              {currentLog || text.review.waitingForLogOutput}
            </pre>
          </div>
        </section>
      ) : null}
    </section>
  );
}
