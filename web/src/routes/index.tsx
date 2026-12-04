import { createFileRoute, Link } from "@tanstack/react-router";
import { CheckCheck } from "lucide-react";
import { useMarkViewRead } from "@/api/actions";
import { Empty, PageHeader, TimelineTabs } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";
import { IconButton } from "@/components/ui/primitives";

export const Route = createFileRoute("/")({ component: Timeline });

function Timeline() {
  const mark = useMarkViewRead();
  return (
    <>
      <PageHeader title="Timeline">
        <TimelineTabs />
        <IconButton label="Mark all read" keys="A" onClick={() => mark.mutate("timeline")}>
          <CheckCheck className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
      </PageHeader>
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
