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
            Bookmark a twt to keep it here
            <span className="keyhint">
              {" "}
              (or press <Kbd>b</Kbd>)
            </span>
            . Only you see your bookmarks.
          </Empty>
        }
      />
    </>
  );
}
