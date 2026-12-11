import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, UnauthorizedError, createApiClient } from '../api/client';

describe('createApiClient', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('logs in and returns SessionInfo with credentials same-origin', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toBe('/api/login');
      expect(init?.method).toBe('POST');
      expect(init?.credentials).toBe('same-origin');
      expect(new Headers(init?.headers).get('Content-Type')).toBe('application/json');
      expect(JSON.parse(String(init?.body))).toEqual({ password: 'secret' });
      return new Response(JSON.stringify({ authenticated: true, outputDir: '/remux' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    await expect(client.login('secret')).resolves.toEqual({
      authenticated: true,
      outputDir: '/remux',
    });
  });

  it('fetches session status without sending Content-Type on GET', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toBe('/api/session');
      expect(init?.method).toBe('GET');
      expect(init?.credentials).toBe('same-origin');
      expect(new Headers(init?.headers).has('Content-Type')).toBe(false);
      return new Response(JSON.stringify({ authenticated: false }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    await expect(client.getSession()).resolves.toEqual({ authenticated: false });
  });

  it('lists sources via GET without Authorization or Content-Type headers', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toBe('/api/sources');
      expect(init?.method).toBe('GET');
      const headers = new Headers(init?.headers);
      expect(headers.has('Authorization')).toBe(false);
      expect(headers.has('Content-Type')).toBe(false);
      return new Response(JSON.stringify([]), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    await expect(client.listSources()).resolves.toEqual([]);
  });

  it('resolves source via POST /api/sources/resolve including special characters in sourceId', async () => {
    const parsedBdinfo = {
      playlistName: '00800.MPLS',
      discTitle: 'Nightcrawler',
      audioLabels: ['English Atmos'],
      subtitleLabels: ['English PGS'],
      rawText: 'PLAYLIST REPORT',
    };
    const draft = {
      sourceId: '2024/Disc #1? 100%',
      playlistName: '00800.MPLS',
      outputDir: '/remux',
      title: 'Nightcrawler',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [
        {
          id: 'A1',
          sourceIndex: 7,
          name: 'English Atmos',
          language: 'eng',
          codecLabel: 'TrueHD.7.1',
          selected: true,
          default: true,
        },
      ],
      subtitles: [
        {
          id: 'S1',
          sourceIndex: 12,
          name: 'English PGS',
          language: 'eng',
          selected: true,
          default: false,
          forced: true,
        },
      ],
    };

    const fetchMock = vi.fn(async () => {
      return new Response(JSON.stringify({ draft, bdinfo: parsedBdinfo }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    const resolved = await client.resolveSource('2024/Disc #1? 100%', 'PLAYLIST REPORT');

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [requestUrl, requestInit] = fetchMock.mock.calls[0] as unknown as [RequestInfo | URL, RequestInit | undefined];
    expect(String(requestUrl)).toBe('/api/sources/resolve');
    expect(requestInit?.method).toBe('POST');
    expect(JSON.parse(String(requestInit?.body))).toEqual({
      sourceId: '2024/Disc #1? 100%',
      rawText: 'PLAYLIST REPORT',
    });
    expect(resolved.draft).toEqual(draft);
    expect(resolved.bdinfo).toEqual(parsedBdinfo);
  });

  it('submits slim CreateJobRequest payload to POST /api/jobs', async () => {
    const job = {
      id: 'job-1',
      sourceName: 'Nightcrawler',
      outputName: 'Nightcrawler - 2160p.BluRay.Remux.HEVC.UnknownAudio.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.BluRay.Remux.HEVC.UnknownAudio.mkv',
      playlistName: '00800.MPLS',
      createdAt: '2026-04-01T00:00:00Z',
      status: 'running',
    };
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toBe('/api/jobs');
      expect(init?.method).toBe('POST');
      expect(JSON.parse(String(init?.body))).toEqual({
        sourceId: 'movies/Nightcrawler.iso',
        playlistName: '00800.MPLS',
        outputFilename: 'Nightcrawler.mkv',
        title: 'Nightcrawler',
        video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p' },
        audio: [],
        subtitles: [],
      });
      return new Response(JSON.stringify(job), {
        status: 202,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    await expect(
      client.submitJob({
        sourceId: 'movies/Nightcrawler.iso',
        playlistName: '00800.MPLS',
        outputFilename: 'Nightcrawler.mkv',
        title: 'Nightcrawler',
        video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p' },
        audio: [],
        subtitles: [],
      })
    ).resolves.toEqual(job);
  });

  it('fetches currentJob snapshot when idle and with incremental log query params', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === '/api/jobs/current') {
        return new Response(
          JSON.stringify({ job: null, logChunk: '', nextLogOffset: 0, logReset: true }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      if (url === '/api/jobs/current?logJobId=job-1&logOffset=42') {
        return new Response(
          JSON.stringify({
            job: {
              id: 'job-1',
              sourceName: 'Nightcrawler Disc',
              outputName: 'Nightcrawler - 2160p.mkv',
              outputPath: '/remux/Nightcrawler - 2160p.mkv',
              playlistName: '00003.MPLS',
              createdAt: '2026-03-30T00:00:00Z',
              status: 'running',
              progressPercent: 37,
              commandPreview: 'makemkvcon guiserver A0001+std',
            },
            logChunk: 'line 2\n',
            nextLogOffset: 49,
            logReset: false,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response('', { status: 500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    await expect(client.currentJob()).resolves.toEqual({
      job: null,
      logChunk: '',
      nextLogOffset: 0,
      logReset: true,
    });
    await expect(client.currentJob({ logJobId: 'job-1', logOffset: 42 })).resolves.toMatchObject({
      job: {
        id: 'job-1',
        progressPercent: 37,
        commandPreview: 'makemkvcon guiserver A0001+std',
      },
      logChunk: 'line 2\n',
      nextLogOffset: 49,
      logReset: false,
    });
  });

  it('posts to stop the current job without Content-Type header', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toBe('/api/jobs/current/stop');
      expect(init?.method).toBe('POST');
      expect(new Headers(init?.headers).has('Content-Type')).toBe(false);
      return new Response('', { status: 202 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const client = createApiClient('/api');
    await expect(client.stopCurrentJob()).resolves.toBeUndefined();
  });

  it('extracts unified JSON errors, falls back to plain-text, and throws UnauthorizedError on 401', async () => {
    const client = createApiClient('/api');

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(JSON.stringify({ error: { code: 'invalid_bdinfo', message: 'missing playlist name' } }), {
          status: 400,
          headers: { 'Content-Type': 'application/json' },
        })
      )
    );
    await expect(client.resolveSource('disc-1', 'bad')).rejects.toThrow('missing playlist name');

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            error: {
              code: 'output_file_exists',
              message: 'output file already exists',
              path: '/remux/Disc.mkv',
            },
          }),
          {
            status: 409,
            headers: { 'Content-Type': 'application/json' },
          }
        )
      )
    );
    await expect(
      client.submitJob({
        sourceId: 'disc-1',
        playlistName: '00800.MPLS',
        outputFilename: 'Disc.mkv',
        title: 'Disc',
        video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p' },
        audio: [],
        subtitles: [],
      })
    ).rejects.toMatchObject({
      name: 'ApiError',
      status: 409,
      code: 'output_file_exists',
      path: '/remux/Disc.mkv',
    } satisfies Partial<ApiError>);

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response('plain text failure\n', {
          status: 400,
          headers: { 'Content-Type': 'text/plain; charset=utf-8' },
        })
      )
    );
    await expect(client.resolveSource('disc-1', 'bad')).rejects.toThrow('plain text failure');

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(JSON.stringify({ error: { code: 'unauthorized', message: 'unauthorized' } }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        })
      )
    );
    await expect(client.listSources()).rejects.toBeInstanceOf(UnauthorizedError);
  });
});
