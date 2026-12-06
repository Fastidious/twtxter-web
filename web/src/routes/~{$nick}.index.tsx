import { useQuery } from "@tanstack/react-query";
import { createFileRoute, redirect } from "@tanstack/react-router";
import { publicUserQuery } from "@/api/public";
import { sessionQuery } from "@/api/queries";
import { FeedPage } from "@/components/feed/FeedPage";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { PublicFrame, PublicProfile } from "@/components/public/Public";
import { Spinner } from "@/components/ui/primitives";
import { useReader } from "@/lib/reader";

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
  // On a pod open to readers, the same page as a member's, in the app's
  // frame, at this address.
  if (useReader()) return <ReaderProfile nick={nick} />;
  return (
    <PublicFrame>
      <PublicProfile nick={nick} />
    </PublicFrame>
  );
}

function ReaderProfile({ nick }: { nick: string }) {
  const user = useQuery(publicUserQuery(nick));
  if (user.isPending) {
    return (
      <div className="flex justify-center py-24">
        <Spinner />
      </div>
    );
  }
  if (!user.data) {
    return (
      <>
        <PageHeader title={nick} back />
        <div className="px-6 py-24">
          <Empty title="Nobody here goes by that name">The address may be wrong, or the account was closed.</Empty>
        </div>
      </>
    );
  }
  return <FeedPage id={user.data.id} />;
}
