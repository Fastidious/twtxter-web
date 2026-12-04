import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { AppShell } from "@/components/layout/AppShell";
import { PrefsProvider } from "@/lib/prefs";
import { UIProvider } from "@/lib/ui";

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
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
