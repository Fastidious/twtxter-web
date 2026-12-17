import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { setNonce } from "get-nonce";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { signedOut } from "./api/account";
import { ApiError } from "./api/client";
import type { Session } from "./api/types.gen";
import { bootLook } from "./lib/prefs";
import { trackRailWidth } from "./lib/rails";
import { bootSafeArea } from "./lib/safeArea";
import { startWorker } from "./lib/worker";
import { routeTree } from "./routeTree.gen";
import "sonner/dist/styles.css";
import "./styles/app.css";

// A deploy renames the app's files, and a tab still running the build
// before asks for ones that are gone (opening a page, say): load the new
// build, at the same address. Drafts and their images keep in
// sessionStorage. Not again within a minute, in case the new build is the
// broken one: then the error shows. The router reloads too, but only once
// a tab, and only for the errors it recognizes.
window.addEventListener("vite:preloadError", () => {
  const key = "twtxter.staleReload";
  if (Date.now() - Number(sessionStorage.getItem(key) ?? 0) < 60_000) return;
  sessionStorage.setItem(key, String(Date.now()));
  location.reload();
});

// The session ended (it expired, or was signed out elsewhere): sign in
// again, coming back here after.
function onError(e: unknown) {
  if (!(e instanceof ApiError) || e.code !== "signed_out") return;
  if (!queryClient.getQueryData<Session>(["session"])?.user) return;
  signedOut(queryClient);
  void router.navigate({ to: "/login", search: { next: location.pathname + location.search }, replace: true });
}

const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      // Asking again won't change the pod's mind about a 4xx.
      // Offline, nothing to ask: lists wait, and carry on when it's back.
      retry: (n, e) => navigator.onLine && n < 3 && !(e instanceof ApiError && e.problem.status >= 400 && e.problem.status < 500),
    },
  },
});

// Search params are strings, as typed: the router's own reading takes
// ?q=2024 for a number and true for a boolean, and writes "2024" as
// ?q=%222024%22 to tell it from one.
const parseSearch = (s: string): Record<string, string> => Object.fromEntries(new URLSearchParams(s));
const stringifySearch = (o: Record<string, unknown>) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== null) p.set(k, String(v));
  const s = p.toString();
  return s ? `?${s}` : "";
};

const router = createRouter({
  routeTree,
  context: { queryClient },
  defaultPreload: "intent",
  scrollRestoration: true,
  parseSearch,
  stringifySearch,
});

// The pod titles a twt's or a person's page for link previews, in place of
// index.html's title. That title is the page's the app first settles on
// (after a redirect such as /~nick/hash to /t/hash, when signed in): going
// elsewhere, the tab says the app's name again, and coming back, the page's.
const appTitle = "twtxter"; // index.html's
let first: { path: string; title: string } | undefined;
router.subscribe("onResolved", ({ toLocation }) => {
  first ??= { path: toLocation.pathname, title: document.title };
  document.title = toLocation.pathname === first.path ? first.title : appTitle;
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

async function start() {
  // The pod's content security policy admits a <style> only with this
  // page's nonce: Radix's scroll lock adds one while a dialog is open.
  const nonce = document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content;
  if (nonce) setNonce(nonce);
  bootLook();
  trackRailWidth();
  bootSafeArea();
  if (import.meta.env.VITE_MOCK === "1") {
    const { startMocks } = await import("./mocks/start");
    await startMocks();
  } else if (import.meta.env.PROD) {
    startWorker((path) => void router.navigate({ href: path }));
  }
  createRoot(document.getElementById("root") as HTMLElement).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
}

void start();
