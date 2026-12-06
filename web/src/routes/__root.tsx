import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet, redirect } from "@tanstack/react-router";
import { signedOutPage } from "@/api/account";
import { publicPage } from "@/api/public";
import { sessionQuery } from "@/api/queries";
import type { Session } from "@/api/types.gen";
import { AppShell } from "@/components/layout/AppShell";
import { PrefsProvider } from "@/lib/prefs";
import { isReader, readerPage } from "@/lib/reader";
import { UIProvider } from "@/lib/ui";

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  // Signed out, every page but those and the public ones leads to signing
  // in, and on a pod open to readers but the ones they read too; a new
  // pod, to setting it up. Signed in, those pages lead home.
  beforeLoad: async ({ context, location }) => {
    const path = location.pathname;
    if (path.startsWith("/_design")) return;
    let s: Session;
    try {
      s = await context.queryClient.ensureQueryData(sessionQuery());
    } catch {
      return; // the pod is unreachable: let the page say so
    }
    if (s.user) {
      // A reset link works signed in too: from a phone still signed in,
      // say, while the password is forgotten elsewhere.
      if (signedOutPage(path) && path !== "/reset") throw redirect({ to: "/", replace: true });
    } else if (s.setupNeeded) {
      if (path !== "/setup") throw redirect({ to: "/setup", replace: true });
    } else if ((!signedOutPage(path) && !publicPage(path) && !(isReader(s) && readerPage(path))) || path === "/setup") {
      const next = path === "/" || path === "/setup" ? undefined : location.href;
      throw redirect({ to: "/login", search: { next }, replace: true });
    }
  },
  component: Root,
});

function Root() {
  return (
    <PrefsProvider>
      <UIProvider>
        <AppShell>
          <Outlet />
        </AppShell>
      </UIProvider>
    </PrefsProvider>
  );
}
