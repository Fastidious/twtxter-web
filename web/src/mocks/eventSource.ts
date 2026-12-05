// A phone reaches the prototype over plain http on the LAN, where browsers
// allow no service worker. MSW then intercepts fetch and XHR in the page, but
// not EventSource, so the live events would never arrive. This EventSource
// reads the stream with fetch instead, which MSW's sse() handler answers.
// It covers what src/api/events.ts uses: named events, onerror and close().
export class FetchEventSource extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  readonly CONNECTING = 0;
  readonly OPEN = 1;
  readonly CLOSED = 2;
  readonly url: string;
  readonly withCredentials = false;
  readyState = 0;
  onopen: ((e: Event) => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  #stop = new AbortController();

  constructor(url: string | URL) {
    super();
    this.url = new URL(url, location.href).href;
    void this.#read();
  }

  close() {
    this.readyState = 2;
    this.#stop.abort();
  }

  #emit(e: Event) {
    this.dispatchEvent(e);
    if (e.type === "open") this.onopen?.(e);
    else if (e.type === "error") this.onerror?.(e);
    else if (e.type === "message") this.onmessage?.(e as MessageEvent);
  }

  async #read() {
    try {
      const res = await fetch(this.url, { headers: { accept: "text/event-stream" }, signal: this.#stop.signal });
      if (!res.ok || !res.body) throw new Error(`events: ${res.status}`);
      this.readyState = 1;
      this.#emit(new Event("open"));
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      let buf = "";
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf = (buf + value).replace(/\r\n?/g, "\n");
        for (let end = buf.indexOf("\n\n"); end >= 0; end = buf.indexOf("\n\n")) {
          this.#frame(buf.slice(0, end));
          buf = buf.slice(end + 2);
        }
      }
      throw new Error("events: stream ended");
    } catch {
      if (this.readyState === 2) return;
      this.readyState = 2;
      this.#emit(new Event("error"));
    }
  }

  #frame(frame: string) {
    let type = "message";
    let id = "";
    const data: string[] = [];
    for (const line of frame.split("\n")) {
      if (!line || line.startsWith(":")) continue;
      const at = line.indexOf(":");
      const field = at < 0 ? line : line.slice(0, at);
      const value = at < 0 ? "" : line.slice(at + 1).replace(/^ /, "");
      if (field === "event") type = value;
      else if (field === "data") data.push(value);
      else if (field === "id") id = value;
    }
    if (data.length) this.#emit(new MessageEvent(type, { data: data.join("\n"), lastEventId: id }));
  }
}
