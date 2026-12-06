import { createFileRoute } from "@tanstack/react-router";
import { FeedPage } from "@/components/feed/FeedPage";

export const Route = createFileRoute("/f/$feedId")({ component: Profile });

function Profile() {
  return <FeedPage id={Number(Route.useParams().feedId)} />;
}
