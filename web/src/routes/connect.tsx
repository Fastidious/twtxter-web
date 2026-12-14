import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { formErrors } from "@/api/account";
import { decideApp, pendingAppQuery } from "@/api/apps";
import { sessionQuery } from "@/api/queries";
import { AuthPage, FormError, TextField } from "@/components/auth/AuthPage";
import { Button, Spinner } from "@/components/ui/primitives";

export const Route = createFileRoute("/connect")({
  // A code of digits alone is a number to the router.
  validateSearch: (s: Record<string, unknown>): { code?: string } => ({ code: s.code ? String(s.code) : undefined }),
  component: ConnectPage,
});

/**
 * Where an app's link leads: what's asking, the code to compare, and
 * whether to connect it to the account signed in here.
 */
function ConnectPage() {
  const { code } = Route.useSearch();
  return code ? <Decide key={code} code={code} /> : <EnterCode />;
}

const link = "text-link underline-offset-4 hover:underline";
const home = (
  <Link to="/" className={link}>
    Go to your timeline
  </Link>
);

function EnterCode() {
  const navigate = useNavigate();
  const [code, setCode] = useState("");
  return (
    <AuthPage
      title="Connect an app"
      intro={
        <>
          Type the code the app shows, such as <span className="font-mono whitespace-nowrap text-fg">WXYZ-2345</span>.
        </>
      }
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          if (code.trim()) navigate({ to: "/connect", search: { code: code.trim() } });
        }}
        className="flex flex-col gap-5"
      >
        <TextField
          label="Code"
          value={code}
          onChange={setCode}
          autoComplete="off"
          verbatim
          autoFocus
          required
          autoCapitalize="characters"
          className="[&_input]:font-mono [&_input]:uppercase"
        />
        <Button type="submit" variant="primary" size="lg" className="w-full">
          Continue
        </Button>
      </form>
    </AuthPage>
  );
}

function Decide({ code }: { code: string }) {
  const qc = useQueryClient();
  const session = useQuery(sessionQuery()).data;
  const q = useQuery(pendingAppQuery(code));
  const m = useMutation({
    mutationFn: decideApp,
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["apps"] }),
  });
  if (q.isPending) {
    return (
      <AuthPage title="Connect an app">
        <Spinner className="size-5" />
      </AuthPage>
    );
  }
  if (q.error) {
    return (
      <AuthPage
        title="No app is waiting"
        intro={formErrors(q.error).message}
        footer={
          <>
            <Link to="/connect" search={{}} className={link}>
              Type another code
            </Link>
            , or{" "}
            <Link to="/" className={link}>
              go to your timeline
            </Link>
            .
          </>
        }
      />
    );
  }
  const app = q.data;
  if (m.isSuccess) {
    return m.variables.approve ? (
      <AuthPage
        title="Connected"
        intro={`Go back to ${app.name}: it carries on by itself. You can close this page.`}
        footer={
          <>
            Disconnect it any time in{" "}
            <Link to="/settings" className={link}>
              Settings
            </Link>
            .
          </>
        }
      />
    ) : (
      <AuthPage title="Not connected" intro={`${app.name} was turned away. You can close this page.`} footer={home} />
    );
  }
  const decide = (approve: boolean) => m.mutate({ code, approve });
  return (
    <AuthPage
      title={`Connect an app to ${session?.pod.name ?? "this pod"}?`}
      intro={
        <>
          It will use your account, <span className="font-medium text-fg">{session?.user?.nick}</span>: read your timeline, post, follow
          feeds and mark twts as read. It can't change your password or invite anyone.
        </>
      }
    >
      <div className="rounded-[12px] border border-line-strong bg-surface px-5 py-5 text-center">
        <div className="font-medium text-fg [overflow-wrap:anywhere]">{app.name}</div>
        <div className="mt-0.5 text-small text-muted">asking from {app.ip}</div>
        <div
          role="img"
          aria-label={`Code: ${app.code}`}
          className="mt-4 font-mono text-[28px] leading-tight font-semibold tracking-[0.08em] text-fg"
        >
          {app.code}
        </div>
      </div>
      <p className="mt-5 text-small text-muted">Approve only if you just started this yourself, and the app shows this same code.</p>
      <FormError>{formErrors(m.error).message}</FormError>
      <div className="mt-5 flex gap-3">
        <Button variant="outline" size="lg" className="flex-1" disabled={m.isPending} onClick={() => decide(false)}>
          Deny
        </Button>
        <Button variant="primary" size="lg" className="flex-1" disabled={m.isPending} onClick={() => decide(true)}>
          {m.isPending && m.variables.approve && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Approve
        </Button>
      </div>
    </AuthPage>
  );
}
