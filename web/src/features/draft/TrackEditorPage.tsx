import { useRef, useState } from 'react';
import type { DragEvent } from 'react';
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  ChevronDown,
  ChevronUp,
  GripVertical,
  RotateCcw,
  Sparkles,
} from 'lucide-react';
import type { Draft, DraftTrack, ResolveWarning } from '../../api/types';
import { Button } from '../../components/Button';
import { Switch } from '../../components/Switch';
import { formatResolveWarning, getMessages, type Locale } from '../../i18n';
import { cn } from '../../lib/cn';
import { validateOutputFilename } from './filename';
import { formatVideoSourceAttributes } from './videoAttributes';
import {
  applyRecommendedTrackSelection,
  moveTrackRow,
  setAllTracksSelected,
  setExclusiveDefault,
  toggleTrackForced,
  toggleTrackSelected,
} from './trackTable';

const commonTrackLanguages = [
  'eng',
  'chi',
  'zh-Hans',
  'zh-Hant',
  'zh-HK',
  'zh-TW',
  'jpn',
  'kor',
  'fre',
  'ger',
  'spa',
  'ita',
  'rus',
  'por',
  'dut',
  'und',
];

type TrackEditorPageProps = {
  locale?: Locale;
  draft: Draft;
  warnings?: ResolveWarning[];
  filenamePreview?: string;
  outputFilename?: string;
  filenameEdited?: boolean;
  onFilenameChange?: (value: string) => void;
  onResetFilename?: () => void;
  onChange: (next: Draft) => void;
  onBack?: () => void;
  onNext?: () => void;
};

type TrackGroup = 'audio' | 'subtitles';

const inputBaseClass =
  'w-full h-9 rounded-md border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-2.5 sm:px-3 text-base sm:text-sm text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-500 focus:border-blue-500 dark:focus:border-blue-400 focus:ring-3 focus:ring-blue-500/15 dark:focus:ring-blue-400/20 focus:outline-none transition';

function moveTrackByOffset(tracks: DraftTrack[], trackId: string, offset: -1 | 1): DraftTrack[] {
  const index = tracks.findIndex((track) => track.id === trackId);
  const nextIndex = index + offset;
  if (index < 0 || nextIndex < 0 || nextIndex >= tracks.length) {
    return tracks;
  }
  const next = [...tracks];
  const [moved] = next.splice(index, 1);
  next.splice(nextIndex, 0, moved);
  return next;
}

