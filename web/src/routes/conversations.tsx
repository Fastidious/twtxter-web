import { createFileRoute } from "@tanstack/react-router";
import { Empty, PageHeader, TimelineTabs } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";

export const Route = createFileRoute("/conversations")({ component: Conversations });

function Conversations() {
  return (
    <>
      <PageHeader title="Timeline">
        <TimelineTabs />
      </PageHeader>
      <TwtList
        view="timeline"
        grouped
        empty={<Empty title="No conversations yet">When people you follow reply to each other, the threads gather here.</Empty>}
      />
    </>
  );
}
