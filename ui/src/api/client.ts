/**
 * Requests to the daemon's API. The page's own origin carries them. In the
 * app, its displacer:// scheme handler forwards an allow-listed set of them
 * to the daemon's socket. In development, Vite's proxy or `displacer ui-demo`
 * does. The daemon answers JSON, and an error as `{"error": "…"}` with a 4xx.
 *
 * @module
 */

/** ApiError is the daemon's refusal, or a failure to reach it. */
export class ApiError extends Error {
  /** @param status - The HTTP status, or 0 when the daemon couldn't be reached. */
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (e) {
    throw new ApiError(0, "can't reach the daemon: " + String(e));
  }
  const text = await res.text();
  let data: unknown = undefined;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    throw new ApiError(res.status, `${method} ${path}: not JSON (${res.status})`);
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | undefined)?.error ?? `${method} ${path}: ${res.status}`;
    throw new ApiError(res.status, msg);
  }
  return data as T;
}

/** get reads a route. */
export function get<T>(path: string): Promise<T> {
  return request<T>("GET", path);
}

/** put sends a change that replaces what a route holds. */
export function put<T>(path: string, body: unknown): Promise<T> {
  return request<T>("PUT", path, body);
}

/** post sends an action. */
export function post<T>(path: string, body: unknown = {}): Promise<T> {
  return request<T>("POST", path, body);
}
