import { useEffect, useRef } from 'react';
import type { Draft, DraftTrack, Job, ParsedBDInfo, SourceEntry } from '../../api/types';
import { Button } from '../../components/Button';
import { getMessages, type Locale } from '../../i18n';
import { SummaryCard } from '../../components/SummaryCard';
import { StatusBadge } from '../../components/StatusBadge';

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

function renderTrackSummaryWithLocale(track: DraftTrack, locale: Locale): string {
  const text = getMessages(locale);
  const flags: string[] = [];
  if (track.default) {
    flags.push(text.review.defaultFlag);
  }
  if (track.forced) {
    flags.push(text.review.forcedFlag);
  }
  const suffix = flags.length > 0 ? ` [${flags.join(', ')}]` : '';
  return `${track.name} (${track.language})${suffix}`;
}

export function ReviewPage({
  locale = 'zh',
  source,
  bdinfo,
  draft,
  outputFilename = '',
  outputPath = '',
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
  const selectedAudio = draft?.audio.filter((track) => track.selected) ?? [];
  const selectedSubtitles = draft?.subtitles.filter((track) => track.selected) ?? [];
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
    <section className="workspace-card page-panel review-panel review-workspace">
      <div className="workspace-header">
        <div>
          <h2>{text.review.title}</h2>
          <p className="panel-description">{text.review.description}</p>
        </div>
      </div>

      {source && bdinfo && draft ? (
        <>
          <section className="review-summary-grid review-section-card" aria-label={text.review.summaryHeading}>
            <SummaryCard label={text.review.summarySource} value={source.name} />
            <SummaryCard label={text.review.summaryPlaylist} value={draft.playlistName || bdinfo.playlistName} />
            <SummaryCard
              className="review-summary-card-full"
              label={text.review.summaryOutput}
              value={outputPath || outputFilename || text.layout.pendingValue}
            />
            <SummaryCard
              label={text.review.summaryVideo}
              value={`${draft.video.codec} / ${draft.video.resolution}${draft.video.hdrType ? ` / ${draft.video.hdrType}` : ''}`}
            />
            <SummaryCard
              label={text.review.dolbyVisionMergeEnabled}
              value={draft.dvMergeEnabled ? text.review.yes : text.review.no}
            />
          </section>

          <section className="review-track-panel review-section-card">
            <div className="section-heading">
              <h3>{text.review.finalTrackList}</h3>
            </div>
            <ol className="ordered-track-list">
              <li>{text.review.video}: {draft.video.name}</li>
              {selectedAudio.map((track) => (
                <li key={`audio-${track.id}`}>{text.review.audio}: {renderTrackSummaryWithLocale(track, locale)}</li>
              ))}
              {selectedSubtitles.map((track) => (
                <li key={`sub-${track.id}`}>{text.review.subtitle}: {renderTrackSummaryWithLocale(track, locale)}</li>
              ))}
            </ol>
          </section>
        </>
      ) : (
        <p className="muted-text review-monitor-hint">{text.review.monitorOnlyHint}</p>
      )}

      {overwriteConflictPath ? (
        <section className="review-overwrite-banner review-section-card" role="alert">
          <div>
            <strong>{text.review.overwriteConflictTitle}</strong>
            <p>{text.review.overwriteConflictHint(overwriteConflictPath)}</p>
          </div>
          <div className="review-overwrite-actions">
            <Button onClick={() => void onConfirmOverwrite()} disabled={submitting || startDisabled || stoppingJob}>
              {text.review.confirmOverwriteButton}
            </Button>
            <Button variant="subtle" onClick={onCancelOverwrite} disabled={submitting}>
              {text.review.cancelOverwriteButton}
            </Button>
          </div>
        </section>
      ) : null}

      <div className="review-actions review-section-card">
        <div className="review-actions-primary">
          {draft ? (
            <>
              <Button variant="subtle" onClick={onBack}>
                {text.review.backButton}
              </Button>
              <Button onClick={() => void onSubmit()} disabled={submitting || startDisabled || stoppingJob}>
                {submitting ? text.review.startingRemuxButton : text.review.startRemuxButton}
              </Button>
            </>
          ) : null}
          <Button
            onClick={() => void onStopCurrentJob()}
            disabled={submitting || stoppingJob || currentJob?.status !== 'running'}
          >
            {stoppingJob ? text.review.stoppingRemuxButton : text.review.stopRemuxButton}
          </Button>
        </div>
        <div className="review-actions-secondary">
          <Button
            variant="subtle"
            onClick={() => void onStartNextRemux()}
            disabled={currentJob?.status === 'running'}
          >
            {text.review.startNextRemuxButton}
          </Button>
        </div>
      </div>
      {submitError ? <p className="error-text">{submitError}</p> : null}

      {currentJob ? (
        <section className="job-console current-job-panel review-section-card">
          <div className="job-console-header">
            <div>
              <p className="context-kicker">{text.review.currentRemux}</p>
              <h3>{currentJob.outputName}</h3>
            </div>
            <StatusBadge status={currentJob.status} locale={locale} />
          </div>
          <div className="job-console-grid">
            <SummaryCard
              className="review-summary-card review-summary-card-full"
              label={text.review.path}
              value={currentJob.outputPath}
            />
          </div>
          <div className="current-job-progress">
            <div className="row">
              <h4>{text.review.progress}</h4>
              <strong>{progressPercent}%</strong>
            </div>
            <div
              className="progress-bar"
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={progressPercent}
            >
              <div className="progress-bar-fill" style={{ width: `${progressPercent}%` }} />
            </div>
          </div>
          {currentJob.commandPreview ? (
            <div className="current-job-command console-block">
              <h4>{text.review.commandPreview}</h4>
              <pre className="command-preview scroll-panel">{currentJob.commandPreview}</pre>
            </div>
          ) : null}
          {currentJob.message ? <p className="error-text">{currentJob.message}</p> : null}
          <div className="console-block">
            <h4>{text.review.logOutput}</h4>
            <pre ref={logRef} className="job-log scroll-panel">{currentLog || text.review.waitingForLogOutput}</pre>
          </div>
        </section>
      ) : null}
    </section>
  );
}
