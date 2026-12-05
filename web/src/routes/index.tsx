import { createFileRoute, Link } from "@tanstack/react-router";
import { Empty, TimelineHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";

export const Route = createFileRoute("/")({ component: Timeline });

function Timeline() {
  return (
    <>
      <TimelineHeader />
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
    </>
  );
}
