import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { formErrors, inviteInfoQuery, join, startOver } from "@/api/account";
import { sessionQuery } from "@/api/queries";
import { AccountFields, AuthPage, FormError } from "@/components/auth/AuthPage";
import { Button, Spinner } from "@/components/ui/primitives";

export const Route = createFileRoute("/join/$code")({ component: JoinPage });

const signIn = (
  <>
    Already have an account here?{" "}
    <Link to="/login" className="tap-sm font-medium text-accent underline-offset-4 hover:underline">
      Sign in
    </Link>
  </>
);

function JoinPage() {
  const { code } = Route.useParams();
  const pod = useQuery(sessionQuery()).data?.pod;
  const info = useQuery({ ...inviteInfoQuery(code), retry: false });
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [nick, setNick] = useState("");
  const [password, setPassword] = useState("");
  const m = useMutation({
    mutationFn: join,
    onSuccess: (s) => {
      startOver(qc, s);
      navigate({ to: "/", replace: true });
    },
  });
  const { message, fields } = formErrors(m.error);
  const name = info.data?.pod.name ?? pod?.name ?? "twtxter";

  if (info.isPending) {
    return (
      <AuthPage title={`Join ${name}`}>
        <Spinner className="size-5" />
      </AuthPage>
    );
  }
  if (info.error) {
    return <AuthPage title="This invite doesn't work" intro={formErrors(info.error).message} footer={signIn} />;
  }
  return (
    <AuthPage
      title={`${info.data.inviter} invited you to ${name}`}
      intro="Choose a nick and a password. Your feed lives on this pod, and you can follow anyone's."
      footer={signIn}
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate({ code, nick, password });
        }}
        className="flex flex-col gap-5"
      >
        <AccountFields
          podURL={info.data.pod.url}
          nick={nick}
          password={password}
          onNick={setNick}
          onPassword={setPassword}
          errors={fields}
        />
        <FormError>{message}</FormError>
        <Button type="submit" variant="primary" size="lg" disabled={m.isPending} className="w-full">
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Create account
        </Button>
      </form>
    </AuthPage>
  );
}
