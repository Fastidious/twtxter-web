import { createFileRoute, redirect } from "@tanstack/react-router";
import { sessionQuery } from "@/api/queries";
import { PublicFrame, PublicTwtPage } from "@/components/public/Public";

export const Route = createFileRoute("/~{$nick}/$hash")({
  // Signed in, a twt opens in its conversation, in the app.
  beforeLoad: async ({ context, params }) => {
    const s = await context.queryClient.ensureQueryData(sessionQuery()).catch(() => undefined);
    if (s?.user) throw redirect({ to: "/t/$hash", params: { hash: params.hash }, replace: true });
  },
  component: Page,
});

function Page() {
  const { nick, hash } = Route.useParams();
  return (
    <PublicFrame>
      <PublicTwtPage nick={nick} hash={hash} />
    </PublicFrame>
  );
}
