import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import { localeStorageKey } from '../i18n';
import { themeStorageKey } from '../theme';
import { workflowStorageKey } from '../workflowState';

const source = {
  id: 'disc-1',
  name: 'Nightcrawler Disc',
  path: '/bd_input/Nightcrawler/BDMV',
  type: 'bdmv' as const,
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
  audio: [{ id: 'A1', sourceIndex: 0, name: 'English', language: 'eng', selected: true, default: true }],
  subtitles: [{ id: 'S1', sourceIndex: 0, name: 'English', language: 'eng', selected: true, default: true }],
};

const expectedDefaultFilename = 'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.UnknownAudio.mkv';

type BackendState = {
  authenticated?: boolean;
  outputDir?: string;
  currentJob: Record<string, unknown> | null;
  currentLog: string;
  submitStatus?: number;
  submitMessage?: string;
  submittedJob?: Record<string, unknown>;
  submittedLog?: string;
  submitDelay?: Promise<void>;
};

function installFetchMock(state: BackendState) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const pathname = new URL(url, 'http://localhost').pathname;
    const method = init?.method || 'GET';

    if (pathname === '/api/session' && method === 'GET') {
      if (state.authenticated) {
        return new Response(
          JSON.stringify({ authenticated: true, outputDir: state.outputDir || '/remux' }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response(JSON.stringify({ authenticated: false }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (pathname === '/api/login' && method === 'POST') {
      state.authenticated = true;
      return new Response(
        JSON.stringify({ authenticated: true, outputDir: state.outputDir || '/remux' }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      );
    }
    if (pathname === '/api/sources' && method === 'GET') {
      return new Response(JSON.stringify([source]), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (pathname === '/api/sources/resolve' && method === 'POST') {
      return new Response(
        JSON.stringify({
          draft: { ...draft, sourceId: source.id, playlistName: '00800.MPLS' },
          bdinfo: parsedBDInfo,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      );
    }
    if (pathname === '/api/jobs/current' && method === 'GET') {
      const logChunk = state.currentJob ? state.currentLog : '';
      return new Response(
        JSON.stringify({
          job: state.currentJob,
          logChunk,
          nextLogOffset: logChunk.length,
          logReset: true,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      );
    }
    if (pathname === '/api/jobs' && method === 'POST') {
      if (state.submitDelay) {
        await state.submitDelay;
      }
      if (state.submitStatus && state.submitStatus >= 400) {
        return new Response(state.submitMessage || '', { status: state.submitStatus });
      }
      if (state.submittedJob) {
        state.currentJob = state.submittedJob;
      }
      if (typeof state.submittedLog === 'string') {
        state.currentLog = state.submittedLog;
      }
      return new Response(JSON.stringify(state.currentJob), {
        status: 202,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (pathname === '/api/jobs/current/stop' && method === 'POST') {
      return new Response('', { status: 202 });
    }
    return new Response('', { status: 500 });
  });

  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function installUnauthorizedAfterSessionFetchMock() {
  let authenticated = true;
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const pathname = new URL(String(input), 'http://localhost').pathname;
    const method = init?.method || 'GET';

    if (pathname === '/api/session' && method === 'GET') {
      return new Response(JSON.stringify({ authenticated, outputDir: '/remux' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (pathname === '/api/login' && method === 'POST') {
      authenticated = true;
      return new Response(JSON.stringify({ authenticated: true, outputDir: '/remux' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }

    return new Response(JSON.stringify({ error: { code: 'unauthorized', message: 'unauthorized' } }), {
      status: 401,
      headers: { 'Content-Type': 'application/json' },
    });
  });

  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

async function goToBDInfoStep() {
  fireEvent.change(await screen.findByLabelText(/^密码$/i), { target: { value: 'secret' } });
  fireEvent.click(screen.getByRole('button', { name: /继续/i }));
  await screen.findByRole('heading', { name: /扫描片源/i });

  fireEvent.click(screen.getByRole('button', { name: /中文 \/ EN/i }));
  await screen.findByRole('heading', { name: /scan sources/i });

  fireEvent.click(screen.getByRole('button', { name: /scan sources/i }));
  await screen.findByLabelText(/select nightcrawler disc/i);
  fireEvent.click(screen.getByRole('button', { name: /continue/i }));

  await screen.findByRole('heading', { name: /^bdinfo$/i });
}

async function goToReviewStep() {
  await goToBDInfoStep();
  fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
    target: { value: 'PLAYLIST REPORT' },
  });
  fireEvent.click(screen.getByRole('button', { name: /continue/i }));

  await screen.findByRole('heading', { name: /track editor/i });
  fireEvent.click(screen.getByRole('button', { name: /continue/i }));
  await screen.findByRole('heading', { name: /review & remux/i });
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  window.localStorage.clear();
  document.documentElement.classList.remove('dark');
});

describe('App', () => {
  it('renders login outside the workflow header shell after session check', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);
    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(screen.queryByRole('navigation')).toBeNull();
  });

  it('shows ISO entries from the real scan flow via GET /api/sources', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return new Response(JSON.stringify({ authenticated: false }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/login' && method === 'POST') {
        return new Response(JSON.stringify({ authenticated: true, outputDir: '/remux' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/sources' && method === 'GET') {
        return new Response(
          JSON.stringify([
            {
              id: 'Nightcrawler.iso',
              name: 'Nightcrawler ISO',
              path: '/bd_input/Nightcrawler.iso',
              type: 'iso',
              size: 1,
              modifiedAt: '2026-03-29T12:00:00Z',
            },
          ]),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return new Response(
          JSON.stringify({ job: null, logChunk: '', nextLogOffset: 0, logReset: true }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(<App />);

    fireEvent.change(await screen.findByLabelText(/^密码$/i), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: /继续/i }));
    await screen.findByRole('heading', { name: /扫描片源/i });

    fireEvent.click(screen.getByRole('button', { name: /扫描片源/i }));

    expect((await screen.findAllByText('Nightcrawler ISO')).length).toBeGreaterThan(0);
    expect(screen.getByText('ISO')).toBeInTheDocument();
  });

  it('resolves bdinfo via POST /api/sources/resolve without calling /api/bdinfo/parse', async () => {
    const fetchMock = installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));

    await screen.findByRole('heading', { name: /track editor/i });

    const bdinfoParseCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).includes('/api/bdinfo/parse')
    );
    const resolveCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).endsWith('/api/sources/resolve')
    );
    expect(bdinfoParseCalls).toHaveLength(0);
    expect(resolveCalls).toHaveLength(1);
    const [, init] = resolveCalls[0] as [RequestInfo | URL, RequestInit | undefined];
    expect(JSON.parse(String(init?.body))).toEqual({
      sourceId: 'disc-1',
      rawText: 'PLAYLIST REPORT',
    });
  });

  it('updates live filename preview immediately on editor edits without HTTP calls', async () => {
    const fetchMock = installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));
    await screen.findByRole('heading', { name: /track editor/i });

    const callsBeforeEdit = fetchMock.mock.calls.length;
    fireEvent.change(screen.getByLabelText(/^title$/i), {
      target: { value: 'Edited Title' },
    });

    expect(screen.getByLabelText(/output filename/i)).toHaveValue(
      'Edited Title - 2160p.BluRay.Remux.DV.HDR.HEVC.UnknownAudio.mkv'
    );
    expect(fetchMock.mock.calls.length).toBe(callsBeforeEdit);
    expect(
      fetchMock.mock.calls.some(([input]) => String(input).includes('/api/drafts/preview-filename'))
    ).toBe(false);
  });

  it('appends and removes release group in output filename without HTTP calls', async () => {
    const fetchMock = installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));
    await screen.findByRole('heading', { name: /track editor/i });

    const callsBeforeEdit = fetchMock.mock.calls.length;
    const releaseGroupInput = screen.getByLabelText(/release group/i);

    fireEvent.change(releaseGroupInput, { target: { value: 'CHD' } });

    expect(screen.getByLabelText(/output filename/i)).toHaveValue(
      'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.UnknownAudio-CHD.mkv'
    );
    expect(fetchMock.mock.calls.length).toBe(callsBeforeEdit);

    fireEvent.change(releaseGroupInput, { target: { value: '' } });

    expect(screen.getByLabelText(/output filename/i)).toHaveValue(
      'Nightcrawler - 2160p.BluRay.Remux.DV.HDR.HEVC.UnknownAudio.mkv'
    );
    expect(fetchMock.mock.calls.length).toBe(callsBeforeEdit);
  });

  it('shows the backend JSON parse error on the bdinfo page', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return new Response(JSON.stringify({ authenticated: false }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/login' && method === 'POST') {
        return new Response(JSON.stringify({ authenticated: true, outputDir: '/remux' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/sources' && method === 'GET') {
        return new Response(JSON.stringify([source]), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return new Response(
          JSON.stringify({ job: null, logChunk: '', nextLogOffset: 0, logReset: true }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      if (pathname === '/api/sources/resolve' && method === 'POST') {
        return new Response(
          JSON.stringify({ error: { code: 'invalid_bdinfo', message: 'missing playlist name' } }),
          { status: 400, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'not bdinfo' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));

    expect(await screen.findByText('missing playlist name')).toBeInTheDocument();
  });

  it('shows the backend resolve error on the bdinfo page', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const pathname = new URL(String(input), 'http://localhost').pathname;
      const method = init?.method || 'GET';

      if (pathname === '/api/session' && method === 'GET') {
        return new Response(JSON.stringify({ authenticated: false }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/login' && method === 'POST') {
        return new Response(JSON.stringify({ authenticated: true, outputDir: '/remux' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/sources' && method === 'GET') {
        return new Response(JSON.stringify([source]), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (pathname === '/api/jobs/current' && method === 'GET') {
        return new Response(
          JSON.stringify({ job: null, logChunk: '', nextLogOffset: 0, logReset: true }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      if (pathname === '/api/sources/resolve' && method === 'POST') {
        return new Response(
          JSON.stringify({
            error: { code: 'playlist_not_found', message: 'playlist does not exist in selected source' },
          }),
          { status: 400, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));

    expect(await screen.findByText('playlist does not exist in selected source')).toBeInTheDocument();
  });

  it('defaults to Chinese and persists the selected locale', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /中文 \/ EN/i }));

    expect(await screen.findByRole('heading', { name: /Login/i })).toBeInTheDocument();
    expect(window.localStorage.getItem(localeStorageKey)).toBe('en');
  });

  it('restores the saved locale from localStorage on load', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /Login/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue/i })).toBeInTheDocument();
  });

  it('renders workflow navigation only after authentication', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    const view = render(<App />);

    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(screen.queryByRole('navigation')).toBeNull();

    fireEvent.change(screen.getByLabelText(/^密码$/i), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: /继续/i }));

    await screen.findByRole('heading', { name: /扫描片源/i });
    expect(screen.getByRole('navigation', { name: /工作流步骤/i })).toBeInTheDocument();

    view.unmount();
  });

  it('keeps the login session after a page refresh when /api/session reports authenticated', async () => {
    const state: BackendState = { currentJob: null, currentLog: '' };
    installFetchMock(state);
    const view = render(<App />);

    fireEvent.change(await screen.findByLabelText(/^密码$/i), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: /继续/i }));
    await screen.findByRole('heading', { name: /扫描片源/i });

    view.unmount();
    render(<App />);

    expect(await screen.findByRole('heading', { name: /扫描片源/i })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: /登录/i })).not.toBeInTheDocument();
  });

  it('clears stale workflow and shows login when /api/session reports expired session', async () => {
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: expectedDefaultFilename,
        outputFilename: expectedDefaultFilename,
        filenameEdited: false,
      })
    );
    const fetchMock = installFetchMock({ authenticated: false, currentJob: null, currentLog: '' });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(window.localStorage.getItem(workflowStorageKey)).toBeNull();
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/api/jobs/current'))).toBe(false);
  });

  it('restores review step after refresh with valid session without calling /api/jobs/current/log', async () => {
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
        filenamePreview: expectedDefaultFilename,
        outputFilename: expectedDefaultFilename,
        filenameEdited: false,
        currentJobId: 'job-123',
      })
    );
    const fetchMock = installFetchMock({
      authenticated: true,
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
      },
      currentLog: '[2026-03-29T12:00:00Z] remux started',
    });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /review & remux/i })).toBeInTheDocument();
    expect(await screen.findByText(/current task/i)).toBeInTheDocument();
    expect(await screen.findByText(/remux started/i)).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/api/jobs/current/log'))).toBe(false);
  });

  it('stays on the review step after a refresh when a remux is already running', async () => {
    installFetchMock({
      currentJob: null,
      currentLog: '[2026-03-29T12:00:00Z] remux started',
      submittedJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
      },
      submitStatus: 202,
    });
    const view = render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));
    await screen.findByText(/current task/i);

    view.unmount();
    render(<App />);

    expect(await screen.findByRole('heading', { name: /review & remux/i })).toBeInTheDocument();
    expect(await screen.findByText(/current task/i)).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: /scan sources/i })).not.toBeInTheDocument();
  });

  it('shows submit failure message on review when start remux request fails', async () => {
    installFetchMock({ currentJob: null, currentLog: '', submitStatus: 409 });
    render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    expect(await screen.findByText(/request failed with status 409/i)).toBeInTheDocument();
  });

  it('logs out and clears local state when a protected request returns 401', async () => {
    window.localStorage.setItem(
      workflowStorageKey,
      JSON.stringify({
        step: 'review',
        sources: [source],
        selectedSourceId: source.id,
        bdinfoText: 'PLAYLIST REPORT',
        parsedBDInfo,
        draft,
        filenamePreview: expectedDefaultFilename,
        outputFilename: expectedDefaultFilename,
        filenameEdited: false,
      })
    );
    installUnauthorizedAfterSessionFetchMock();
    render(<App />);

    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(window.localStorage.getItem(workflowStorageKey)).toBeNull();
  });

  it('clears the old log immediately when starting a new remux', async () => {
    let releaseSubmit!: () => void;
    const submitDelay = new Promise<void>((resolve) => {
      releaseSubmit = resolve;
    });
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
        filenamePreview: expectedDefaultFilename,
        outputFilename: expectedDefaultFilename,
        filenameEdited: false,
        currentJobId: 'job-old',
      })
    );

    installFetchMock({
      authenticated: true,
      currentJob: {
        id: 'job-old',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:00:01Z] old log line',
      submittedJob: {
        id: 'job-new',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-30T12:00:00Z',
        status: 'running',
      },
      submittedLog: '',
      submitDelay,
    });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /review & remux/i })).toBeInTheDocument();
    expect(await screen.findByText(/old log line/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    await waitFor(() => {
      expect(screen.queryByText(/old log line/i)).not.toBeInTheDocument();
      expect(screen.queryByText(/current task/i)).not.toBeInTheDocument();
    });

    await act(async () => {
      releaseSubmit();
      await Promise.resolve();
    });
    expect(await screen.findByText(/current task/i)).toBeInTheDocument();
  });

  it('does not show a previous completed remux in a restored second workflow', async () => {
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
        filenamePreview: 'Nightcrawler Second - 2160p.mkv',
        outputFilename: 'Nightcrawler Second - 2160p.mkv',
        filenameEdited: true,
      })
    );
    const fetchMock = installFetchMock({
      authenticated: true,
      currentJob: {
        id: 'job-old',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler First - 2160p.mkv',
        outputPath: '/remux/Nightcrawler First - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
        progressPercent: 100,
      },
      currentLog: '[2026-03-29T12:00:01Z] old log line',
    });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /track editor/i })).toBeInTheDocument();
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.filter(([input]) =>
          new URL(String(input), 'http://localhost').pathname === '/api/jobs/current'
        )
      ).toHaveLength(1);
    });
    expect(
      fetchMock.mock.calls.filter(([input]) => String(input).includes('/api/jobs/current/log'))
    ).toHaveLength(0);

    fireEvent.click(screen.getByRole('button', { name: /continue/i }));
    expect(await screen.findByRole('heading', { name: /review & remux/i })).toBeInTheDocument();
    expect(screen.queryByText(/current task/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/old log line/i)).not.toBeInTheDocument();
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  });

  it('hydrates current job log immediately after submit for terminal tasks', async () => {
    const terminalJob = {
      id: 'job-999',
      sourceName: 'Nightcrawler Disc',
      outputName: expectedDefaultFilename,
      outputPath: `/remux/${expectedDefaultFilename}`,
      playlistName: '00800.MPLS',
      createdAt: '2026-03-29T12:00:00Z',
      status: 'succeeded',
    };
    installFetchMock({
      currentJob: null,
      currentLog: '[2026-03-29T12:00:01Z] remux completed',
      submittedJob: terminalJob,
      submitStatus: 202,
      submitMessage: '',
    });
    render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    await screen.findByText(/current task/i);
    expect((await screen.findAllByText(/succeeded/i)).length).toBeGreaterThan(0);
    expect(await screen.findByText(/remux completed/i)).toBeInTheDocument();
    expect(screen.queryByText(/waiting for log output/i)).not.toBeInTheDocument();
  });

  it('hydrates terminal tasks with command preview and 100 percent progress', async () => {
    const terminalJob = {
      id: 'job-999',
      sourceName: 'Nightcrawler Disc',
      outputName: expectedDefaultFilename,
      outputPath: `/remux/${expectedDefaultFilename}`,
      playlistName: '00003.MPLS',
      createdAt: '2026-03-30T00:00:00Z',
      status: 'succeeded',
      progressPercent: 100,
      commandPreview: 'makemkvcon guiserver A0001+std\n  --output\n  /remux/Nightcrawler - 2160p.mkv',
    };
    installFetchMock({
      currentJob: null,
      currentLog: '[2026-03-30T00:00:01Z] Progress: 100%\n[2026-03-30T00:00:02Z] completed',
      submittedJob: terminalJob,
      submitStatus: 202,
      submitMessage: '',
    });
    render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    await screen.findByText(/current task/i);
    expect(await screen.findByText('100%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '100');
    expect(screen.getByText(/makemkvcon guiserver/i)).toBeInTheDocument();
    expect(screen.getByText(/--output/i)).toBeInTheDocument();
  });

  it('blocks BDInfo submission with conflict message when a remux task is already running', async () => {
    const fetchMock = installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
      },
      currentLog: '[2026-03-29T12:00:00Z] remux started',
    });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));

    expect(await screen.findByText(/a remux is already running/i)).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /^bdinfo$/i })).toBeInTheDocument();
    expect(
      fetchMock.mock.calls.some(([input]) => new URL(String(input), 'http://localhost').pathname === '/api/sources/resolve')
    ).toBe(false);
  });

  it('disables start remux while a current task is already running', async () => {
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
        filenamePreview: expectedDefaultFilename,
        outputFilename: expectedDefaultFilename,
        filenameEdited: false,
        currentJobId: 'job-123',
      })
    );
    installFetchMock({
      authenticated: true,
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
      },
      currentLog: '[2026-03-29T12:00:00Z] remux started',
    });
    render(<App />);

    await screen.findByRole('heading', { name: /review & remux/i });
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /start remux/i })).toBeDisabled();
      expect(screen.getByRole('button', { name: /start next remux/i })).toBeDisabled();
    });
  });

  it('hydrates running current task snapshot with command preview and progress', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    installFetchMock({
      authenticated: true,
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
        progressPercent: 7,
        commandPreview: 'makemkvcon guiserver A0001+std\n  --output\n  /remux/Nightcrawler - 2160p.mkv',
      },
      currentLog: '[2026-03-29T12:00:00Z] remux started',
    });
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: /view active job/i }));

    await screen.findByText(/current task/i);
    expect(await screen.findByText('7%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '7');
    expect(screen.getByText(/makemkvcon guiserver/i)).toBeInTheDocument();
    expect(screen.getByText(/--output/i)).toBeInTheDocument();
  });

  it('can jump back to scan for the next remux and clears prior workflow state', async () => {
    installFetchMock({
      currentJob: {
        id: 'job-999',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:30:00Z] remux completed',
    });
    render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start next remux/i }));

    await screen.findByRole('heading', { name: /scan sources/i });
    const sourceRadio = await screen.findByLabelText(/select nightcrawler disc/i);
    expect(screen.queryByRole('heading', { name: /review & remux/i })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue/i })).toBeDisabled();
    expect(sourceRadio).not.toBeChecked();
  });

  it('can jump back to scan from the bdinfo topbar action and clears prior workflow state', async () => {
    installFetchMock({
      currentJob: {
        id: 'job-999',
        sourceName: 'Nightcrawler Disc',
        outputName: expectedDefaultFilename,
        outputPath: `/remux/${expectedDefaultFilename}`,
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:30:00Z] remux completed',
    });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });

    fireEvent.click(screen.getByRole('button', { name: /back to scan/i }));

    await screen.findByRole('heading', { name: /scan sources/i });
    const sourceRadio = await screen.findByLabelText(/select nightcrawler disc/i);
    expect(screen.queryByRole('heading', { name: /^bdinfo$/i })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue/i })).toBeDisabled();
    expect(sourceRadio).not.toBeChecked();
  });

  it('renders the slim session context strip on the review step', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    await goToReviewStep();

    const contextStrip = screen.getByRole('region', { name: /current session/i });
    expect(contextStrip).toHaveTextContent('Nightcrawler Disc');
    expect(contextStrip).toHaveTextContent('00800.MPLS');
    expect(contextStrip).toHaveTextContent(expectedDefaultFilename);
  });

  it('allows jumping to an active background job from the topbar when starting on scan without a local draft', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    installFetchMock({
      authenticated: true,
      currentJob: {
        id: 'job-bg-1',
        sourceName: 'Background Disc',
        outputName: 'Background.mkv',
        outputPath: '/remux/Background.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
        progressPercent: 55,
      },
      currentLog: '[2026-03-29T12:00:01Z] Progress: 55%',
    });

    render(<App />);

    const viewJobBtn = await screen.findByRole('button', { name: /view active job/i });
    fireEvent.click(viewJobBtn);

    expect(await screen.findByText(/monitoring active background remux task/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /emergency stop/i })).toBeEnabled();
    expect(screen.getByText('55%')).toBeInTheDocument();
  });

  it('toggles light/dark theme on the login page and persists preference', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(document.documentElement.classList.contains('dark')).toBe(false);

    fireEvent.click(screen.getByRole('button', { name: /切换到深色主题/i }));
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(window.localStorage.getItem(themeStorageKey)).toBe('dark');

    fireEvent.click(screen.getByRole('button', { name: /切换到浅色主题/i }));
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(window.localStorage.getItem(themeStorageKey)).toBe('light');
  });

  it('restores saved dark theme from localStorage and toggles back to light inside Layout', async () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    window.localStorage.setItem(themeStorageKey, 'dark');
    installFetchMock({ authenticated: true, currentJob: null, currentLog: '' });

    render(<App />);

    expect(await screen.findByRole('heading', { name: /scan sources/i })).toBeInTheDocument();
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    const toggleToLight = screen.getByRole('button', { name: /switch to light theme/i });
    fireEvent.click(toggleToLight);

    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(window.localStorage.getItem(themeStorageKey)).toBe('light');
    expect(screen.getByRole('button', { name: /switch to dark theme/i })).toBeInTheDocument();
  });
});
