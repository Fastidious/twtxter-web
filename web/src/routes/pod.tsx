import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { sessionQuery } from "@/api/queries";
import { Empty, MarkReadButton, PageHeader } from "@/components/layout/PageHeader";
import { TwtList } from "@/components/twt/TwtList";

export const Route = createFileRoute("/pod")({ component: Pod });

function Pod() {
  const pod = useQuery(sessionQuery()).data?.pod;
  return (
    <>
      <PageHeader title="Pod" sub={pod ? `Everyone on ${pod.name}` : undefined}>
        <MarkReadButton view="pod" />
      </PageHeader>
      <TwtList
        view="pod"
        empty={<Empty title="Quiet on the pod">Twts from everyone with a feed on this pod show up here, followed or not.</Empty>}
      />
    </>
  );
}
