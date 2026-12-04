import { createFileRoute } from "@tanstack/react-router";
import { ThreadView } from "@/components/thread/ThreadView";

export const Route = createFileRoute("/t/$hash")({ component: ThreadPage });

function ThreadPage() {
  const { hash } = Route.useParams();
  return <ThreadView hash={hash} />;
}
