import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Gallery, type View } from "@/design/Gallery";
import { type Theme, themes, usePrefs } from "@/lib/prefs";

type Search = { theme?: Theme; mode?: View };

// /_design: the design system, every component in every state.
export const Route = createFileRoute("/_design")({
  validateSearch: (s: Record<string, unknown>): Search => ({
    theme: themes.some((t) => t.id === s.theme) ? (s.theme as Theme) : undefined,
    mode: s.mode === "dark" || s.mode === "light" || s.mode === "both" ? s.mode : undefined,
  }),
  component: Page,
});

function Page() {
  const search = Route.useSearch();
  const prefs = usePrefs();
  const navigate = useNavigate({ from: Route.fullPath });
  return (
    <Gallery
      theme={search.theme ?? prefs.theme}
      view={search.mode ?? prefs.mode}
      onChange={(p) => navigate({ search: (s: Search) => ({ ...s, ...p }), replace: true })}
    />
  );
}
