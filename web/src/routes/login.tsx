import { useMutation, useQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { KeyRound } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { formErrors, login, safeNext } from "@/api/account";
import { cancelled, passkeySignIn, passkeysHere } from "@/api/passkeys";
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
  const [nick, setNick] = useState("");
  const [password, setPassword] = useState("");
  // Signed in, the next page loads fresh instead of in place: Safari can
  // leave its AutoFill menu floating over a page swapped in under it, and a
  // real page load takes the menu away with the old page.
  const done = () => window.location.replace(safeNext(next));
  const m = useMutation({ mutationFn: login, onSuccess: done });
  const passkeys = passkeysHere(pod?.passkeys);
  // Passkeys offered in the nick field's autofill, where the browser can,
  // until one is chosen or the page is left.
  const waiting = useRef<AbortController | null>(null);
  const finish = useRef(done);
  finish.current = done;
  useEffect(() => {
    if (!passkeys) return;
    const ac = new AbortController();
    waiting.current = ac;
    void PublicKeyCredential.isConditionalMediationAvailable?.().then((ok) => {
      if (!ok || ac.signal.aborted) return;
      passkeySignIn({ conditional: true, signal: ac.signal }).then(
        () => finish.current(),
        () => {},
      );
    });
    return () => ac.abort();
  }, [passkeys]);
  const pk = useMutation({
    mutationFn: () => {
      waiting.current?.abort(); // one WebAuthn request at a time
      return passkeySignIn();
    },
    onSuccess: done,
  });
  const { message } = formErrors(m.error ?? (pk.error && !cancelled(pk.error) ? pk.error : null));
  return (
    <AuthPage
      title={`Sign in to ${pod?.name ?? "twtxter"}`}
      footer={
        <>
          No account? This pod is invite-only: ask someone on it for an invite link.
          {pod?.openReading && (
            <>
              {" "}
              You can{" "}
              <Link to="/" className="text-link underline-offset-4 hover:underline">
                read it without one
              </Link>
              .
            </>
          )}
        </>
      }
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
          autoComplete={passkeys ? "username webauthn" : "username"}
          verbatim
          autoFocus
          required
        />
        <TextField label="Password" type="password" value={password} onChange={setPassword} autoComplete="current-password" required />
        <FormError>{message}</FormError>
        <Button type="submit" variant="primary" size="lg" disabled={m.isPending} className="w-full">
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Sign in
        </Button>
        {passkeys && (
          <Button type="button" variant="outline" size="lg" disabled={pk.isPending} className="w-full" onClick={() => pk.mutate()}>
            {pk.isPending ? <Spinner /> : <KeyRound className="size-4" strokeWidth={1.75} />}
            Sign in with a passkey
          </Button>
        )}
      </form>
    </AuthPage>
  );
}
