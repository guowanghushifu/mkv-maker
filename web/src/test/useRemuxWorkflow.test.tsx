import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { localeStorageKey } from '../i18n';
import { useRemuxWorkflow } from '../useRemuxWorkflow';
import { workflowStorageKey } from '../workflowState';

const remuxCompletionAlertMock = vi.hoisted(() => ({
  playRemuxCompletionChime: vi.fn(() => Promise.resolve()),
  prepareRemuxCompletionAlerts: vi.fn(() => Promise.resolve()),
  showRemuxCompletionNotification: vi.fn(),
}));

vi.mock('../remuxCompletionAlert', () => remuxCompletionAlertMock);

const source = {
  id: 'disc-1',
  name: 'Nightcrawler Disc',
  path: '/bd_input/Nightcrawler/BDMV',
  type: 'bdmv' as const,
  size: 1,
  modifiedAt: '2026-03-29T12:00:00Z',
};

const isoSource = {
  id: 'iso-1',
  name: 'Nightcrawler ISO',
  path: '/bd_input/Nightcrawler.iso',
  type: 'iso' as const,
  size: 1,
  modifiedAt: '2026-03-29T12:00:00Z',
};

const parsedBDInfo = {
  playlistName: '00800.MPLS',
  rawText: 'PLAYLIST REPORT',
  audioLabels: ['TrueHD'],
  subtitleLabels: ['English'],
};

const draft = {
  title: 'Nightcrawler',
  outputDir: '/remux',
  dvMergeEnabled: true,
  video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
  audio: [
    {
      id: 'A1',
      sourceIndex: 0,
      name: 'English',
      language: 'eng',
      codecLabel: 'TrueHD.7.1.Atmos',
      selected: true,
      default: true,
    },
  ],
  subtitles: [{ id: 'S1', sourceIndex: 0, name: 'English', language: 'eng', selected: true, default: true }],
};

function jsonResponse(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function snapshotResponse(
  job: Record<string, unknown> | null,
  logChunk = '',
  nextLogOffset = logChunk.length,
  logReset = true
) {
  return jsonResponse({ job, logChunk, nextLogOffset, logReset }, 200);
}

async function flushMountWithFakeTimers() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(0);
    for (let i = 0; i < 6; i += 1) {
      await Promise.resolve();
    }
  });
}

function installFetchMock({
  authenticated = true,
  outputDir = '/remux',
  currentJob = null,
  currentLog = '',
  scanSources = [source],
}: {
  authenticated?: boolean;
  outputDir?: string;
  currentJob?: Record<string, unknown> | null;
  currentLog?: string;
  scanSources?: typeof source[];
}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const pathname = new URL(String(input), 'http://localhost').pathname;
    const method = init?.method || 'GET';

    if (pathname === '/api/session' && method === 'GET') {
      return jsonResponse(authenticated ? { authenticated: true, outputDir } : { authenticated: false });
    }

    if (pathname === '/api/jobs/current' && method === 'GET') {
      const chunk = currentJob ? currentLog : '';
      return snapshotResponse(currentJob, chunk, chunk.length, true);
    }

    if (pathname === '/api/sources' && method === 'GET') {
      return jsonResponse(scanSources);
    }

    return new Response('', { status: 500 });
  });

  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  window.localStorage.clear();
});

