import type {
  CreateJobRequest,
  CurrentJobSnapshot,
  Draft,
  Job,
  ParsedBDInfo,
  SessionInfo,
  SourceEntry,
} from './types';

export class UnauthorizedError extends Error {
  constructor() {
    super('Unauthorized');
    this.name = 'UnauthorizedError';
  }
}

type APIErrorBody = {
  message?: string;
  error?: {
    code?: string;
    message?: string;
    path?: string;
  } | string;
};

function messageFromErrorBody(body: unknown): string | null {
  if (!body || typeof body !== 'object') {
    return null;
  }

  const candidate = body as APIErrorBody;
  if (typeof candidate.message === 'string' && candidate.message.trim()) {
    return candidate.message.trim();
  }
  if (typeof candidate.error === 'string' && candidate.error.trim()) {
    return candidate.error.trim();
  }
  if (
    candidate.error &&
    typeof candidate.error === 'object' &&
    typeof candidate.error.message === 'string' &&
    candidate.error.message.trim()
  ) {
    return candidate.error.message.trim();
  }
  return null;
}

async function readErrorMessage(response: Response): Promise<string> {
  const raw = (await response.text()).trim();
  if (!raw) {
    return `Request failed with status ${response.status}`;
  }

  try {
    const parsed = JSON.parse(raw) as unknown;
    const message = messageFromErrorBody(parsed);
    if (message) {
      return message;
    }
  } catch {
    // Fall through to the plain-text response body.
  }

  return raw;
}

async function request<T>(url: string, options?: RequestInit): Promise<T> {
  const headers = new Headers(options?.headers);
  if (options?.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  const response = await fetch(url, {
    ...options,
    credentials: 'same-origin',
    headers,
  });

  if (response.status === 401) {
    throw new UnauthorizedError();
  }
  if (!response.ok) {
    throw new Error(await readErrorMessage(response));
  }

  if (response.status === 204) {
    return undefined as T;
  }
  const text = await response.text();
  if (!text.trim()) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

export function createApiClient(basePath = '/api') {
  return {
    async login(password: string): Promise<SessionInfo> {
      return await request<SessionInfo>(`${basePath}/login`, {
        method: 'POST',
        body: JSON.stringify({ password }),
      });
    },

    async getSession(): Promise<SessionInfo> {
      return await request<SessionInfo>(`${basePath}/session`, {
        method: 'GET',
      });
    },

    async listSources(): Promise<SourceEntry[]> {
      return await request<SourceEntry[]>(`${basePath}/sources`, {
        method: 'GET',
      });
    },

    async resolveSource(
      sourceId: string,
      rawText: string
    ): Promise<{ draft: Draft; bdinfo: ParsedBDInfo }> {
      return await request<{ draft: Draft; bdinfo: ParsedBDInfo }>(`${basePath}/sources/resolve`, {
        method: 'POST',
        body: JSON.stringify({ sourceId, rawText }),
      });
    },

    async submitJob(payload: CreateJobRequest): Promise<Job> {
      return await request<Job>(`${basePath}/jobs`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
    },

    async currentJob(params?: { logJobId?: string; logOffset?: number }): Promise<CurrentJobSnapshot> {
      const search = new URLSearchParams();
      if (params?.logJobId) {
        search.set('logJobId', params.logJobId);
      }
      if (typeof params?.logOffset === 'number') {
        search.set('logOffset', String(params.logOffset));
      }
      const query = search.toString();
      const url = query ? `${basePath}/jobs/current?${query}` : `${basePath}/jobs/current`;
      return await request<CurrentJobSnapshot>(url, {
        method: 'GET',
      });
    },

    async stopCurrentJob(): Promise<void> {
      await request<void>(`${basePath}/jobs/current/stop`, {
        method: 'POST',
      });
    },
  };
}
