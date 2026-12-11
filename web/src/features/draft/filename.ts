import type { Draft, DraftTrack } from '../../api/types';

const letterOrDigitPattern = /^[\p{L}\p{N}]$/u;
const spacePattern = /^\s$/u;

function defaultSelectedAudio(draft: Draft): DraftTrack | undefined {
  return (
    draft.audio.find((track) => track.selected && track.default) ||
    draft.audio.find((track) => track.selected) ||
    draft.audio.find((track) => track.default)
  );
}

type SanitizeOptions = {
  allowAt?: boolean;
  mapUnderscoreToDot?: boolean;
  onlyCollapseDot?: boolean;
  trimPattern: RegExp;
};

function sanitizeSegment(value: string, options: SanitizeOptions): string {
  let out = '';
  let lastDot = false;
  let lastSpace = false;

  for (const ch of value) {
    if (
      letterOrDigitPattern.test(ch) ||
      ch === '(' ||
      ch === ')' ||
      (options.allowAt && ch === '@')
    ) {
      out += ch;
      lastDot = false;
      lastSpace = false;
      continue;
    }
    if (ch === '.' || ch === '+' || ch === '-' || ch === '_') {
      const mapped = options.mapUnderscoreToDot && ch === '_' ? '.' : ch;
      const blockedByDot = options.onlyCollapseDot ? mapped === '.' && lastDot : lastDot;
      if (!blockedByDot && out.length > 0) {
        out += mapped;
        lastDot = mapped === '.';
        lastSpace = false;
      }
      continue;
    }
    if (spacePattern.test(ch)) {
      if (!lastSpace && out.length > 0) {
        out += ' ';
        lastSpace = true;
        lastDot = false;
      }
    }
  }

  return out.replace(options.trimPattern, '');
}

function sanitizeFilename(value: string): string {
  return sanitizeSegment(value, {
    mapUnderscoreToDot: true,
    trimPattern: /^[ .]+|[ .]+$/g,
  });
}

function sanitizeReleaseGroup(value: string): string {
  return sanitizeSegment(value, {
    allowAt: true,
    onlyCollapseDot: true,
    trimPattern: /^[ .-]+|[ .-]+$/g,
  });
}

function buildHDRLabel(hdrType: string | undefined, dvMergeEnabled: boolean | undefined): string {
  let hdrLabel = (hdrType || '').trim();
  if (dvMergeEnabled && !hdrLabel.toUpperCase().includes('DV')) {
    hdrLabel = 'DV.HDR';
  }
  if (hdrLabel.trim().toUpperCase() === 'HDR.DV') {
    hdrLabel = 'DV.HDR';
  }
  return hdrLabel;
}

export function buildFilenamePreview(draft: Draft, fallbackTitle: string): string {
  const title = (draft.title || fallbackTitle || 'Untitled').trim();
  const resolution = (draft.video.resolution || '').trim();
  const left = [title, resolution].filter(Boolean).join(' - ');
  const hdrLabel = buildHDRLabel(draft.video.hdrType, draft.dvMergeEnabled);
  const videoCodec = (draft.video.codec || '').trim();
  const defaultAudio = defaultSelectedAudio(draft);
  const audioLabel = (defaultAudio?.codecLabel || '').trim() || 'UnknownAudio';

  const parts = [left, 'BluRay', 'Remux', hdrLabel, videoCodec, audioLabel].filter(
    (part) => part.trim().length > 0
  );
  const base = sanitizeFilename(parts.join('.'));
  const releaseGroup = sanitizeReleaseGroup(draft.releaseGroup || '');
  return `${releaseGroup ? `${base}-${releaseGroup}` : base}.mkv`;
}

export type FilenameValidationError = 'empty' | 'missing_extension' | 'invalid_chars';

const invalidFilenameCharPattern = /[/\\\0:*?"<>|]/;

export function validateOutputFilename(value: string): FilenameValidationError | null {
  const trimmed = value.trim();
  if (!trimmed) {
    return 'empty';
  }
  if (
    trimmed === '.' ||
    trimmed === '..' ||
    invalidFilenameCharPattern.test(trimmed) ||
    trimmed.endsWith('.')
  ) {
    return 'invalid_chars';
  }
  if (!trimmed.toLowerCase().endsWith('.mkv') || trimmed.length <= 4) {
    return 'missing_extension';
  }
  return null;
}
