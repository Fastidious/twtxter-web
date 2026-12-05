import { createFileRoute } from "@tanstack/react-router";
import { Empty, MarkReadButton, PageHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";

export const Route = createFileRoute("/mentions")({ component: Mentions });

function Mentions() {
  return (
    <>
      <PageHeader title="Mentions">
        <MarkReadButton view="mentions" />
      </PageHeader>
      <TwtList
        view="mentions"
        empty={<Empty title="No mentions yet">When someone writes @ and your nick, from any feed this pod reads, it lands here.</Empty>}
      />
    </>
  );
}
