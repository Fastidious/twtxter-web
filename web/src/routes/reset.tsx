import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { formErrors, startOver } from "@/api/account";
import { resetInfo, resetPassword } from "@/api/admin";
import { ApiError } from "@/api/client";
import { AuthPage, FormError, TextField } from "@/components/auth/AuthPage";
import { Button, Spinner } from "@/components/ui/primitives";

export const Route = createFileRoute("/reset")({ component: ResetPage });

// The token is in the fragment, so it never reaches a server log.
function tokenFromHash(): string {
  return new URLSearchParams(location.hash.slice(1)).get("token") ?? "";
}

/** The link an admin made for someone to choose a new password. */
function ResetPage() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [token, setToken] = useState(tokenFromHash);
  useEffect(() => {
    const read = () => setToken((t) => tokenFromHash() || t);
    addEventListener("hashchange", read);
    return () => removeEventListener("hashchange", read);
  }, []);
  const info = useQuery({
    queryKey: ["reset", token],
    queryFn: () => resetInfo(token),
    enabled: !!token,
    retry: false,
    staleTime: Infinity,
  });
  const [password, setPassword] = useState("");
  const m = useMutation({
    mutationFn: () => resetPassword(token, password),
    onSuccess: (s) => {
      history.replaceState(history.state, "", "/reset");
      startOver(qc, s);
      toast.success("Password changed. You're signed out everywhere else.");
      navigate({ to: "/", replace: true });
    },
  });
  const { message, fields } = formErrors(m.error);

  if (!token) {
    return (
      <AuthPage
        title="Choose a new password"
        intro="Open the link an admin sent you: it carries what this page needs."
        footer={<SignInInstead />}
      />
    );
  }
  // The link was used or replaced meanwhile, if not before.
  const dead = info.error ?? (m.error instanceof ApiError && m.error.code === "reset_invalid" ? m.error : null);
  if (dead) {
    const why = formErrors(dead).message;
    return <AuthPage title="This link doesn't work" intro={why ?? "Ask an admin for another."} footer={<SignInInstead />} />;
  }
  if (!info.data) {
    return (
      <AuthPage title="Choose a new password">
        <Spinner />
      </AuthPage>
    );
  }
  return (
    <AuthPage title="Choose a new password" intro={`For ${info.data.nick}. Once it's set, you're signed out everywhere else.`}>
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate();
        }}
        className="flex flex-col gap-5"
      >
        {/* For password managers: whose password this is. */}
        <input type="text" name="username" autoComplete="username" value={info.data.nick} readOnly hidden />
        <TextField
          label="New password"
          type="password"
          value={password}
          onChange={setPassword}
          autoComplete="new-password"
          autoFocus
          error={fields.password}
          hint="At least 10 characters."
        />
        <FormError>{message}</FormError>
        <Button type="submit" variant="primary" size="lg" disabled={m.isPending || !password} className="w-full">
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Set password and sign in
        </Button>
      </form>
    </AuthPage>
  );
}

function SignInInstead() {
  return (
    <Link to="/login" className="text-accent hover:underline">
      Sign in instead
    </Link>
  );
}
