export type SourceType = 'bdmv' | 'iso';

export type SourceEntry = {
  id: string;
  name: string;
  path: string;
  type: SourceType;
  size: number;
  modifiedAt: string;
};

export type SessionInfo = {
  authenticated: boolean;
  outputDir?: string;
};

export type ParsedBDInfo = {
  playlistName: string;
  discTitle?: string;
  duration?: string;
  audioLabels: string[];
  subtitleLabels: string[];
  rawText: string;
};

export type ResolveWarning = {
  code: string;
  message: string;
  params?: Record<string, string>;
};

export type DraftVideo = {
  name: string;
  codec: string;
  resolution: string;
  hdrType?: string;
  dvProfile?: string;
};

export type DraftTrack = {
  id: string;
  sourceIndex: number;
  name: string;
  language: string;
  codecLabel?: string;
  selected: boolean;
  default: boolean;
  forced?: boolean;
};

export type Draft = {
  title?: string;
  releaseGroup?: string;
  sourceId?: string;
  playlistName?: string;
  outputDir?: string;
  dvMergeEnabled?: boolean;
  video: DraftVideo;
  audio: DraftTrack[];
  subtitles: DraftTrack[];
};

export type CreateJobRequest = {
  sourceId: string;
  playlistName: string;
  outputFilename: string;
  overwrite?: boolean;
  title: string;
  video: DraftVideo;
  audio: DraftTrack[];
  subtitles: DraftTrack[];
};

export type JobStatus = 'running' | 'succeeded' | 'failed';

export type Job = {
  id: string;
  sourceName: string;
  outputName: string;
  outputPath?: string;
  playlistName: string;
  createdAt: string;
  status: JobStatus;
  progressPercent?: number;
  commandPreview?: string;
  message?: string;
};

export type CurrentJobSnapshot = {
  job: Job | null;
  logChunk: string;
  nextLogOffset: number;
  logReset: boolean;
};
