import { useRef, useState } from 'react';
import type { DragEvent } from 'react';
import type { Draft, DraftTrack, ResolveWarning } from '../../api/types';
import { Button } from '../../components/Button';
import { Switch } from '../../components/Switch';
import { formatResolveWarning, getMessages, type Locale } from '../../i18n';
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
    targetTrackId: string,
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
      <div className="track-section-panel">
        <div className="track-table-wrap">
          <table className="track-editor-table">
            <colgroup>
              <col className="col-drag" />
              <col className="col-id" />
              <col className="col-track" />
              <col className="col-language" />
              {isAudioTable ? <col className="col-audio-format" /> : null}
              <col className="col-include" />
              <col className="col-default" />
              {!isAudioTable ? <col className="col-forced" /> : null}
            </colgroup>
            <thead>
              <tr>
                <th scope="col">{text.editor.columns.drag}</th>
                <th scope="col">{text.editor.columns.id}</th>
                <th scope="col">{text.editor.columns.track}</th>
                <th scope="col">{text.editor.columns.language}</th>
                {isAudioTable ? <th scope="col">{text.editor.columns.audioFormat}</th> : null}
                <th scope="col">{text.editor.columns.include}</th>
                <th scope="col">{text.editor.columns.default}</th>
                {!isAudioTable ? <th scope="col">{text.editor.columns.forced}</th> : null}
              </tr>
            </thead>
            <tbody>
              {tracks.map((track, index) => (
                <tr
                  key={track.id}
                  className={[
                    track.selected ? 'is-selected' : 'is-muted',
                    dropTarget?.group === group && dropTarget.trackId === track.id ? 'is-drop-target' : '',
                  ]
                    .join(' ')
                    .trim()}
                  onDragEnter={() => setDropTarget({ group, trackId: track.id })}
                  onDragLeave={() => setDropTarget((current) => {
                    if (current?.group === group && current.trackId === track.id) {
                      return null;
                    }
                    return current;
                  })}
                  onDragOver={(event) => {
                    event.preventDefault();
                    setDropTarget({ group, trackId: track.id });
                    if (event.dataTransfer) {
                      event.dataTransfer.dropEffect = 'move';
                    }
                  }}
                  onDrop={(event) => handleDrop(event, group, track.id)}
                >
                  <td className="drag-cell">
                    <div className="drag-cell-controls">
                      <button
                        type="button"
                        className="drag-handle"
                        aria-label={text.editor.dragTrack(track.name)}
                        draggable
                        onDragStart={(event) => handleDragStart(event, group, track.id)}
                        onDragEnd={handleDragEnd}
                        onKeyDown={(event) => handleKeyboardReorder(group, track.id, event.key)}
                      >
                        ↕
                      </button>
                      <button
                        type="button"
                        className="row-move-button"
                        aria-label={text.editor.moveUp(track.name)}
                        disabled={index === 0}
                        onClick={() => handleReorderByOffset(group, track.id, -1)}
                      >
                        ↑
                      </button>
                      <button
                        type="button"
                        className="row-move-button"
                        aria-label={text.editor.moveDown(track.name)}
                        disabled={index === tracks.length - 1}
                        onClick={() => handleReorderByOffset(group, track.id, 1)}
                      >
                        ↓
                      </button>
                    </div>
                  </td>
                  <td className="track-id-cell">{track.id}</td>
                  <td>
                    <input
                      type="text"
                      className="track-name-input"
                      aria-label={text.editor.trackName(track.name)}
                      value={track.name}
                      onChange={(event) => {
                        if (group === 'audio') {
                          updateAudioTrack(track.id, (current) => ({ ...current, name: event.target.value }));
                          return;
                        }
                        updateSubtitleTrack(track.id, (current) => ({ ...current, name: event.target.value }));
                      }}
                    />
                  </td>
                  <td>
                    <input
                      type="text"
                      className="track-language-input"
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
                    />
                  </td>
                  {isAudioTable ? <td className="track-audio-format-cell">{track.codecLabel || ''}</td> : null}
                  <td className="track-toggle-cell">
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
                  <td className="track-toggle-cell">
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
                    <td className="track-toggle-cell">
                      <Switch
                        aria-label={text.editor.forced(track.name)}
                        checked={Boolean(track.forced)}
                        disabled={!track.selected}
                        onChange={() => updateSubtitles(toggleTrackForced(draft.subtitles, track.id))}
                      />
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    );
  };

  return (
    <section className="workspace-card page-panel editor-panel editor-workspace">
      <div className="workspace-header">
        <div>
          <h2>{text.editor.title}</h2>
        </div>
      </div>

      <datalist id="common-track-languages">
        {commonTrackLanguages.map((code) => (
          <option key={code} value={code} />
        ))}
      </datalist>

      {warnings.length > 0 ? (
        <section className="editor-warnings-card editor-section-card" role="status">
          <h3>{text.editor.warningsHeading}</h3>
          <ul className="editor-warnings-list">
            {warnings.map((warning, idx) => (
              <li key={`${warning.code}-${idx}`}>{formatResolveWarning(warning, locale)}</li>
            ))}
          </ul>
        </section>
      ) : null}

      <div className="editor-overview-grid">
        <div className="editor-overview-row">
          <article className="editor-overview-card editor-section-card">
            <div className="stack editor-field-full">
              <label htmlFor="draft-title">{text.editor.titleLabel}</label>
              <input
                id="draft-title"
                type="text"
                value={draft.title || ''}
                onChange={(event) => updateTitle(event.target.value)}
              />
              <p className="editor-meta-line">{text.editor.titleHint}</p>
            </div>
          </article>

          <article className="editor-overview-card editor-section-card">
            <div className="stack editor-field-full">
              <label htmlFor="video-track-name">{text.editor.videoTrackNameLabel}</label>
              <input
                id="video-track-name"
                type="text"
                value={draft.video.name}
                onChange={(event) => updateVideoName(event.target.value)}
              />
            </div>
            <p className="editor-meta-line">
              {text.editor.videoSourceAttributes}: {formatVideoSourceAttributes(draft.video)}
            </p>
          </article>

          <article className="editor-overview-card editor-section-card">
            <div className="stack editor-field-full">
              <label htmlFor="release-group">{text.editor.releaseGroupLabel}</label>
              <input
                id="release-group"
                type="text"
                placeholder={text.editor.releaseGroupPlaceholder}
                value={draft.releaseGroup || ''}
                onChange={(event) => updateReleaseGroup(event.target.value)}
              />
              <p className="editor-meta-line">{text.editor.releaseGroupHint}</p>
            </div>
          </article>
        </div>

        {typeof filenamePreview === 'string' ? (
          <article className="editor-overview-card editor-overview-card-wide editor-section-card">
            <p>
              <strong>{text.editor.liveFilenamePreview}:</strong> {filenamePreview}
            </p>
            {onFilenameChange ? (
              <div className="stack">
                <label htmlFor="output-filename">{text.editor.outputFilename}</label>
                <div className="editor-filename-row">
                  <input
                    id="output-filename"
                    type="text"
                    value={outputFilename || ''}
                    onChange={(event) => onFilenameChange(event.target.value)}
                  />
                  {filenameEdited && onResetFilename ? (
                    <Button variant="subtle" onClick={onResetFilename}>
                      {text.editor.resetFilenameButton}
                    </Button>
                  ) : null}
                </div>
                {filenameError ? (
                  <p className="error-text">{text.editor.filenameErrors[filenameError]}</p>
                ) : null}
              </div>
            ) : null}
          </article>
        ) : null}
      </div>

      <section className="editor-track-section editor-section-card">
        <div className="section-heading">
          <h3>{text.editor.audioHeading}</h3>
          <div className="section-heading-actions">
            <Button
              variant="subtle"
              className="section-heading-button"
              onClick={() => updateAudio(setAllTracksSelected(draft.audio, true))}
            >
              {text.editor.selectAll}
            </Button>
            <Button
              variant="subtle"
              className="section-heading-button"
              onClick={() => updateAudio(setAllTracksSelected(draft.audio, false))}
            >
              {text.editor.deselectAll}
            </Button>
            <Button
              variant="subtle"
              className="section-heading-button"
              aria-label={text.editor.recommendAudio}
              onClick={() => updateAudio(applyRecommendedTrackSelection(draft.audio))}
            >
              {text.editor.recommendButton}
            </Button>
          </div>
        </div>
        {renderTrackTable('audio', draft.audio)}
      </section>

      <section className="editor-track-section editor-section-card">
        <div className="section-heading">
          <h3>{text.editor.subtitlesHeading}</h3>
          {draft.subtitles.length > 0 ? (
            <div className="section-heading-actions">
              <Button
                variant="subtle"
                className="section-heading-button"
                onClick={() => updateSubtitles(setAllTracksSelected(draft.subtitles, true))}
              >
                {text.editor.selectAll}
              </Button>
              <Button
                variant="subtle"
                className="section-heading-button"
                onClick={() => updateSubtitles(setAllTracksSelected(draft.subtitles, false))}
              >
                {text.editor.deselectAll}
              </Button>
              <Button
                variant="subtle"
                className="section-heading-button"
                aria-label={text.editor.recommendSubtitles}
                onClick={() => updateSubtitles(applyRecommendedTrackSelection(draft.subtitles))}
              >
                {text.editor.recommendButton}
              </Button>
            </div>
          ) : null}
        </div>
        {draft.subtitles.length === 0 ? (
          <p className="muted-text">{text.editor.noSubtitles}</p>
        ) : (
          renderTrackTable('subtitles', draft.subtitles)
        )}
        {onBack || onNext ? (
          <div className="row editor-actions">
            {onBack ? (
              <Button variant="subtle" onClick={onBack}>
                {text.editor.backButton}
              </Button>
            ) : null}
            {onNext ? (
              <Button onClick={onNext} disabled={filenameError !== null}>
                {text.editor.nextButton}
              </Button>
            ) : null}
          </div>
        ) : null}
      </section>
    </section>
  );
}
