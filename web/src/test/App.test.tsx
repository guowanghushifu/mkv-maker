import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import { localeStorageKey, tokenStorageKey } from '../i18n';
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
  makemkv: {
    playlistName: '00800.MPLS',
    titleId: 0,
    audio: [{ id: 'A1', sourceIndex: 0, name: 'English', language: 'eng', selected: true, default: true }],
    subtitles: [{ id: 'S1', sourceIndex: 0, name: 'English', language: 'eng', selected: true, default: true }],
  },
};

type BackendState = {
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
    const method = init?.method || 'GET';

    if (url.endsWith('/api/login') && method === 'POST') {
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (url.endsWith('/api/sources/scan') && method === 'POST') {
      return new Response(JSON.stringify([source]), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (url.endsWith('/api/sources/disc-1/resolve') && method === 'POST') {
      return new Response(
        JSON.stringify({ ...draft, playlistName: '00800.MPLS', bdinfo: parsedBDInfo }),
        {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }
      );
    }
    if (url.endsWith('/api/drafts/preview-filename') && method === 'POST') {
      return new Response(JSON.stringify({ filename: 'Nightcrawler - 2160p.mkv' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (url.endsWith('/api/jobs/current') && method === 'GET') {
      if (!state.currentJob) {
        return new Response('', { status: 404 });
      }
      return new Response(JSON.stringify(state.currentJob), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (url.endsWith('/api/jobs/current/log') && method === 'GET') {
      if (!state.currentJob) {
        return new Response('', { status: 404 });
      }
      return new Response(state.currentLog, { status: 200 });
    }
    if (url.endsWith('/api/jobs') && method === 'POST') {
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
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    return new Response('', { status: 500 });
  });

  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function installUnauthorizedFetchMock() {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method || 'GET';

    if (url.endsWith('/api/login') && method === 'POST') {
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }

    return new Response('', { status: 401 });
  });

  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

async function goToReviewStep() {
  fireEvent.change(screen.getByLabelText(/密码/i), { target: { value: 'secret' } });
  fireEvent.click(screen.getByRole('button', { name: /继续/i }));
  await screen.findByRole('heading', { name: /扫描片源/i });

  fireEvent.click(screen.getByRole('button', { name: /中文 \/ EN/i }));
  await screen.findByRole('heading', { name: /scan sources/i });

  fireEvent.click(screen.getByRole('button', { name: /scan sources/i }));
  await screen.findByLabelText(/select nightcrawler disc/i);
  fireEvent.click(screen.getByRole('button', { name: /continue to bdinfo/i }));

  await screen.findByRole('heading', { name: /required bdinfo/i });
  fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text here/i), {
    target: { value: 'PLAYLIST REPORT' },
  });
  fireEvent.click(screen.getByRole('button', { name: /parse bdinfo and continue/i }));

  await screen.findByRole('heading', { name: /track editor/i });
  fireEvent.click(screen.getByRole('button', { name: /continue to review/i }));
  await screen.findByRole('heading', { name: /^review$/i, level: 2 });
}

async function goToBDInfoStep() {
  fireEvent.change(screen.getByLabelText(/密码/i), { target: { value: 'secret' } });
  fireEvent.click(screen.getByRole('button', { name: /继续/i }));
  await screen.findByRole('heading', { name: /扫描片源/i });

  fireEvent.click(screen.getByRole('button', { name: /中文 \/ EN/i }));
  await screen.findByRole('heading', { name: /scan sources/i });

  fireEvent.click(screen.getByRole('button', { name: /scan sources/i }));
  await screen.findByLabelText(/select nightcrawler disc/i);
  fireEvent.click(screen.getByRole('button', { name: /continue to bdinfo/i }));

  await screen.findByRole('heading', { name: /required bdinfo/i });
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  window.localStorage.clear();
});

describe('App', () => {
  it('renders the application shell title', () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);
    expect(screen.getByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(document.querySelector('.admin-shell')).toBeNull();
  });

  it('shows ISO entries from the real scan flow', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method || 'GET';

      if (url.endsWith('/api/login') && method === 'POST') {
        return new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.endsWith('/api/sources/scan') && method === 'POST') {
        return new Response(
          JSON.stringify([
            {
              id: 'iso-1',
              name: 'Nightcrawler ISO',
              path: '/bd_input/Nightcrawler.iso',
              type: 'iso',
              size: 1,
              modifiedAt: '2026-03-29T12:00:00Z',
            },
          ]),
          {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }
        );
      }
      if (url.endsWith('/api/jobs/current') && method === 'GET') return new Response('', { status: 404 });
      if (url.endsWith('/api/jobs/current/log') && method === 'GET') return new Response('', { status: 404 });
      return new Response(JSON.stringify([]), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(<App />);

    fireEvent.change(screen.getByLabelText(/密码/i), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: /继续/i }));
    await screen.findByRole('heading', { name: /扫描片源/i });

    fireEvent.click(screen.getByRole('button', { name: /扫描片源/i }));

    expect((await screen.findAllByText('Nightcrawler ISO')).length).toBeGreaterThan(0);
    expect(document.querySelector('.source-card-badge')?.textContent).toBe('ISO 文件');
  });

  it('resolves bdinfo in a single resolve request without calling /api/bdinfo/parse', async () => {
    const fetchMock = installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text here/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /parse bdinfo and continue/i }));

    await screen.findByRole('heading', { name: /track editor/i });

    const bdinfoParseCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).includes('/api/bdinfo/parse')
    );
    const resolveCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).endsWith('/api/sources/disc-1/resolve')
    );
    expect(bdinfoParseCalls).toHaveLength(0);
    expect(resolveCalls).toHaveLength(1);
    const [, init] = resolveCalls[0] as [RequestInfo | URL, RequestInit | undefined];
    expect(JSON.parse(String(init?.body))).toEqual({
      sourceId: 'disc-1',
      rawText: 'PLAYLIST REPORT',
    });
  });

  it('shows the backend parse error on the bdinfo page', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method || 'GET';

      if (url.endsWith('/api/login') && method === 'POST') {
        return new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.endsWith('/api/sources/scan') && method === 'POST') {
        return new Response(JSON.stringify([source]), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.endsWith('/api/jobs/current') && method === 'GET') return new Response('', { status: 404 });
      if (url.endsWith('/api/jobs/current/log') && method === 'GET') return new Response('', { status: 404 });
      if (url.endsWith('/api/sources/disc-1/resolve') && method === 'POST') {
        return new Response('missing playlist name\n', {
          status: 400,
          headers: { 'Content-Type': 'text/plain; charset=utf-8' },
        });
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text here/i), {
      target: { value: 'not bdinfo' },
    });
    fireEvent.click(screen.getByRole('button', { name: /parse bdinfo and continue/i }));

    expect(await screen.findByText('missing playlist name')).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/api/bdinfo/parse'))).toBe(false);
  });

  it('shows the backend resolve error on the bdinfo page', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method || 'GET';

      if (url.endsWith('/api/login') && method === 'POST') {
        return new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.endsWith('/api/sources/scan') && method === 'POST') {
        return new Response(JSON.stringify([source]), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.endsWith('/api/jobs/current') && method === 'GET') return new Response('', { status: 404 });
      if (url.endsWith('/api/jobs/current/log') && method === 'GET') return new Response('', { status: 404 });
      if (url.endsWith('/api/sources/disc-1/resolve') && method === 'POST') {
        return new Response('playlist does not exist in selected source\n', {
          status: 400,
          headers: { 'Content-Type': 'text/plain; charset=utf-8' },
        });
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text here/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    fireEvent.click(screen.getByRole('button', { name: /parse bdinfo and continue/i }));

    expect(await screen.findByText('playlist does not exist in selected source')).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/api/bdinfo/parse'))).toBe(false);
  });

  it('defaults to Chinese and persists the selected locale', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    expect(screen.getByRole('heading', { name: /登录/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /中文 \/ EN/i }));

    expect(await screen.findByRole('heading', { name: /Login/i })).toBeInTheDocument();
    expect(window.localStorage.getItem(localeStorageKey)).toBe('en');
  });

  it('restores the saved locale from localStorage on load', () => {
    window.localStorage.setItem(localeStorageKey, 'en');
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    expect(screen.getByRole('heading', { name: /Login/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue/i })).toBeInTheDocument();
  });

  it('keeps login outside the admin shell and renders the shell only after authentication', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    const view = render(<App />);

    expect(screen.getByRole('heading', { name: /登录/i }).closest('.login-screen')).not.toBeNull();
    expect(screen.getByRole('button', { name: /中文 \/ EN/i })).toBeInTheDocument();
    expect(document.querySelector('.admin-shell')).toBeNull();

    fireEvent.change(screen.getByLabelText(/密码/i), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: /继续/i }));

    await screen.findByRole('heading', { name: /扫描片源/i });
    expect(document.querySelector('.admin-shell')).not.toBeNull();
    expect(screen.getByRole('navigation', { name: /工作流分区/i })).toBeInTheDocument();

    view.unmount();
  });

  it('keeps the login session after a page refresh', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    const view = render(<App />);

    fireEvent.change(screen.getByLabelText(/密码/i), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: /继续/i }));
    await screen.findByRole('heading', { name: /扫描片源/i });
    expect(window.localStorage.getItem(tokenStorageKey)).toBe('session');

    view.unmount();
    render(<App />);

    expect(await screen.findByRole('heading', { name: /扫描片源/i })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: /登录/i })).not.toBeInTheDocument();
  });

  it('stays on the review step after a refresh when a remux is already running', async () => {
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
    const view = render(<App />);

    await goToReviewStep();
    await screen.findByText(/current remux/i);

    view.unmount();
    render(<App />);

    expect(await screen.findByRole('heading', { name: /^review$/i, level: 2 })).toBeInTheDocument();
    expect(await screen.findByText(/current remux/i)).toBeInTheDocument();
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
    window.localStorage.setItem(tokenStorageKey, 'session');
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
    installUnauthorizedFetchMock();
    render(<App />);

    expect(await screen.findByRole('heading', { name: /登录/i })).toBeInTheDocument();
    expect(window.localStorage.getItem(tokenStorageKey)).toBeNull();
    expect(window.localStorage.getItem(workflowStorageKey)).toBeNull();
  });

  it('clears the old log immediately when starting a new remux', async () => {
    let releaseSubmit!: () => void;
    const submitDelay = new Promise<void>((resolve) => {
      releaseSubmit = resolve;
    });
    window.localStorage.setItem(tokenStorageKey, 'session');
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
      }),
    );

    installFetchMock({
      currentJob: {
        id: 'job-old',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:00:01Z] old log line',
      submittedJob: {
        id: 'job-new',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-30T12:00:00Z',
        status: 'running',
      },
      submittedLog: '',
      submitDelay,
    });
    render(<App />);

    expect(await screen.findByRole('heading', { name: /^review$/i, level: 2 })).toBeInTheDocument();
    expect(await screen.findByText(/old log line/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    await waitFor(() => {
      expect(screen.queryByText(/old log line/i)).not.toBeInTheDocument();
      expect(screen.queryByText(/current remux/i)).not.toBeInTheDocument();
    });

    releaseSubmit();
  });

  it('does not show a previous completed remux in a restored second workflow', async () => {
    window.localStorage.setItem(tokenStorageKey, 'session');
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
      }),
    );
    const fetchMock = installFetchMock({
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
          String(input).endsWith('/api/jobs/current/log'),
        ),
      ).toHaveLength(2);
    });
    await act(async () => {
      await Promise.resolve();
    });

    fireEvent.click(screen.getByRole('button', { name: /continue to review/i }));
    expect(await screen.findByRole('heading', { name: /^review$/i, level: 2 })).toBeInTheDocument();
    expect(screen.queryByText(/current remux/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/old log line/i)).not.toBeInTheDocument();
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  });

  it('hydrates current job log immediately after submit for terminal tasks', async () => {
    const terminalJob = {
      id: 'job-999',
      sourceName: 'Nightcrawler Disc',
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00800.MPLS',
      createdAt: '2026-03-29T12:00:00Z',
      status: 'succeeded',
    };
    installFetchMock({
      currentJob: null,
      currentLog: '[2026-03-29T12:00:01Z] remux completed',
      submittedJob: terminalJob,
      submitStatus: 200,
      submitMessage: '',
    });
    render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    await screen.findByText(/current remux/i);
    expect((await screen.findAllByText(/succeeded/i)).length).toBeGreaterThan(0);
    expect(await screen.findByText(/remux completed/i)).toBeInTheDocument();
    expect(screen.queryByText(/waiting for log output/i)).not.toBeInTheDocument();
  });

  it('hydrates terminal tasks with command preview and 100 percent progress', async () => {
    const terminalJob = {
      id: 'job-999',
      sourceName: 'Nightcrawler Disc',
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00003.MPLS',
      createdAt: '2026-03-30T00:00:00Z',
      status: 'succeeded',
      progressPercent: 100,
      commandPreview: 'mkvmerge\n  --output\n  /remux/Nightcrawler - 2160p.mkv',
    };
    installFetchMock({
      currentJob: null,
      currentLog: '[2026-03-30T00:00:01Z] Progress: 100%\n[2026-03-30T00:00:02Z] completed',
      submittedJob: terminalJob,
      submitStatus: 200,
      submitMessage: '',
    });
    render(<App />);

    await goToReviewStep();
    fireEvent.click(screen.getByRole('button', { name: /start remux/i }));

    await screen.findByText(/current remux/i);
    expect(await screen.findByText('100%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '100');
    expect(screen.getByText(/mkvmerge/i)).toBeInTheDocument();
    expect(screen.getByText(/--output/i)).toBeInTheDocument();
  });

  it('disables start remux while a current task is already running', async () => {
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
    render(<App />);

    await goToReviewStep();
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /start remux/i })).toBeDisabled();
      expect(screen.getByRole('button', { name: /start next remux/i })).toBeDisabled();
    });
  });

  it('hydrates running current task snapshot with command preview and progress', async () => {
    installFetchMock({
      currentJob: {
        id: 'job-123',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'running',
        progressPercent: 7,
        commandPreview: 'mkvmerge\n  --output\n  /remux/Nightcrawler - 2160p.mkv',
      },
      currentLog: '[2026-03-29T12:00:00Z] remux started',
    });
    render(<App />);

    await goToReviewStep();

    await screen.findByText(/current remux/i);
    expect(await screen.findByText('7%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '7');
    expect(screen.getByText(/mkvmerge/i)).toBeInTheDocument();
    expect(screen.getByText(/--output/i)).toBeInTheDocument();
  });

  it('can jump back to scan for the next remux and clears prior workflow state', async () => {
    installFetchMock({
      currentJob: {
        id: 'job-999',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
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
    expect(screen.queryByRole('heading', { name: /^review$/i })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue to bdinfo/i })).toBeDisabled();
    expect(sourceRadio).not.toBeChecked();
  });

  it('can jump back to scan from the bdinfo topbar action and clears prior workflow state', async () => {
    installFetchMock({
      currentJob: {
        id: 'job-999',
        sourceName: 'Nightcrawler Disc',
        outputName: 'Nightcrawler - 2160p.mkv',
        outputPath: '/remux/Nightcrawler - 2160p.mkv',
        playlistName: '00800.MPLS',
        createdAt: '2026-03-29T12:00:00Z',
        status: 'succeeded',
      },
      currentLog: '[2026-03-29T12:30:00Z] remux completed',
    });
    render(<App />);

    await goToBDInfoStep();
    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text here/i), {
      target: { value: 'PLAYLIST REPORT' },
    });

    fireEvent.click(screen.getByRole('button', { name: /back to scan/i }));

    await screen.findByRole('heading', { name: /scan sources/i });
    const sourceRadio = await screen.findByLabelText(/select nightcrawler disc/i);
    expect(screen.queryByRole('heading', { name: /required bdinfo/i })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue to bdinfo/i })).toBeDisabled();
    expect(sourceRadio).not.toBeChecked();
  });

  it('renders the streamlined workflow summary row on the review step', async () => {
    installFetchMock({ currentJob: null, currentLog: '' });
    render(<App />);

    await goToReviewStep();

    expect(document.querySelector('.shell-nav')).not.toBeNull();
    expect(document.querySelector('.workflow-page-aside')).toBeNull();
    expect(document.querySelector('.workflow-summary-row[aria-label="Current Session"]')).not.toBeNull();
    expect(document.querySelectorAll('.context-card')).toHaveLength(0);
    const summaryLabels = Array.from(document.querySelectorAll('.workflow-summary-row .summary-label')).map((node) =>
      node.textContent?.trim()
    );
    expect(summaryLabels).toEqual(['Selected Source', 'Playlist', 'Output', 'Task State']);
    expect(document.querySelectorAll('.workflow-summary-card.summary-card-wide')).toHaveLength(2);
    expect(document.querySelectorAll('.workflow-summary-card.summary-card-compact')).toHaveLength(2);
    const summaryValues = Array.from(document.querySelectorAll('.workflow-summary-row .summary-value'));
    expect(summaryValues).toHaveLength(4);
    expect(document.querySelectorAll('.workflow-summary-row .summary-value.summary-value-clamp')).toHaveLength(2);
    expect(summaryValues.some((node) => node.getAttribute('title') === 'Nightcrawler Disc')).toBe(true);
    expect(summaryValues.some((node) => node.getAttribute('title') === '00800.MPLS')).toBe(true);
    expect(summaryValues.some((node) => node.getAttribute('title') === 'Nightcrawler - 2160p.mkv')).toBe(true);
  });
});
