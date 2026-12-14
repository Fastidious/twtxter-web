import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Check, Copy } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { changePassword, createInvite, formErrors, invitesQuery, logout, revokeInvite } from "@/api/account";
import type { Invite } from "@/api/types.gen";
import { InviteDays } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { shortAgo } from "@/lib/time";
import { FormError, TextField } from "../auth/AuthPage";
import { Button, Dialog, Spinner } from "../ui/primitives";
import { Apps } from "./Apps";
import { Field } from "./Field";
import { Passkeys } from "./Passkeys";

const days = new Intl.RelativeTimeFormat("en", { numeric: "auto" });

export function inFuture(ms: number): string {
  const h = Math.round((ms - Date.now()) / 3_600_000);
  return h < 24 ? days.format(Math.max(1, h), "hour") : days.format(Math.round(h / 24), "day");
}

/** Invites, password and signing out. */
export function AccountSettings() {
  const [password, setPassword] = useState(false);
  const qc = useQueryClient();
  const navigate = useNavigate();
  const out = useMutation({
    mutationFn: () => logout(qc),
    // The main page: the pod's timeline, open to readers, or else signing in.
    onSuccess: () => navigate({ to: "/", replace: true }),
    onError: () => toast.error("Couldn't sign out. Try again."),
  });
  return (
    <>
      <Invites />
      <Passkeys />
      <Apps />
      <Field label="Password" hint="Changing it signs you out everywhere else and disconnects your apps.">
        <Button variant="outline" onClick={() => setPassword(true)}>
          Change password
        </Button>
      </Field>
      <Field label="Sign out" hint="Of this browser.">
        <Button variant="outline" onClick={() => out.mutate()} disabled={out.isPending}>
          Sign out
        </Button>
      </Field>
      <PasswordDialog open={password} onOpenChange={setPassword} />
    </>
  );
}

function Invites() {
  const qc = useQueryClient();
  const q = useQuery(invitesQuery());
  const [fresh, setFresh] = useState<Invite | null>(null);
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ["invites"] });
    void qc.invalidateQueries({ queryKey: ["session"] });
  };
  const create = useMutation({
    mutationFn: createInvite,
    onSuccess: (inv) => {
      setFresh(inv);
      refresh();
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't make an invite."),
  });
  const revoke = useMutation({
    mutationFn: revokeInvite,
    onSuccess: (_, id) => {
      if (fresh?.id === id) setFresh(null);
      refresh();
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't withdraw it."),
  });
  const left = q.data?.left;
  const hint =
    left === 0
      ? "You have no invites left. An admin can give you more."
      : `Each link works once, for ${InviteDays} days.${left && left > 0 ? ` You have ${left} left.` : ""}`;
  const items = q.data?.items ?? [];
  return (
    <>
      <Field label="Invites" hint={hint}>
        <Button variant="outline" onClick={() => create.mutate()} disabled={left === 0 || create.isPending}>
          {create.isPending && <Spinner />}
          Invite someone
        </Button>
      </Field>
      {fresh?.url && <NewLink url={fresh.url} />}
      {items.length > 0 && (
        <ul aria-label="Your invites" className="-mt-1 divide-y divide-line rounded-[10px] border border-line">
          {items.map((inv) => (
            <li key={inv.id} className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
              <InviteStatus inv={inv} />
              {inv.status === "open" && (
                <Button
                  size="sm"
                  variant="quiet"
                  className="-mr-1.5 ml-auto"
                  onClick={() => revoke.mutate(inv.id)}
                  disabled={revoke.isPending && revoke.variables === inv.id}
                >
                  Withdraw
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

export function InviteStatus({ inv }: { inv: Invite }) {
  switch (inv.status) {
    case "used":
      return (
        <span className="text-fg">
          Used by <span className="font-semibold">{inv.usedBy}</span>
          <span className="ml-2 font-mono text-meta text-faint">{shortAgo(inv.usedAt ?? inv.createdAt)}</span>
        </span>
      );
    case "open":
      return (
        <span className="text-fg">
          Not used yet <span className="text-muted">· expires {inFuture(inv.expiresAt)}</span>
        </span>
      );
    case "revoked":
      return <span className="text-muted">Withdrawn</span>;
    default:
      return <span className="text-muted">Expired unused</span>;
  }
}

/** The link just made: shown once, since the pod keeps only its hash. */
export function NewLink({
  url,
  label = "Invite link",
  note = "Send this link to the person you're inviting. It's shown only now.",
}: {
  url: string;
  label?: string;
  note?: string;
}) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast.error("Couldn't copy. Select the link and copy it instead.");
    }
  };
  return (
    <div className="-mt-1 rounded-[10px] border border-accent/50 bg-accent/5 p-3.5">
      <p className="text-small text-muted">{note}</p>
      <div className="mt-2.5 flex items-center gap-2">
        <input
          readOnly
          value={url}
          aria-label={label}
          onFocus={(e) => e.currentTarget.select()}
          className="h-10 min-w-0 flex-1 rounded-[8px] border border-line-strong bg-surface px-3 font-mono text-small text-fg outline-none focus:border-accent/70 pointer-coarse:text-read"
        />
        <Button variant="primary" onClick={copy} className={cn("shrink-0", copied && "brightness-95")}>
          {copied ? <Check className="size-4" strokeWidth={2.5} /> : <Copy className="size-4" strokeWidth={2} />}
          {copied ? "Copied" : "Copy"}
        </Button>
        <span role="status" className="sr-only">
          {copied ? `${label} copied` : ""}
        </span>
      </div>
    </div>
  );
}

function PasswordDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const m = useMutation({
    mutationFn: changePassword,
    onSuccess: () => {
      onOpenChange(false);
      setCurrent("");
      setNext("");
      toast.success("Password changed. You're signed out everywhere else.");
    },
  });
  const { message, fields } = formErrors(m.error);
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o);
        if (!o) m.reset();
      }}
      title="Change password"
      className="w-[min(440px,calc(100vw-24px))]"
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate({ current, new: next });
        }}
        className="flex flex-col gap-5 p-6"
      >
        <h2 className="text-title font-semibold text-fg">Change password</h2>
        <TextField
          label="Current password"
          type="password"
          value={current}
          onChange={setCurrent}
          autoComplete="current-password"
          autoFocus
          error={fields.current}
        />
        <TextField
          label="New password"
          type="password"
          value={next}
          onChange={setNext}
          autoComplete="new-password"
          error={fields.new}
          hint="At least 10 characters."
        />
        <FormError>{message}</FormError>
        <div className="flex justify-end gap-2">
          <Button variant="quiet" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={m.isPending || !current || !next}>
            {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
            Change password
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
