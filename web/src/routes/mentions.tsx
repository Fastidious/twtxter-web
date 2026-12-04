import { createFileRoute } from "@tanstack/react-router";
import { CheckCheck } from "lucide-react";
import { useMarkViewRead } from "@/api/actions";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";
import { IconButton } from "@/components/ui/primitives";

export const Route = createFileRoute("/mentions")({ component: Mentions });

function Mentions() {
  const mark = useMarkViewRead();
  return (
    <>
      <PageHeader title="Mentions">
        <IconButton label="Mark all read" keys="A" onClick={() => mark.mutate("mentions")}>
          <CheckCheck className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
      </PageHeader>
      <TwtList
        view="mentions"
        empty={<Empty title="No mentions yet">When someone writes @ and your nick, from any feed this pod reads, it lands here.</Empty>}
      />
    </>
  );
}
