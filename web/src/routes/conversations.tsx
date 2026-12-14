import { createFileRoute } from "@tanstack/react-router";
import { Empty, TimelineHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";
import { useReader } from "@/lib/reader";

export const Route = createFileRoute("/conversations")({ component: Conversations });

function Conversations() {
  if (useReader()) {
    return (
      <>
        <TimelineHeader grouped />
        <TwtList
          view="pod"
          grouped
          empty={
            <Empty title="No conversations yet">When the people here reply to each other, or to anyone, the threads gather here.</Empty>
          }
        />
      </>
    );
  }
  return (
    <>
      <TimelineHeader grouped />
      <TwtList
        view="timeline"
        grouped
        empty={<Empty title="No conversations yet">When people you follow reply to each other, the threads gather here.</Empty>}
      />
    </>
  );
}
