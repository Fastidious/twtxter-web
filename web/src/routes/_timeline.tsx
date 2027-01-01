import { createFileRoute, Outlet } from "@tanstack/react-router";
import { TimelineHeader } from "@/components/layout/PageHeader";

/** Latest and Conversations: the same header over both, which stays as one takes the other's place. */
export const Route = createFileRoute("/_timeline")({
  component: () => (
    <>
      <TimelineHeader />
      <Outlet />
    </>
  ),
});
