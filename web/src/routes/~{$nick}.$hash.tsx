import { createFileRoute, redirect } from "@tanstack/react-router";
import { sessionQuery } from "@/api/queries";
import { PublicFrame, PublicTwtPage } from "@/components/public/Public";
import { ThreadView } from "@/components/thread/ThreadView";
import { useReader } from "@/lib/reader";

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
  // On a pod open to readers, its conversation, whole, at this address.
  if (useReader()) return <ThreadView hash={hash} />;
  return (
    <PublicFrame>
      <PublicTwtPage nick={nick} hash={hash} />
    </PublicFrame>
  );
}