describe('useRemuxWorkflow', () => {
  it('hydrates workflow context from persisted state when /api/session reports authenticated', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        outputFilename: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        filenameEdited: false,
      })
    );
    installFetchMock({});

    const { result } = renderHook(() => useRemuxWorkflow());

    await waitFor(() => {
      expect(result.current.authStatus).toBe('authenticated');
      expect(result.current.currentStep).toBe('review');
      expect(result.current.layoutContext.source).toBe('Nightcrawler Disc');
      expect(result.current.layoutContext.playlist).toBe('00800.MPLS');
      expect(result.current.layoutContext.output).toBe(
        'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv'
      );
      expect(result.current.layoutContext.task).toBe('Ready');
    });
  });

  it('surfaces running job status in the layout context after polling current job', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );
    installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
      },
      currentLog: '[2026-03-29T12:00:00Z] remux started',
    });

    const { result } = renderHook(() => useRemuxWorkflow());

    await waitFor(() => {
      expect(result.current.currentJob?.status).toBe('running');
      expect(result.current.layoutContext.task).toBe('Running');
    });
    expect(JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').currentJobId).toBe(
      'job-123'
    );
  });

  it('does not let a delayed running snapshot overwrite newer persisted workflow edits', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler Original - 2160p.mkv',
        outputFilename: 'Nightcrawler Original - 2160p.mkv',
        filenameEdited: true,
        currentJobId: 'job-123',
      })
    );
    let resolveCurrentJob: ((response: Response) => void) | null = null;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return Promise.resolve(jsonResponse({ authenticated: true, outputDir: '/remux' }));
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return new Promise<Response>((resolve) => {
          resolveCurrentJob = resolve;
        });
      }
      return Promise.resolve(new Response('', { status: 500 }));
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => {
      expect(resolveCurrentJob).not.toBeNull();
    });

    act(() => {
      result.current.updateOutputFilename('Nightcrawler Edited - 2160p.mkv');
    });
    await waitFor(() => {
      expect(
        JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').outputFilename
      ).toBe('Nightcrawler Edited - 2160p.mkv');
    });

    await act(async () => {
      resolveCurrentJob?.(
        snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler Original - 2160p.mkv',
            outputPath: '/remux/Nightcrawler Original - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-03-29T12:00:00Z',
            status: 'running',
          },
          '[2026-03-29T12:00:00Z] remux started'
        )
      );
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(result.current.currentJob?.status).toBe('running');
    });

    expect(JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').outputFilename).toBe(
      'Nightcrawler Edited - 2160p.mkv'
    );
  });

  it('ignores an untracked historical succeeded job on workflow restore', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );
    const fetchMock = installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:10:00Z] remux finished',
    });

    const { result } = renderHook(() => useRemuxWorkflow());

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([input]) => String(input).includes('/api/jobs/current'))
      ).toBe(true);
      expect(result.current.authStatus).toBe('authenticated');
    });

    expect(result.current.currentJob).toBeNull();
    expect(result.current.currentJobLog).toBe('');
    expect(result.current.layoutContext.task).toBe('Ready');

    expect(remuxCompletionAlertMock.playRemuxCompletionChime).not.toHaveBeenCalled();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).not.toHaveBeenCalled();
  });

  it('clears a persisted job id that does not match the latest terminal job', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
        currentJobId: 'job-old',
      })
    );
    const fetchMock = installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:10:00Z] remux finished',
    });

    const { result } = renderHook(() => useRemuxWorkflow());

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([input]) => String(input).includes('/api/jobs/current'))
      ).toBe(true);
      expect(JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').currentJobId).toBeNull();
    });

    expect(result.current.currentJob).toBeNull();
  });

  it('restores a succeeded job tracked by the persisted workflow', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
        currentJobId: 'job-123',
      })
    );
    installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:10:00Z] remux finished',
    });

    const { result } = renderHook(() => useRemuxWorkflow());

    await waitFor(() => {
      expect(result.current.currentJob?.id).toBe('job-123');
      expect(result.current.currentJobLog).toContain('remux finished');
    });

    expect(remuxCompletionAlertMock.playRemuxCompletionChime).not.toHaveBeenCalled();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).not.toHaveBeenCalled();
  });

  it('persists the submitted job id before a current-job snapshot is available', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );
    let submitted = false;
    let persistedJobIdAtSnapshotRequest: unknown;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (submitted) {
          persistedJobIdAtSnapshotRequest = JSON.parse(
            window.localStorage.getItem(workflowStorageKey) ?? '{}'
          ).currentJobId;
        }
        return snapshotResponse(null);
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    expect(result.current.currentJob?.id).toBe('job-123');
    expect(persistedJobIdAtSnapshotRequest).toBe('job-123');
    expect(JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').currentJobId).toBe(
      'job-123'
    );
  });

  it('submits slim CreateJobRequest payload without bdinfo, source, or outputPath', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        outputFilename: 'CustomOutput.mkv',
        filenameEdited: true,
      })
    );

    let capturedSubmitBody: Record<string, unknown> | null = null;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return snapshotResponse(null);
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        capturedSubmitBody = JSON.parse(String(init?.body)) as Record<string, unknown>;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'CustomOutput.mkv',
            outputPath: '/remux/CustomOutput.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    expect(capturedSubmitBody).toEqual({
      sourceId: 'disc-1',
      playlistName: '00800.MPLS',
      outputFilename: 'CustomOutput.mkv',
      title: 'Nightcrawler',
      video: draft.video,
      audio: draft.audio,
      subtitles: draft.subtitles,
    });
    expect('bdinfo' in (capturedSubmitBody ?? {})).toBe(false);
    expect('source' in (capturedSubmitBody ?? {})).toBe(false);
    expect('outputPath' in (capturedSubmitBody ?? {})).toBe(false);
  });

  it('updates filenamePreview and outputFilename synchronously on draft edits without HTTP calls', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'editor',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: '',
        outputFilename: '',
        filenameEdited: false,
      })
    );
    const fetchMock = installFetchMock({});

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    const callsBeforeEdit = fetchMock.mock.calls.length;

    act(() => {
      result.current.updateDraft({ ...draft, title: 'Updated Film' });
    });

    expect(result.current.filenamePreview).toBe(
      'Updated Film - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv'
    );
    expect(result.current.outputFilename).toBe(
      'Updated Film - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv'
    );
    expect(fetchMock.mock.calls.length).toBe(callsBeforeEdit);

    act(() => {
      result.current.updateOutputFilename('ManualName.mkv');
      result.current.updateDraft({ ...draft, title: 'Ignored For Output' });
    });

    expect(result.current.filenamePreview).toBe(
      'Ignored For Output - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv'
    );
    expect(result.current.outputFilename).toBe('ManualName.mkv');
    expect(fetchMock.mock.calls.length).toBe(callsBeforeEdit);
  });

  it('alerts once when the started remux changes from running to succeeded', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        outputFilename: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        filenameEdited: false,
      })
    );

    let currentStatus: 'running' | 'succeeded' = 'running';
    let submitted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        const logText =
          currentStatus === 'running'
            ? '[2026-04-03T00:00:00Z] remux started'
            : '[2026-04-03T00:10:00Z] remux finished';
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: currentStatus,
          },
          logText
        );
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    expect(result.current.currentJob).toBeNull();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    expect(remuxCompletionAlertMock.prepareRemuxCompletionAlerts).toHaveBeenCalledTimes(1);
    expect(result.current.currentJob?.status).toBe('running');
    expect(JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').currentJobId).toBe(
      'job-123'
    );

    currentStatus = 'succeeded';

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(result.current.currentJob?.status).toBe('succeeded');
    expect(remuxCompletionAlertMock.playRemuxCompletionChime).toHaveBeenCalledTimes(1);
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledTimes(1);
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledWith({
      title: 'Remux completed',
      body: 'Output ready: Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
    });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(remuxCompletionAlertMock.playRemuxCompletionChime).toHaveBeenCalledTimes(1);
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledTimes(1);
  });

  it('shows the completion notification without waiting for the chime promise to settle', async () => {
    vi.useFakeTimers();
    let resolveChime: (() => void) | null = null;
    remuxCompletionAlertMock.playRemuxCompletionChime.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          resolveChime = resolve;
        })
    );
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let currentStatus: 'running' | 'succeeded' = 'running';
    let submitted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: currentStatus,
          },
          currentStatus === 'running' ? 'started' : 'finished'
        );
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    currentStatus = 'succeeded';

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(remuxCompletionAlertMock.playRemuxCompletionChime).toHaveBeenCalledTimes(1);
    expect(resolveChime).not.toBeNull();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledTimes(1);

    await act(async () => {
      resolveChime?.();
      await Promise.resolve();
    });

    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledTimes(1);
  });

  it('uses the latest locale copy when the remux completes after locale toggles', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        outputFilename: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        filenameEdited: false,
      })
    );

    let currentStatus: 'running' | 'succeeded' = 'running';
    let submitted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: currentStatus,
          },
          currentStatus === 'running' ? 'started' : 'finished'
        );
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    await act(async () => {
      result.current.toggleLocale();
    });

    currentStatus = 'succeeded';

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(result.current.locale).toBe('zh');
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledWith({
      title: 'Remux 已完成',
      body: '输出已就绪：Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
    });
  });

  it('does not alert when the started remux changes from running to failed', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let currentStatus: 'running' | 'failed' = 'running';
    let submitted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: currentStatus,
            message: currentStatus === 'failed' ? 'Remux failed.' : undefined,
          },
          currentStatus === 'running' ? 'started' : 'failed'
        );
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    expect(result.current.currentJob).toBeNull();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    expect(remuxCompletionAlertMock.prepareRemuxCompletionAlerts).toHaveBeenCalledTimes(1);

    currentStatus = 'failed';

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(result.current.currentJob?.status).toBe('failed');
    expect(remuxCompletionAlertMock.playRemuxCompletionChime).not.toHaveBeenCalled();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).not.toHaveBeenCalled();
  });

  it('remux submission still proceeds when prepareRemuxCompletionAlerts rejects', async () => {
    remuxCompletionAlertMock.prepareRemuxCompletionAlerts.mockRejectedValueOnce(new Error('no alerts'));
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let submitted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          '[2026-04-03T00:00:00Z] remux started'
        );
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/jobs',
        expect.objectContaining({
          method: 'POST',
        })
      );
      expect(result.current.currentJob?.id).toBe('job-123');
      expect(result.current.currentJob?.status).toBe('running');
      expect(result.current.submitError).toBeNull();
    });
  });

  it('starts alert preparation before the submit request begins', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    const callOrder: string[] = [];
    let submitted = false;
    remuxCompletionAlertMock.prepareRemuxCompletionAlerts.mockImplementationOnce(() => {
      callOrder.push('prepare');
      return Promise.resolve();
    });

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        callOrder.push('submit');
        expect(callOrder).toEqual(['prepare', 'submit']);
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          '[2026-04-03T00:00:00Z] remux started'
        );
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    expect(callOrder[0]).toBe('prepare');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/jobs',
      expect.objectContaining({
        method: 'POST',
      })
    );
  });

  it('clears armed alert state and ignores stale success snapshots after unauthorized reset', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let submitted = false;
    let currentJobRequests = 0;
    let resolveStaleJob: ((response: Response) => void) | null = null;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return Promise.resolve(jsonResponse({ authenticated: true, outputDir: '/remux' }));
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return Promise.resolve(
          jsonResponse(
            {
              id: 'job-123',
              sourceName: 'Nightcrawler Disc',
              outputName: 'Nightcrawler - 2160p.mkv',
              outputPath: '/remux/Nightcrawler - 2160p.mkv',
              playlistName: '00800.MPLS',
              createdAt: '2026-04-03T00:00:00Z',
              status: 'running',
            },
            202
          )
        );
      }
      if (pathname === '/api/jobs/current/stop' && method === 'POST') {
        return Promise.resolve(new Response('', { status: 401 }));
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return Promise.resolve(snapshotResponse(null));
        }
        currentJobRequests += 1;
        if (currentJobRequests === 1) {
          return Promise.resolve(
            snapshotResponse(
              {
                id: 'job-123',
                sourceName: 'Nightcrawler Disc',
                outputName: 'Nightcrawler - 2160p.mkv',
                outputPath: '/remux/Nightcrawler - 2160p.mkv',
                playlistName: '00800.MPLS',
                createdAt: '2026-04-03T00:00:00Z',
                status: 'running',
              },
              '[2026-04-03T00:00:00Z] remux started'
            )
          );
        }
        return new Promise((resolve) => {
          resolveStaleJob = resolve;
        });
      }

      return Promise.resolve(new Response('', { status: 500 }));
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(resolveStaleJob).not.toBeNull();

    await act(async () => {
      await result.current.handleStopCurrentJob();
    });

    expect(result.current.authStatus).toBe('unauthenticated');
    expect(result.current.currentStep).toBe('login');

    await act(async () => {
      resolveStaleJob?.(
        snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'succeeded',
          },
          'done'
        )
      );
      await Promise.resolve();
    });

    expect(result.current.currentJob).toBeNull();
    expect(remuxCompletionAlertMock.playRemuxCompletionChime).not.toHaveBeenCalled();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).not.toHaveBeenCalled();
  });

  it('clears armed alert state and invalidates stale snapshots when starting the next remux', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let submitted = false;
    let currentJobRequests = 0;
    let resolveStaleJob: ((response: Response) => void) | null = null;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return Promise.resolve(jsonResponse({ authenticated: true, outputDir: '/remux' }));
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return Promise.resolve(
          jsonResponse(
            {
              id: 'job-123',
              sourceName: 'Nightcrawler Disc',
              outputName: 'Nightcrawler - 2160p.mkv',
              outputPath: '/remux/Nightcrawler - 2160p.mkv',
              playlistName: '00800.MPLS',
              createdAt: '2026-04-03T00:00:00Z',
              status: 'running',
            },
            202
          )
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return Promise.resolve(snapshotResponse(null));
        }
        currentJobRequests += 1;
        if (currentJobRequests === 1) {
          return Promise.resolve(
            snapshotResponse(
              {
                id: 'job-123',
                sourceName: 'Nightcrawler Disc',
                outputName: 'Nightcrawler - 2160p.mkv',
                outputPath: '/remux/Nightcrawler - 2160p.mkv',
                playlistName: '00800.MPLS',
                createdAt: '2026-04-03T00:00:00Z',
                status: 'running',
              },
              '[2026-04-03T00:00:00Z] remux started'
            )
          );
        }
        return new Promise((resolve) => {
          resolveStaleJob = resolve;
        });
      }
      if (pathname === '/api/sources' && method === 'GET') {
        return Promise.resolve(jsonResponse([source]));
      }

      return Promise.resolve(new Response('', { status: 500 }));
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(resolveStaleJob).not.toBeNull();

    await act(async () => {
      await result.current.handleStartNextRemux();
    });

    expect(result.current.step).toBe('scan');
    expect(result.current.currentJob).toBeNull();

    await act(async () => {
      resolveStaleJob?.(
        snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'succeeded',
          },
          'done'
        )
      );
      await Promise.resolve();
    });

    expect(result.current.currentJob).toBeNull();
    expect(remuxCompletionAlertMock.playRemuxCompletionChime).not.toHaveBeenCalled();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).not.toHaveBeenCalled();
  });

  it('does not show an extra stale completion notification after reset when the chime promise resolves later', async () => {
    vi.useFakeTimers();
    let resolveChime: (() => void) | null = null;
    remuxCompletionAlertMock.playRemuxCompletionChime.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          resolveChime = resolve;
        })
    );
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let currentStatus: 'running' | 'succeeded' = 'running';
    let submitted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        submitted = true;
        return jsonResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: 'running',
          },
          202
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        if (!submitted) {
          return snapshotResponse(null);
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-03T00:00:00Z',
            status: currentStatus,
          },
          currentStatus === 'running' ? 'started' : 'finished'
        );
      }
      if (pathname === '/api/sources' && method === 'GET') {
        return jsonResponse([source]);
      }

      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    await act(async () => {
      await result.current.handleSubmitJob();
    });

    currentStatus = 'succeeded';

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(remuxCompletionAlertMock.playRemuxCompletionChime).toHaveBeenCalledTimes(1);
    expect(resolveChime).not.toBeNull();
    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledTimes(1);

    await act(async () => {
      await result.current.handleStartNextRemux();
    });

    expect(result.current.currentJob).toBeNull();

    await act(async () => {
      resolveChime?.();
      await Promise.resolve();
    });

    expect(remuxCompletionAlertMock.showRemuxCompletionNotification).toHaveBeenCalledTimes(1);
  });

  it('stops the running remux and receives terminal status and final log atomically in one snapshot', async () => {
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let stopped = false;
    const initialLog = '[2026-04-02T00:00:00Z] remux started\n';
    const cancelLog = '[2026-04-02T00:00:01Z] remux canceled\n';
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost');
      const method = init?.method || 'GET';

      if (url.pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (url.pathname === '/api/jobs/current/stop' && method === 'POST') {
        stopped = true;
        return new Response('', { status: 202 });
      }
      if (url.pathname === '/api/jobs/current' && method === 'GET') {
        if (!stopped) {
          return snapshotResponse(
            {
              id: 'job-123',
              sourceName: 'Nightcrawler Disc',
              outputName: 'Nightcrawler - 2160p.mkv',
              outputPath: '/remux/Nightcrawler - 2160p.mkv',
              playlistName: '00800.MPLS',
              createdAt: '2026-04-02T00:00:00Z',
              status: 'running',
            },
            initialLog,
            initialLog.length,
            true
          );
        }
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-02T00:00:00Z',
            status: 'failed',
            message: 'Remux canceled.',
          },
          cancelLog,
          initialLog.length + cancelLog.length,
          false
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.currentJob?.status).toBe('running'));

    const callsBeforeStop = fetchMock.mock.calls.length;
    await act(async () => {
      await result.current.handleStopCurrentJob();
    });

    await waitFor(() => {
      expect(result.current.currentJob?.status).toBe('failed');
      expect(result.current.currentJob?.message).toBe('Remux canceled.');
      expect(result.current.currentJobLog).toBe(initialLog + cancelLog);
    });

    const currentSnapshotCallsAfterStop = fetchMock.mock.calls
      .slice(callsBeforeStop)
      .filter(([input]) => new URL(String(input), 'http://localhost').pathname === '/api/jobs/current');
    expect(currentSnapshotCallsAfterStop).toHaveLength(1);
    expect(
      fetchMock.mock.calls.some(([input]) => String(input).includes('/api/jobs/current/log'))
    ).toBe(false);
  });

  it('appends incremental log chunks across polls using logJobId and logOffset, and resets on logReset', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let pollCount = 0;
    const requestedURLs: string[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost');
      const method = init?.method || 'GET';

      if (url.pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (url.pathname === '/api/jobs/current' && method === 'GET') {
        requestedURLs.push(String(input));
        pollCount += 1;
        const job = {
          id: 'job-123',
          sourceName: 'Nightcrawler Disc',
          outputName: 'Nightcrawler - 2160p.mkv',
          outputPath: '/remux/Nightcrawler - 2160p.mkv',
          playlistName: '00800.MPLS',
          createdAt: '2026-04-02T00:00:00Z',
          status: pollCount >= 3 ? 'succeeded' : 'running',
        };
        if (pollCount === 1) {
          return snapshotResponse(job, 'line1\n', 6, true);
        }
        if (pollCount === 2) {
          return snapshotResponse(job, 'line2\n', 12, false);
        }
        return snapshotResponse(job, 'restarted\n', 10, true);
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    expect(result.current.currentJobLog).toBe('line1\n');
    expect(requestedURLs[0]).toBe('/api/jobs/current');

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(requestedURLs[1]).toBe('/api/jobs/current?logJobId=job-123&logOffset=6');
    expect(result.current.currentJobLog).toBe('line1\nline2\n');

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(requestedURLs[2]).toBe('/api/jobs/current?logJobId=job-123&logOffset=12');
    expect(result.current.currentJobLog).toBe('restarted\n');
  });

  it('surfaces the localized stop failure message when stopping the current remux fails', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs/current/stop' && method === 'POST') {
        return new Response('', { status: 500 });
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-02T00:00:00Z',
            status: 'running',
          },
          '[2026-04-02T00:00:00Z] remux started'
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.currentJob?.status).toBe('running'));

    await act(async () => {
      await result.current.handleStopCurrentJob();
    });

    await waitFor(() => {
      expect(result.current.submitError).toBe('Failed to stop remux job.');
    });
  });

  it('does not keep stopFailed when stop races with a job that already finished', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let stopAttempted = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs/current/stop' && method === 'POST') {
        stopAttempted = true;
        return new Response('', { status: 404 });
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-02T00:00:00Z',
            status: stopAttempted ? 'failed' : 'running',
            message: stopAttempted ? 'Remux canceled.' : undefined,
          },
          stopAttempted ? '[2026-04-02T00:00:01Z] remux canceled' : '[2026-04-02T00:00:00Z] remux started'
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.currentJob?.status).toBe('running'));

    await act(async () => {
      await result.current.handleStopCurrentJob();
    });

    await waitFor(() => {
      expect(result.current.currentJob?.status).toBe('failed');
      expect(result.current.currentJobLog).toContain('canceled');
      expect(result.current.submitError).toBeNull();
    });
  });

  it('does not let a stale polling snapshot overwrite the canceled job after stop', async () => {
    vi.useFakeTimers();
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let currentJobRequests = 0;
    let resolveStaleJob: ((response: Response) => void) | null = null;

    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return Promise.resolve(jsonResponse({ authenticated: true, outputDir: '/remux' }));
      }
      if (pathname === '/api/jobs/current/stop' && method === 'POST') {
        return Promise.resolve(new Response('', { status: 202 }));
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        currentJobRequests += 1;
        if (currentJobRequests === 1) {
          return Promise.resolve(
            snapshotResponse(
              {
                id: 'job-123',
                sourceName: 'Nightcrawler Disc',
                outputName: 'Nightcrawler - 2160p.mkv',
                outputPath: '/remux/Nightcrawler - 2160p.mkv',
                playlistName: '00800.MPLS',
                createdAt: '2026-04-02T00:00:00Z',
                status: 'running',
              },
              '[2026-04-02T00:00:00Z] remux started'
            )
          );
        }
        if (currentJobRequests === 2) {
          return new Promise((resolve) => {
            resolveStaleJob = resolve;
          });
        }
        return Promise.resolve(
          snapshotResponse(
            {
              id: 'job-123',
              sourceName: 'Nightcrawler Disc',
              outputName: 'Nightcrawler - 2160p.mkv',
              outputPath: '/remux/Nightcrawler - 2160p.mkv',
              playlistName: '00800.MPLS',
              createdAt: '2026-04-02T00:00:00Z',
              status: 'failed',
              message: 'Remux canceled.',
            },
            '[2026-04-02T00:00:01Z] remux canceled'
          )
        );
      }

      return Promise.resolve(new Response('', { status: 500 }));
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await flushMountWithFakeTimers();

    expect(result.current.currentJob?.status).toBe('running');

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });

    expect(resolveStaleJob).not.toBeNull();

    await act(async () => {
      await result.current.handleStopCurrentJob();
    });

    expect(result.current.currentJob?.status).toBe('failed');
    expect(result.current.currentJob?.message).toBe('Remux canceled.');
    expect(result.current.currentJobLog).toContain('canceled');

    await act(async () => {
      resolveStaleJob?.(
        snapshotResponse(
          {
            id: 'job-123',
            sourceName: 'Nightcrawler Disc',
            outputName: 'Nightcrawler - 2160p.mkv',
            outputPath: '/remux/Nightcrawler - 2160p.mkv',
            playlistName: '00800.MPLS',
            createdAt: '2026-04-02T00:00:00Z',
            status: 'running',
          },
          '[2026-04-02T00:00:00Z] remux started'
        )
      );
      await Promise.resolve();
    });

    expect(result.current.currentJob?.status).toBe('failed');
    expect(result.current.currentJob?.message).toBe('Remux canceled.');
    expect(result.current.currentJobLog).toContain('canceled');
  });

  it('clears workflow editing state and rescans sources when starting the next remux', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: true,
        currentJobId: 'job-123',
      })
    );
    installFetchMock({});

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleStartNextRemux();
    });

    await waitFor(() => {
      expect(result.current.step).toBe('scan');
      expect(result.current.sources).toEqual([source]);
      expect(result.current.selectedSourceId).toBeNull();
      expect(result.current.bdinfoText).toBe('');
      expect(result.current.parsedBDInfo).toBeNull();
      expect(result.current.draft).toBeNull();
      expect(result.current.outputFilename).toBe('');
      expect(JSON.parse(window.localStorage.getItem(workflowStorageKey) ?? '{}').currentJobId).toBeNull();
    });
  });

  it('clears the previous completed task snapshot when selecting a source for the next remux', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source, isoSource],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
        currentJobId: 'job-123',
      })
    );
    installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
        progressPercent: 100,
      },
      currentLog: '[2026-03-29T12:10:00Z] remux finished',
    });

    const { result } = renderHook(() => useRemuxWorkflow());

    await waitFor(() => {
      expect(result.current.currentJob?.status).toBe('succeeded');
      expect(result.current.currentJobLog).toContain('remux finished');
    });

    act(() => {
      result.current.handleSourceSelect(isoSource.id);
    });

    expect(result.current.selectedSourceId).toBe(isoSource.id);
    expect(result.current.currentJob).toBeNull();
    expect(result.current.currentJobLog).toBe('');
  });

  it('handles 409 output_file_exists conflict and supports confirmed overwrite retry + filename reset', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        resolveWarnings: [{ code: 'multi_angle_playlist', message: '2 angle titles' }],
        draft,
        filenamePreview: 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.TrueHD.7.1.Atmos.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: true,
      })
    );

    const jobBodies: Record<string, unknown>[] = [];
    const startedJob = {
      id: 'job-overwrite-1',
      sourceName: source.name,
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00800.MPLS',
      createdAt: '2026-03-29T12:00:00Z',
      status: 'running',
      progressPercent: 5,
    };
    let activeJob: Record<string, unknown> | null = null;

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const pathname = new URL(String(input), 'http://localhost').pathname;
        const method = init?.method || 'GET';
        if (pathname === '/api/session') {
          return jsonResponse({ authenticated: true, outputDir: '/remux' });
        }
        if (pathname === '/api/jobs/current') {
          return snapshotResponse(activeJob, '', 0, true);
        }
        if (pathname === '/api/jobs' && method === 'POST') {
          const payload = JSON.parse(String(init?.body)) as Record<string, unknown>;
          jobBodies.push(payload);
          if (!payload.overwrite) {
            return jsonResponse(
              {
                error: {
                  code: 'output_file_exists',
                  message: 'output file already exists',
                  path: '/remux/Nightcrawler - 2160p.mkv',
                },
              },
              409
            );
          }
          activeJob = startedJob;
          return jsonResponse(startedJob, 202);
        }
        return new Response('', { status: 500 });
      })
    );

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));
    expect(result.current.resolveWarnings).toEqual([{ code: 'multi_angle_playlist', message: '2 angle titles' }]);

    act(() => {
      result.current.updateOutputFilename('Bad:Name.mkv');
    });
    await act(async () => {
      await result.current.handleSubmitJob();
    });
    expect(result.current.submitError).toContain('cannot contain');
    expect(jobBodies).toHaveLength(0);

    act(() => {
      result.current.updateOutputFilename('Nightcrawler - 2160p.mkv');
    });
    await act(async () => {
      await result.current.handleSubmitJob();
    });
    expect(result.current.overwriteConflictPath).toBe('/remux/Nightcrawler - 2160p.mkv');
    expect(result.current.submitError).toBeNull();
    expect(jobBodies[0].overwrite).toBeUndefined();

    await act(async () => {
      await result.current.handleSubmitJob({ overwrite: true });
    });
    expect(result.current.overwriteConflictPath).toBeNull();
    expect(result.current.currentJob?.id).toBe('job-overwrite-1');
    expect(jobBodies[1].overwrite).toBe(true);

    act(() => {
      result.current.resetOutputFilename();
    });
    expect(result.current.filenameEdited).toBe(false);
    expect(result.current.outputFilename).toBe(result.current.filenamePreview);
  });

  it('defaults empty video.name from formatted attributes on resolve, preserves server video.name, and allows clearing via updateDraft', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'bdinfo',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo: null,
        draft: null,
        filenamePreview: '',
        outputFilename: '',
        filenameEdited: false,
      })
    );

    let resolveCount = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const pathname = new URL(String(input), 'http://localhost').pathname;
        const method = init?.method || 'GET';
        if (pathname === '/api/session' && method === 'GET') {
          return jsonResponse({ authenticated: true, outputDir: '/remux' });
        }
        if (pathname === '/api/jobs/current' && method === 'GET') {
          return snapshotResponse(null);
        }
        if (pathname === '/api/sources/resolve' && method === 'POST') {
          resolveCount += 1;
          if (resolveCount === 1) {
            return jsonResponse({
              draft: {
                ...draft,
                sourceId: source.id,
                playlistName: '00800.MPLS',
                video: {
                  name: '',
                  codec: 'HEVC',
                  resolution: '2160p',
                  hdrType: 'DV.HDR',
                  dvProfile: 'P7 MEL',
                },
              },
              bdinfo: parsedBDInfo,
            });
          }
          return jsonResponse({
            draft: {
              ...draft,
              sourceId: source.id,
              playlistName: '00800.MPLS',
              video: {
                name: 'HEVC / 2160p / DV.HDR (P7 FEL)',
                codec: 'HEVC',
                resolution: '2160p',
                hdrType: 'DV.HDR',
                dvProfile: 'P7 FEL',
              },
            },
            bdinfo: parsedBDInfo,
          });
        }
        return new Response('', { status: 500 });
      })
    );

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleParseBDInfo();
    });
    expect(result.current.step).toBe('editor');
    expect(result.current.draft?.video.name).toBe('HEVC / 2160p / DV.HDR (P7 MEL)');

    await act(async () => {
      await result.current.handleParseBDInfo();
    });
    expect(result.current.draft?.video.name).toBe('HEVC / 2160p / DV.HDR (P7 FEL)');

    act(() => {
      if (!result.current.draft) {
        return;
      }
      result.current.updateDraft({
        ...result.current.draft,
        video: {
          ...result.current.draft.video,
          name: '',
        },
      });
    });
    expect(result.current.draft?.video.name).toBe('');
  });

  it('blocks BDInfo submission client-side without calling /api/sources/resolve when a remux job is running', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'bdinfo',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo: null,
        draft: null,
        filenamePreview: '',
        outputFilename: '',
        filenameEdited: false,
      })
    );

    const fetchMock = installFetchMock({
      currentJob: {
        id: 'job-running-1',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-12-11T08:00:00Z',
        status: 'running',
      },
    });

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.currentJob?.status).toBe('running'));

    await act(async () => {
      await result.current.handleParseBDInfo();
    });

    expect(result.current.bdinfoError).toBe('A remux is already running. Please wait for it to finish.');
    expect(result.current.step).toBe('bdinfo');
    expect(
      fetchMock.mock.calls.some(([input]) => new URL(String(input), 'http://localhost').pathname === '/api/sources/resolve')
    ).toBe(false);
  });

  it('handles 409 task_already_running and resolve_in_progress on BDInfo resolve, job submit, and 429 login limit', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'bdinfo',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );

    let resolveStatusCode: 'task_already_running' | 'resolve_in_progress' = 'resolve_in_progress';
    let currentRunningJob: Record<string, unknown> | null = null;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return jsonResponse({ authenticated: true, outputDir: '/remux' });
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return snapshotResponse(currentRunningJob);
      }
      if (pathname === '/api/sources/resolve' && method === 'POST') {
        return jsonResponse(
          { error: { code: resolveStatusCode, message: resolveStatusCode } },
          409
        );
      }
      if (pathname === '/api/jobs' && method === 'POST') {
        return jsonResponse(
          { error: { code: 'resolve_in_progress', message: 'source resolve is already in progress' } },
          409
        );
      }
      if (pathname === '/api/login' && method === 'POST') {
        return jsonResponse(
          { error: { code: 'too_many_requests', message: 'too many failed login attempts' } },
          429
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const { result } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(result.current.authStatus).toBe('authenticated'));

    await act(async () => {
      await result.current.handleParseBDInfo();
    });
    expect(result.current.bdinfoError).toBe('Another track resolution is already in progress. Please wait.');

    resolveStatusCode = 'task_already_running';
    currentRunningJob = {
      id: 'job-bg-1',
      sourceName: 'Nightcrawler Disc',
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00800.MPLS',
      createdAt: '2026-12-11T08:00:00Z',
      status: 'running',
    };
    await act(async () => {
      await result.current.handleParseBDInfo();
    });
    expect(result.current.bdinfoError).toBe('A remux is already running. Please wait for it to finish.');
    await waitFor(() => expect(result.current.currentJob?.id).toBe('job-bg-1'));

    // Also verify 409 resolve_in_progress during handleSubmitJob when local job isn't running.
    currentRunningJob = null;
    await act(async () => {
      await result.current.handleStartNextRemux();
    });
    // Reset to review with no running job
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: 'Nightcrawler - 2160p.mkv',
        outputFilename: 'Nightcrawler - 2160p.mkv',
        filenameEdited: false,
      })
    );
    const { result: submitResult } = renderHook(() => useRemuxWorkflow());
    await waitFor(() => expect(submitResult.current.authStatus).toBe('authenticated'));
    await act(async () => {
      await submitResult.current.handleSubmitJob();
    });
    expect(submitResult.current.submitError).toBe('Another track resolution is already in progress. Please wait.');

    await act(async () => {
      await submitResult.current.handleLogin('bad');
    });
    expect(submitResult.current.loginError).toBe('Too many failed login attempts. Please try again later.');
  });
});
