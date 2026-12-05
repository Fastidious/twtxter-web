import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { formErrors, login, safeNext, startOver } from "@/api/account";
import { sessionQuery } from "@/api/queries";
import { AuthPage, FormError, TextField } from "@/components/auth/AuthPage";
import { Button, Spinner } from "@/components/ui/primitives";

export const Route = createFileRoute("/login")({
  validateSearch: (s: Record<string, unknown>): { next?: string } => ({ next: typeof s.next === "string" ? s.next : undefined }),
  component: LoginPage,
});

function LoginPage() {
  const { next } = Route.useSearch();
  const pod = useQuery(sessionQuery()).data?.pod;
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [nick, setNick] = useState("");
  const [password, setPassword] = useState("");
  const m = useMutation({
    mutationFn: login,
    onSuccess: (s) => {
      startOver(qc, s);
      navigate({ href: safeNext(next), replace: true });
    },
  });
  const { message } = formErrors(m.error);
  return (
    <AuthPage
      title={`Sign in to ${pod?.name ?? "twtxter"}`}
      footer="No account? This pod is invite-only: ask someone on it for an invite link."
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          if (nick.trim() && password) m.mutate({ nick, password });
        }}
        className="flex flex-col gap-5"
      >
        <TextField
          label="Nick"
          value={nick}
          onChange={setNick}
          autoComplete="username"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          autoFocus
          required
        />
        <TextField label="Password" type="password" value={password} onChange={setPassword} autoComplete="current-password" required />
        <FormError>{message}</FormError>
        <Button type="submit" variant="primary" size="lg" disabled={m.isPending} className="w-full">
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Sign in
        </Button>
      </form>
    </AuthPage>
  );
}
