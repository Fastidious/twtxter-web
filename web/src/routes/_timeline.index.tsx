import { createFileRoute, Link } from "@tanstack/react-router";
import { Empty } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";
import { useReader } from "@/lib/reader";

export const Route = createFileRoute("/_timeline/")({ component: Timeline });

function Timeline() {
  // A reader's timeline is the pod's: the people here, and whoever they talk with.
  if (useReader()) {
    return <TwtList view="pod" empty={<Empty title="Quiet on the pod">What the people here write shows up here.</Empty>} />;
  }
  return (
    <TwtList
      view="timeline"
      empty={
        <Empty title="Your timeline is empty">
          Twts from the feeds you follow show up here.{" "}
          <Link to="/discover" className="font-medium text-accent">
            Find feeds to follow
          </Link>
          .
        </Empty>
      }
    />
  );
}
