import { createFileRoute } from "@tanstack/react-router";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";
import { Kbd } from "@/components/ui/primitives";

export const Route = createFileRoute("/bookmarks")({ component: Bookmarks });

function Bookmarks() {
  return (
    <>
      <PageHeader title="Bookmarks" />
      <TwtList
        view="bookmarks"
        empty={
          <Empty title="No bookmarks">
            Press <Kbd>b</Kbd> on a twt to keep it here. Only you see your bookmarks.
          </Empty>
        }
      />
    </>
  );
}
