import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { formErrors, setup, startOver } from "@/api/account";
import { sessionQuery } from "@/api/queries";
import { AccountFields, AuthPage, FormError } from "@/components/auth/AuthPage";
import { Button, Spinner } from "@/components/ui/primitives";

export const Route = createFileRoute("/setup")({ component: SetupPage });

// The token is in the fragment, so it never reaches a server log. Read
// once: the page drops it from the address bar.
function tokenFromHash(): string {
  return new URLSearchParams(location.hash.slice(1)).get("token") ?? "";
}

function SetupPage() {
  const pod = useQuery(sessionQuery()).data?.pod;
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [token, setToken] = useState(tokenFromHash);
  // The link pasted into a tab already here changes only the fragment.
  useEffect(() => {
    const read = () => setToken((t) => tokenFromHash() || t);
    addEventListener("hashchange", read);
    return () => removeEventListener("hashchange", read);
  }, []);
  const [nick, setNick] = useState("");
  const [password, setPassword] = useState("");
  const m = useMutation({
    mutationFn: setup,
    onSuccess: (s) => {
      history.replaceState(history.state, "", "/setup");
      startOver(qc, s);
      navigate({ to: "/", replace: true });
    },
  });
  const { message, fields } = formErrors(m.error);
  const name = pod?.name ?? "this pod";

  if (!token) {
    return (
      <AuthPage
        title={`Set up ${name}`}
        intro={
          <>
            Open the setup link from the pod's log. It carries the token this page needs, and looks like{" "}
            <span className="font-mono text-fg [overflow-wrap:anywhere]">{pod?.url ?? ""}/setup#token=…</span>
          </>
        }
        footer="Lost it? Restart the pod: it prints a new link while it has no accounts."
      />
    );
  }
  return (
    <AuthPage title={`Set up ${name}`} intro="You'll be its first account, and its admin, so you can invite people.">
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate({ token, nick, password });
        }}
        className="flex flex-col gap-5"
      >
        <AccountFields podURL={pod?.url ?? ""} nick={nick} password={password} onNick={setNick} onPassword={setPassword} errors={fields} />
        <FormError>{message}</FormError>
        <Button type="submit" variant="primary" size="lg" disabled={m.isPending} className="w-full">
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Create account
        </Button>
      </form>
    </AuthPage>
  );
}
