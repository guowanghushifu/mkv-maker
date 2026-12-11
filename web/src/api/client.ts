import type {
  CreateJobRequest,
  CurrentJobSnapshot,
  Draft,
  Job,
  ParsedBDInfo,
  ResolveWarning,
  SessionInfo,
  SourceEntry,
} from './types';

export class UnauthorizedError extends Error {
  constructor() {
    super('Unauthorized');
    this.name = 'UnauthorizedError';
  }
}

export class ApiError extends Error {
  status: number;
  code?: string;
  path?: string;

  constructor(message: string, status: number, code?: string, path?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.path = path;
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

function parseErrorDetails(
  body: unknown,
  fallbackMessage: string
): { message: string; code?: string; path?: string } {
  if (!body || typeof body !== 'object') {
    return { message: fallbackMessage };
  }

  const candidate = body as APIErrorBody;
  if (candidate.error && typeof candidate.error === 'object') {
    const code = typeof candidate.error.code === 'string' && candidate.error.code.trim()
      ? candidate.error.code.trim()
      : undefined;
    const path = typeof candidate.error.path === 'string' && candidate.error.path.trim()
      ? candidate.error.path.trim()
      : undefined;
    const msg = typeof candidate.error.message === 'string' && candidate.error.message.trim()
      ? candidate.error.message.trim()
      : fallbackMessage;
    return { message: msg, code, path };
  }

  return {
    message: messageFromErrorBody(body) || fallbackMessage,
  };
}

async function readApiError(response: Response): Promise<ApiError> {
  const fallback = `Request failed with status ${response.status}`;
  const raw = (await response.text()).trim();
  if (!raw) {
    return new ApiError(fallback, response.status);
  }

  try {
    const parsed = JSON.parse(raw) as unknown;
    const details = parseErrorDetails(parsed, fallback);
    if (details.message !== fallback || details.code || details.path) {
      return new ApiError(details.message, response.status, details.code, details.path);
    }
  } catch {
    // Fall through to the plain-text response body.
  }

  return new ApiError(raw, response.status);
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
    throw await readApiError(response);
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
    ): Promise<{ draft: Draft; bdinfo: ParsedBDInfo; warnings?: ResolveWarning[] }> {
      return await request<{ draft: Draft; bdinfo: ParsedBDInfo; warnings?: ResolveWarning[] }>(
        `${basePath}/sources/resolve`,
        {
          method: 'POST',
          body: JSON.stringify({ sourceId, rawText }),
        }
      );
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
