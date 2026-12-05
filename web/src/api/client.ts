import type { Problem, Upload } from "./types.gen";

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

/**
 * Uploads an image for a twt, reporting progress from 0 to 1. Uses XHR,
 * since fetch can't report upload progress.
 */
export function uploadImage(file: File, onProgress: (p: number) => void, signal: AbortSignal): Promise<Upload> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", "/api/uploads");
    xhr.setRequestHeader("Accept", "application/json");
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
    xhr.onload = () => {
      let body: unknown;
      try {
        body = JSON.parse(xhr.responseText);
      } catch {}
      if (xhr.status >= 200 && xhr.status < 300 && body) return resolve(body as Upload);
      const fallback: Problem = { type: "about:blank", title: xhr.statusText || "Upload failed", status: xhr.status, code: "http_error" };
      reject(new ApiError({ ...fallback, ...(body as Partial<Problem> | undefined) }));
    };
    xhr.onerror = () => reject(new ApiError({ type: "about:blank", title: "Couldn't reach the pod", status: 0, code: "network" }));
    xhr.onabort = () => reject(new DOMException("Upload cancelled", "AbortError"));
    signal.addEventListener("abort", () => xhr.abort(), { once: true });
    const form = new FormData();
    form.append("file", file);
    xhr.send(form);
  });
}
