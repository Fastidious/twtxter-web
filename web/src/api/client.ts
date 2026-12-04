import type { Problem } from "./types.gen";

/** An API error, carrying the server's RFC 9457 problem. */
export class ApiError extends Error {
  constructor(public problem: Problem) {
    super(problem.detail || problem.title);
  }
  get code() {
    return this.problem.code;
  }
}

export async function api<T>(path: string, init?: RequestInit & { json?: unknown }): Promise<T> {
  const headers = new Headers(init?.headers);
  let body = init?.body;
  if (init?.json !== undefined) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(init.json);
  }
  headers.set("Accept", "application/json");
  const res = await fetch(path, { ...init, headers, body, credentials: "same-origin" });
  if (!res.ok) {
    let problem: Problem = { type: "about:blank", title: res.statusText || "Request failed", status: res.status, code: "http_error" };
    if (res.headers.get("Content-Type")?.includes("json")) {
      try {
        problem = { ...problem, ...((await res.json()) as Problem) };
      } catch {}
    }
    throw new ApiError(problem);
  }
  if (res.status === 204) return undefined as T;
  const type = res.headers.get("Content-Type") ?? "";
  return (type.includes("json") ? res.json() : res.text()) as Promise<T>;
}
