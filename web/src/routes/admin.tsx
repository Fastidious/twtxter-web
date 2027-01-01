import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { sessionQuery } from "@/api/queries";
import {
  Archives,
  Domains,
  FailingFeeds,
  Hook,
  OpenReading,
  People,
  PodDescription,
  PodInvites,
  PodOverview,
  WaitingCerts,
  WordmarkField,
} from "@/components/admin/Admin";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { Section } from "@/components/settings/Field";

export const Route = createFileRoute("/admin")({ component: AdminPage });

function AdminPage() {
  const s = useQuery(sessionQuery()).data;
  const me = s?.user;
  if (!me?.isAdmin) {
    return (
      <>
        <PageHeader title="Pod admin" />
        <Empty title="For the pod's admins">This page runs the pod. An admin can make you one.</Empty>
      </>
    );
  }
  return (
    <>
      <PageHeader title="Pod admin" sub={s?.pod.name} />
      <div className="px-(--gutter) pb-16">
        <Section title="Pod">
          <PodOverview />
          <WordmarkField />
          <PodDescription />
        </Section>
        <Section title="Readers">
          <OpenReading />
        </Section>
        <Section title="Archives">
          <Archives />
        </Section>
        <Section title="Certificates to review">
          <WaitingCerts />
        </Section>
        <Section title="People">
          <People me={me.id} />
        </Section>
        <Section title="Invites">
          <PodInvites />
        </Section>
        <Section title="Failing feeds">
          <FailingFeeds />
        </Section>
        <Section title="Custom domains">
          <Domains />
        </Section>
        <Section title="Publish hook">
          <Hook />
        </Section>
      </div>
    </>
  );
}
