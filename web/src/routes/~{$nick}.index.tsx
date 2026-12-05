import { createFileRoute, redirect } from "@tanstack/react-router";
import { publicUserQuery } from "@/api/public";
import { sessionQuery } from "@/api/queries";
import { PublicFrame, PublicProfile } from "@/components/public/Public";

export const Route = createFileRoute("/~{$nick}/")({
  // Signed in, a person's page is their feed's, in the app.
  beforeLoad: async ({ context, params }) => {
    const s = await context.queryClient.ensureQueryData(sessionQuery()).catch(() => undefined);
    if (!s?.user) return;
    const f = await context.queryClient.fetchQuery(publicUserQuery(params.nick)).catch(() => undefined);
    if (f) throw redirect({ to: "/f/$feedId", params: { feedId: String(f.id) }, replace: true });
  },
  component: Page,
});

function Page() {
  const { nick } = Route.useParams();
  return (
    <PublicFrame>
      <PublicProfile nick={nick} />
    </PublicFrame>
  );
}
