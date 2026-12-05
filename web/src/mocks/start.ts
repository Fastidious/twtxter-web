import { FetchEventSource } from "./eventSource";
import { handlers } from "./handlers";

/** No service worker here: a phone on the LAN over plain http, say. */
const inPage = !("serviceWorker" in navigator);

// Starts the mock API in the browser: the same contract as the Go server.
// Without a service worker MSW intercepts in the page instead, which needs
// help with the event stream (see eventSource.ts).
export async function startMocks() {
  if (inPage) Object.assign(window, { EventSource: FetchEventSource });
  const { network } = await import("virtual:msw");
  network.configure({ handlers });
  await network.enable();
}