export function TrackEditorPage({
  locale = 'zh',
  draft,
  warnings = [],
  filenamePreview,
  outputFilename,
  filenameEdited = false,
  onFilenameChange,
  onResetFilename,
  onChange,
  onBack,
  onNext,
}: TrackEditorPageProps) {
  const text = getMessages(locale);
  const dragRef = useRef<{ group: TrackGroup; trackId: string } | null>(null);
  const [dropTarget, setDropTarget] = useState<{ group: TrackGroup; trackId: string } | null>(null);
  const filenameError = onFilenameChange ? validateOutputFilename(outputFilename || '') : null;
  const videoAttributes = formatVideoSourceAttributes(draft.video);

  const updateVideoName = (name: string) => {
    onChange({ ...draft, video: { ...draft.video, name } });
  };

  const updateTitle = (title: string) => {
    onChange({ ...draft, title });
  };

  const updateReleaseGroup = (releaseGroup: string) => {
    onChange({ ...draft, releaseGroup });
  };

  const updateAudio = (audio: DraftTrack[]) => {
    onChange({ ...draft, audio });
  };

  const updateSubtitles = (subtitles: DraftTrack[]) => {
    onChange({ ...draft, subtitles });
  };

  const updateAudioTrack = (trackId: string, updater: (track: DraftTrack) => DraftTrack) => {
    updateAudio(draft.audio.map((track) => (track.id === trackId ? updater(track) : track)));
  };

  const updateSubtitleTrack = (trackId: string, updater: (track: DraftTrack) => DraftTrack) => {
    updateSubtitles(draft.subtitles.map((track) => (track.id === trackId ? updater(track) : track)));
  };

  const handleDragStart = (event: DragEvent<HTMLButtonElement>, group: TrackGroup, trackId: string) => {
    dragRef.current = { group, trackId };
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', trackId);
  };

  const handleDragEnd = () => {
    dragRef.current = null;
    setDropTarget(null);
  };

  const handleDrop = (
    event: DragEvent<HTMLTableRowElement>,
    group: TrackGroup,
    targetTrackId: string
  ) => {
    event.preventDefault();
    const sourceId =
      (dragRef.current?.group === group && dragRef.current.trackId) ||
      event.dataTransfer.getData('text/plain');
    setDropTarget(null);
    if (!sourceId || sourceId === targetTrackId) {
      return;
    }
    if (group === 'audio') {
      updateAudio(moveTrackRow(draft.audio, sourceId, targetTrackId));
      return;
    }
    updateSubtitles(moveTrackRow(draft.subtitles, sourceId, targetTrackId));
  };

  const handleReorderByOffset = (group: TrackGroup, trackId: string, offset: -1 | 1) => {
    if (group === 'audio') {
      updateAudio(moveTrackByOffset(draft.audio, trackId, offset));
      return;
    }
    updateSubtitles(moveTrackByOffset(draft.subtitles, trackId, offset));
  };

  const handleKeyboardReorder = (group: TrackGroup, trackId: string, key: string) => {
    if (key !== 'ArrowUp' && key !== 'ArrowDown') {
      return;
    }
    handleReorderByOffset(group, trackId, key === 'ArrowUp' ? -1 : 1);
  };

  const renderTrackTable = (group: TrackGroup, tracks: DraftTrack[]) => {
    const isAudioTable = group === 'audio';

    return (
      <div className="md:overflow-x-auto">
        <table className="w-full border-collapse text-sm max-md:block">
          <colgroup className="max-md:hidden">
            <col className="w-24" />
            <col className="w-14" />
            <col />
            <col className="w-28" />
            {isAudioTable ? <col className="w-44" /> : null}
            <col className="w-16" />
            <col className="w-16" />
            {!isAudioTable ? <col className="w-16" /> : null}
          </colgroup>
          <thead className="max-md:sr-only border-b border-zinc-100 dark:border-zinc-800 bg-zinc-50/70 dark:bg-zinc-950/60">
            <tr>
              <th scope="col" className="px-3 py-2.5 text-left text-xs font-medium text-zinc-500 dark:text-zinc-400">
                {text.editor.columns.drag}
              </th>
              <th scope="col" className="px-3 py-2.5 text-left text-xs font-medium text-zinc-500 dark:text-zinc-400">
                {text.editor.columns.id}
              </th>
              <th scope="col" className="px-3 py-2.5 text-left text-xs font-medium text-zinc-500 dark:text-zinc-400">
                {text.editor.columns.track}
              </th>
              <th scope="col" className="px-3 py-2.5 text-left text-xs font-medium text-zinc-500 dark:text-zinc-400">
                {text.editor.columns.language}
              </th>
              {isAudioTable ? (
                <th scope="col" className="px-3 py-2.5 text-left text-xs font-medium text-zinc-500 dark:text-zinc-400">
                  {text.editor.columns.audioFormat}
                </th>
              ) : null}
              <th scope="col" className="px-3 py-2.5 text-center text-xs font-medium text-zinc-500 dark:text-zinc-400">
                {text.editor.columns.include}
              </th>
              <th scope="col" className="px-3 py-2.5 text-center text-xs font-medium text-zinc-500 dark:text-zinc-400">
                {text.editor.columns.default}
              </th>
              {!isAudioTable ? (
                <th scope="col" className="px-3 py-2.5 text-center text-xs font-medium text-zinc-500 dark:text-zinc-400">
                  {text.editor.columns.forced}
                </th>
              ) : null}
            </tr>
          </thead>
          <tbody className="divide-y divide-zinc-100 dark:divide-zinc-800 max-md:block">
            {tracks.map((track, index) => {
              const isDropTarget = dropTarget?.group === group && dropTarget.trackId === track.id;
              return (
                <tr
                  key={track.id}
                  className={cn(
                    'transition-colors max-md:grid max-md:grid-cols-12 max-md:gap-x-2 max-md:gap-y-2 max-md:p-2.5 max-md:items-center',
                    track.selected ? 'bg-white dark:bg-zinc-900' : 'bg-zinc-50/70 dark:bg-zinc-950/50',
                    isDropTarget &&
                      'is-drop-target bg-blue-50/50 dark:bg-blue-950/40 md:[&>td]:border-t-2 md:[&>td]:border-t-blue-600 dark:md:[&>td]:border-t-blue-400 max-md:ring-2 max-md:ring-inset max-md:ring-blue-600 dark:max-md:ring-blue-400'
                  )}
                  onDragEnter={() => setDropTarget({ group, trackId: track.id })}
                  onDragLeave={() =>
                    setDropTarget((current) => {
                      if (current?.group === group && current.trackId === track.id) {
                        return null;
                      }
                      return current;
                    })
                  }
                  onDragOver={(event) => {
                    event.preventDefault();
                    setDropTarget({ group, trackId: track.id });
                    if (event.dataTransfer) {
                      event.dataTransfer.dropEffect = 'move';
                    }
                  }}
                  onDrop={(event) => handleDrop(event, group, track.id)}
                >
                  <td
                    className={cn(
                      'md:px-3 md:py-2 max-md:order-3 max-md:flex max-md:justify-end',
                      isAudioTable ? 'max-md:col-span-4' : 'max-md:col-span-6'
                    )}
                  >
                    <div className="inline-flex items-center gap-1">
                      <button
                        type="button"
                        aria-label={text.editor.dragTrack(track.name)}
                        draggable
                        onDragStart={(event) => handleDragStart(event, group, track.id)}
                        onDragEnd={handleDragEnd}
                        onKeyDown={(event) => handleKeyboardReorder(group, track.id, event.key)}
                        className="hidden md:inline-flex items-center justify-center h-7 w-7 rounded-sm text-zinc-400 hover:text-zinc-700 hover:bg-zinc-100 dark:text-zinc-500 dark:hover:text-zinc-200 dark:hover:bg-zinc-800 cursor-grab active:cursor-grabbing focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500/40"
                      >
                        <GripVertical className="h-3.5 w-3.5" aria-hidden="true" />
                      </button>
                      <button
                        type="button"
                        aria-label={text.editor.moveUp(track.name)}
                        disabled={index === 0}
                        onClick={() => handleReorderByOffset(group, track.id, -1)}
                        className="inline-flex items-center justify-center h-8 w-8 md:h-7 md:w-7 rounded-sm border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-600 dark:text-zinc-300 hover:bg-zinc-50 dark:hover:bg-zinc-800 hover:text-zinc-900 dark:hover:text-zinc-100 disabled:opacity-35 disabled:pointer-events-none cursor-pointer"
                      >
                        <ChevronUp className="h-3.5 w-3.5" aria-hidden="true" />
                      </button>
                      <button
                        type="button"
                        aria-label={text.editor.moveDown(track.name)}
                        disabled={index === tracks.length - 1}
                        onClick={() => handleReorderByOffset(group, track.id, 1)}
                        className="inline-flex items-center justify-center h-8 w-8 md:h-7 md:w-7 rounded-sm border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-600 dark:text-zinc-300 hover:bg-zinc-50 dark:hover:bg-zinc-800 hover:text-zinc-900 dark:hover:text-zinc-100 disabled:opacity-35 disabled:pointer-events-none cursor-pointer"
                      >
                        <ChevronDown className="h-3.5 w-3.5" aria-hidden="true" />
                      </button>
                    </div>
                  </td>

                  <td
                    className={cn(
                      'md:px-3 md:py-2 max-md:order-1',
                      isAudioTable ? 'max-md:col-span-2' : 'max-md:col-span-6'
                    )}
                  >
                    <span
                      className={cn(
                        'inline-flex items-center rounded-sm bg-zinc-100 dark:bg-zinc-800 px-1.5 py-0.5 font-mono text-xs',
                        track.selected ? 'text-zinc-700 dark:text-zinc-300' : 'text-zinc-400 dark:text-zinc-500'
                      )}
                    >
                      {track.id}
                    </span>
                  </td>

                  <td className="md:px-3 md:py-2 max-md:col-span-8 max-md:order-4">
                    <input
                      type="text"
                      aria-label={text.editor.trackName(track.name)}
                      value={track.name}
                      onChange={(event) => {
                        if (group === 'audio') {
                          updateAudioTrack(track.id, (current) => ({ ...current, name: event.target.value }));
                          return;
                        }
                        updateSubtitleTrack(track.id, (current) => ({ ...current, name: event.target.value }));
                      }}
                      className={cn(
                        'w-full h-8 rounded-md border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-2 md:px-2.5 text-base md:text-sm focus:border-blue-500 dark:focus:border-blue-400 focus:ring-3 focus:ring-blue-500/15 dark:focus:ring-blue-400/20 focus:outline-none transition',
                        track.selected ? 'text-zinc-900 dark:text-zinc-100' : 'text-zinc-400 dark:text-zinc-500 bg-zinc-50/70 dark:bg-zinc-900/70'
                      )}
                    />
                  </td>

                  <td className="md:px-3 md:py-2 max-md:col-span-4 max-md:order-5">
                    <input
                      type="text"
                      list="common-track-languages"
                      aria-label={text.editor.language(track.name)}
                      value={track.language}
                      onChange={(event) => {
                        if (group === 'audio') {
                          updateAudioTrack(track.id, (current) => ({
                            ...current,
                            language: event.target.value,
                          }));
                          return;
                        }
                        updateSubtitleTrack(track.id, (current) => ({
                          ...current,
                          language: event.target.value,
                        }));
                      }}
                      className={cn(
                        'w-full h-8 rounded-md border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-2 md:px-2.5 font-mono text-base md:text-[13px] focus:border-blue-500 dark:focus:border-blue-400 focus:ring-3 focus:ring-blue-500/15 dark:focus:ring-blue-400/20 focus:outline-none transition',
                        track.selected ? 'text-zinc-900 dark:text-zinc-100' : 'text-zinc-400 dark:text-zinc-500 bg-zinc-50/70 dark:bg-zinc-900/70'
                      )}
                    />
                  </td>

                  {isAudioTable ? (
                    <td className="md:px-3 md:py-2 max-md:col-span-6 max-md:order-2 min-w-0">
                      <span
                        className={cn(
                          'block font-mono text-xs truncate',
                          track.selected ? 'text-zinc-600 dark:text-zinc-300' : 'text-zinc-400 dark:text-zinc-500'
                        )}
                        title={track.codecLabel || ''}
                      >
                        {track.codecLabel || ''}
                      </span>
                    </td>
                  ) : null}

                  <td
                    className={cn(
                      'md:px-3 md:py-2 md:text-center max-md:order-6',
                      isAudioTable
                        ? 'max-md:col-span-6 max-md:flex max-md:items-center max-md:justify-between max-md:rounded-md max-md:bg-zinc-50 dark:max-md:bg-zinc-800/60 max-md:px-2 max-md:py-1.5'
                        : 'max-md:col-span-4 max-md:flex max-md:flex-col max-md:items-center max-md:gap-1 max-md:rounded-md max-md:bg-zinc-50 dark:max-md:bg-zinc-800/60 max-md:px-1.5 max-md:py-1.5'
                    )}
                  >
                    <span className="md:hidden text-[11px] font-medium text-zinc-500 dark:text-zinc-400">
                      {text.editor.columns.include}
                    </span>
                    <Switch
                      aria-label={text.editor.include(track.name)}
                      checked={track.selected}
                      onChange={() => {
                        if (group === 'audio') {
                          updateAudio(toggleTrackSelected(draft.audio, track.id));
                          return;
                        }
                        updateSubtitles(toggleTrackSelected(draft.subtitles, track.id));
                      }}
                    />
                  </td>

                  <td
                    className={cn(
                      'md:px-3 md:py-2 md:text-center max-md:order-6',
                      isAudioTable
                        ? 'max-md:col-span-6 max-md:flex max-md:items-center max-md:justify-between max-md:rounded-md max-md:bg-zinc-50 dark:max-md:bg-zinc-800/60 max-md:px-2 max-md:py-1.5'
                        : 'max-md:col-span-4 max-md:flex max-md:flex-col max-md:items-center max-md:gap-1 max-md:rounded-md max-md:bg-zinc-50 dark:max-md:bg-zinc-800/60 max-md:px-1.5 max-md:py-1.5'
                    )}
                  >
                    <span className="md:hidden text-[11px] font-medium text-zinc-500 dark:text-zinc-400">
                      {text.editor.columns.default}
                    </span>
                    <Switch
                      aria-label={text.editor.default(track.name)}
                      checked={track.default}
                      disabled={!track.selected}
                      onChange={() => {
                        if (group === 'audio') {
                          updateAudio(setExclusiveDefault(draft.audio, track.id));
                          return;
                        }
                        updateSubtitles(setExclusiveDefault(draft.subtitles, track.id));
                      }}
                    />
                  </td>

                  {!isAudioTable ? (
                    <td className="md:px-3 md:py-2 md:text-center max-md:order-6 max-md:col-span-4 max-md:flex max-md:flex-col max-md:items-center max-md:gap-1 max-md:rounded-md max-md:bg-zinc-50 dark:max-md:bg-zinc-800/60 max-md:px-1.5 max-md:py-1.5">
                      <span className="md:hidden text-[11px] font-medium text-zinc-500 dark:text-zinc-400">
                        {text.editor.columns.forced}
                      </span>
                      <Switch
                        aria-label={text.editor.forced(track.name)}
                        checked={Boolean(track.forced)}
                        disabled={!track.selected}
                        onChange={() => updateSubtitles(toggleTrackForced(draft.subtitles, track.id))}
                      />
                    </td>
                  ) : null}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    );
  };

  const selectedAudioCount = draft.audio.filter((track) => track.selected).length;
  const selectedSubtitlesCount = draft.subtitles.filter((track) => track.selected).length;

  return (
    <section className="space-y-3 sm:space-y-5">
      <h1 className="text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-100">{text.editor.title}</h1>

      <datalist id="common-track-languages">
        {commonTrackLanguages.map((code) => (
          <option key={code} value={code} />
        ))}
      </datalist>

      {warnings.length > 0 ? (
        <section
          role="status"
          className="rounded-md border border-amber-200 dark:border-amber-800/70 bg-amber-50/70 dark:bg-amber-950/50 px-3 sm:px-4 py-2.5 sm:py-3 text-xs text-amber-900 dark:text-amber-200 space-y-1.5"
        >
          <div className="flex items-center gap-1.5 font-semibold">
            <AlertTriangle className="h-4 w-4 text-amber-600 dark:text-amber-400 shrink-0" aria-hidden="true" />
            <h2>{text.editor.warningsHeading}</h2>
          </div>
          <ul className="list-disc pl-5 space-y-1">
            {warnings.map((warning, idx) => (
              <li key={`${warning.code}-${idx}`}>{formatResolveWarning(warning, locale)}</li>
            ))}
          </ul>
        </section>
      ) : null}

      <div className="rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 p-2.5 sm:p-5 shadow-xs space-y-3 sm:space-y-4">
        <div className="grid grid-cols-1 md:grid-cols-3 gap-3 sm:gap-4">
          <div className="min-w-0">
            <label htmlFor="draft-title" className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
              {text.editor.titleLabel}
            </label>
            <input
              id="draft-title"
              type="text"
              placeholder={text.editor.titlePlaceholder}
              value={draft.title || ''}
              onChange={(event) => updateTitle(event.target.value)}
              className={inputBaseClass}
            />
          </div>

          <div className="min-w-0">
            <label htmlFor="video-track-name" className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
              {text.editor.videoTrackNameLabel}
            </label>
            <input
              id="video-track-name"
              type="text"
              value={draft.video.name}
              onChange={(event) => updateVideoName(event.target.value)}
              className={inputBaseClass}
            />
            {videoAttributes ? (
              <p
                className="mt-1.5 text-xs text-zinc-500 dark:text-zinc-400 font-mono truncate"
                title={`${text.editor.videoSourceAttributes}: ${videoAttributes}`}
              >
                {text.editor.videoSourceAttributes}: {videoAttributes}
              </p>
            ) : null}
          </div>

          <div className="min-w-0">
            <label htmlFor="release-group" className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
              {text.editor.releaseGroupLabel}
            </label>
            <input
              id="release-group"
              type="text"
              placeholder={text.editor.releaseGroupPlaceholder}
              value={draft.releaseGroup || ''}
              onChange={(event) => updateReleaseGroup(event.target.value)}
              className={inputBaseClass}
            />
          </div>
        </div>

        {typeof filenamePreview === 'string' ? (
          <div className="pt-3 sm:pt-4 border-t border-zinc-100 dark:border-zinc-800 space-y-1.5 sm:space-y-2">
            {onFilenameChange ? (
              <>
                <div className="flex items-center justify-between gap-2">
                  <label htmlFor="output-filename" className="text-xs font-medium text-zinc-600 dark:text-zinc-400">
                    {text.editor.outputFilename}
                  </label>
                  {filenameEdited && onResetFilename ? (
                    <Button variant="ghost" size="sm" onClick={onResetFilename} className="h-7 px-2 text-xs">
                      <RotateCcw className="h-3 w-3" aria-hidden="true" />
                      <span>{text.editor.resetFilenameButton}</span>
                    </Button>
                  ) : null}
                </div>
                <input
                  id="output-filename"
                  type="text"
                  value={outputFilename || ''}
                  onChange={(event) => onFilenameChange(event.target.value)}
                  className={cn(
                    inputBaseClass,
                    'font-mono text-base sm:text-[13px]',
                    filenameError &&
                      'border-red-400 dark:border-red-500 focus:border-red-500 dark:focus:border-red-400 focus:ring-red-500/15 dark:focus:ring-red-400/20'
                  )}
                />
                {filenameEdited ? (
                  <p className="text-xs text-zinc-400 dark:text-zinc-500 font-mono break-all">
                    {text.editor.liveFilenamePreview}: {filenamePreview}
                  </p>
                ) : null}
                {filenameError ? (
                  <p className="text-xs text-red-600 dark:text-red-400" role="alert">
                    {text.editor.filenameErrors[filenameError]}
                  </p>
                ) : null}
              </>
            ) : (
              <div className="space-y-1">
                <span className="block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  {text.editor.liveFilenamePreview}
                </span>
                <p className="font-mono text-xs text-zinc-800 dark:text-zinc-200 break-all">{filenamePreview}</p>
              </div>
            )}
          </div>
        ) : null}
      </div>

      <section className="rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 shadow-xs overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 px-2.5 sm:px-5 py-2.5 sm:py-3.5 border-b border-zinc-100 dark:border-zinc-800">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">{text.editor.audioHeading}</h2>
            <span className="inline-flex items-center rounded-full bg-zinc-100 dark:bg-zinc-800 px-2 py-0.5 text-[11px] font-medium text-zinc-600 dark:text-zinc-300 tabular-nums">
              {selectedAudioCount} / {draft.audio.length}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              variant="subtle"
              size="sm"
              onClick={() => updateAudio(setAllTracksSelected(draft.audio, true))}
            >
              {text.editor.selectAll}
            </Button>
            <Button
              variant="subtle"
              size="sm"
              onClick={() => updateAudio(setAllTracksSelected(draft.audio, false))}
            >
              {text.editor.deselectAll}
            </Button>
            <Button
              variant="subtle"
              size="sm"
              aria-label={text.editor.recommendAudio}
              onClick={() => updateAudio(applyRecommendedTrackSelection(draft.audio))}
            >
              <Sparkles className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400" aria-hidden="true" />
              <span>{text.editor.recommendButton}</span>
            </Button>
          </div>
        </div>
        {renderTrackTable('audio', draft.audio)}
      </section>

      <section className="rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 shadow-xs overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 px-2.5 sm:px-5 py-2.5 sm:py-3.5 border-b border-zinc-100 dark:border-zinc-800">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">{text.editor.subtitlesHeading}</h2>
            <span className="inline-flex items-center rounded-full bg-zinc-100 dark:bg-zinc-800 px-2 py-0.5 text-[11px] font-medium text-zinc-600 dark:text-zinc-300 tabular-nums">
              {selectedSubtitlesCount} / {draft.subtitles.length}
            </span>
          </div>
          {draft.subtitles.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5">
              <Button
                variant="subtle"
                size="sm"
                onClick={() => updateSubtitles(setAllTracksSelected(draft.subtitles, true))}
              >
                {text.editor.selectAll}
              </Button>
              <Button
                variant="subtle"
                size="sm"
                onClick={() => updateSubtitles(setAllTracksSelected(draft.subtitles, false))}
              >
                {text.editor.deselectAll}
              </Button>
              <Button
                variant="subtle"
                size="sm"
                aria-label={text.editor.recommendSubtitles}
                onClick={() => updateSubtitles(applyRecommendedTrackSelection(draft.subtitles))}
              >
                <Sparkles className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400" aria-hidden="true" />
                <span>{text.editor.recommendButton}</span>
              </Button>
            </div>
          ) : null}
        </div>
        {draft.subtitles.length === 0 ? (
          <p className="px-2.5 sm:px-5 py-4 sm:py-6 text-sm text-zinc-400 dark:text-zinc-500">{text.editor.noSubtitles}</p>
        ) : (
          renderTrackTable('subtitles', draft.subtitles)
        )}
      </section>

      {onBack || onNext ? (
        <div className="flex items-center justify-between gap-3 pt-1">
          {onBack ? (
            <Button variant="subtle" onClick={onBack}>
              <ArrowLeft className="h-4 w-4" aria-hidden="true" />
              <span>{text.editor.backButton}</span>
            </Button>
          ) : (
            <div />
          )}
          {onNext ? (
            <Button onClick={onNext} disabled={filenameError !== null}>
              <span>{text.editor.nextButton}</span>
              <ArrowRight className="h-4 w-4" aria-hidden="true" />
            </Button>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
