import { createFileRoute } from "@tanstack/react-router";
import { Empty, MarkReadButton, PageHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";

export const Route = createFileRoute("/unread")({ component: Unread });

function Unread() {
  return (
    <>
      <PageHeader title="Unread">
        <MarkReadButton view="unread" />
      </PageHeader>
      <TwtList
        view="unread"
        empty={
          <Empty title="Nothing unread">
            What you haven't read in your timeline, your mentions and the pod waits here, however long ago it was written.
          </Empty>
        }
      />
    </>
  );
}
