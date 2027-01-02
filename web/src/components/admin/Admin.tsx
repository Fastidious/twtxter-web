import { type UseQueryResult, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Ban, Check, Ellipsis, KeyRound, RotateCcw, Shield, ShieldOff, Ticket, Trash2, X } from "lucide-react";
import { Fragment, type ReactNode, useEffect, useId, useState } from "react";
import { toast } from "sonner";
import { formErrors } from "@/api/account";
import {
  addPodDomain,
  adminArchivesQuery,
  adminCertsQuery,
  adminDomainsQuery,
  adminHookQuery,
  adminInvitesQuery,
  adminStatsQuery,
  adminUsersQuery,
  changeUser,
  deleteUser,
  failingFeedsQuery,
  makeResetLink,
  removeDomain,
  setArchives,
  setOpenReading,
  setPodDescription,
  setWordmark,
  verifyDomain,
  withdrawAnyInvite,
} from "@/api/admin";
import { sessionQuery } from "@/api/queries";
import type { AdminDomain, AdminUser, AdminUserChange, ArchiveSettings, HookRun, Session } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { fullTime, shortAgo } from "@/lib/time";
import { FormError, TextField } from "../auth/AuthPage";
import { InviteStatus, NewLink } from "../settings/Account";
import { Field, ruled } from "../settings/Field";
import { Avatar } from "../twt/Avatar";
import { Button, Confirm, Dialog, Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger, Spinner, Switch } from "../ui/primitives";
import { CertReview } from "./CertReview";
import { CheckNow } from "./CheckNow";

/** The admin page's sections: the pod's numbers, people, invites, feeds, domains and hook. */

const count = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString()} ${n === 1 ? one : many}`;

function bytes(n: number): string {
  const units = ["bytes", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${i > 0 && v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}

/** "40 seconds", "12 minutes", "5 hours", "3 days". */
function span(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60) return count(Math.max(1, s), "second");
  const m = Math.round(s / 60);
  if (m < 60) return count(m, "minute");
  const h = Math.floor(m / 60);
  return h < 48 ? count(h, "hour") : count(Math.floor(h / 24), "day");
}

const refresh = (qc: ReturnType<typeof useQueryClient>) => {
  for (const key of ["admin", "counts", "invites", "session"]) void qc.invalidateQueries({ queryKey: [key] });
};

/** Alone in its section, a list is the panel: it has no box of its own. */
function List({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul
      aria-label={label}
      className="divide-y divide-line rounded-card border border-line sm:only:-m-5 sm:only:border-0 sm:only:[&>li]:px-5"
    >
      {children}
    </ul>
  );
}

function Note({ children }: { children: ReactNode }) {
  return <p className="text-small text-muted">{children}</p>;
}

/** Loading, or failed to: the same height as a line of the list. */
function Pending({ q }: { q: UseQueryResult }) {
  if (!q.isError) {
    return (
      <div className="flex h-12 items-center">
        <Spinner />
      </div>
    );
  }
  return (
    <p className="flex h-12 items-center gap-2 text-small text-muted">
      Couldn't load this.
      <Button size="sm" variant="link" onClick={() => void q.refetch()}>
        Try again
      </Button>
    </p>
  );
}

function Tag({ children, warn }: { children: ReactNode; warn?: boolean }) {
  return (
    <span
      className={cn(
        "shrink-0 rounded-mark border px-1.5 text-[11.5px] leading-[18px] font-medium",
        warn ? "border-warn/50 text-warn" : "border-line-strong text-muted",
      )}
    >
      {children}
    </span>
  );
}

// The pod's numbers.

export function PodOverview() {
  const q = useQuery(adminStatsQuery());
  const s = q.data;
  if (!s) return <Pending q={q} />;
  const rows: [string, ReactNode][] = [
    [
      "People",
      <>
        {count(s.people, "person", "people")}, {count(s.admins, "admin")}
        {s.disabled > 0 && `, ${s.disabled} disabled`}
        {s.openInvites > 0 && `, ${count(s.openInvites, "invite")} open`}
      </>,
    ],
    [
      "Feeds",
      <>
        {count(s.feeds, "feed")} fetched, at most every {span(s.syncMs)}
        {s.failing > 0 && <span className="text-warn">, {s.failing} failing</span>}
      </>,
    ],
    ["Twts", `${s.twts.toLocaleString()}, ${s.localTwts.toLocaleString()} written here`],
    ["On disk", `${bytes(s.databaseBytes)} database, ${bytes(s.mediaBytes)} feeds and uploads, ${bytes(s.cacheBytes)} image cache`],
    ["Running", `${s.version}, for ${span(Date.now() - s.startedAt)}`],
  ];
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5 text-small">
      {rows.map(([k, v]) => (
        <Fragment key={k}>
          <dt className="text-muted">{k}</dt>
          <dd className="text-fg tabular-nums">{v}</dd>
        </Fragment>
      ))}
    </dl>
  );
}

/** The word at the top of every page, beside the blinking block. */
export function WordmarkField() {
  const qc = useQueryClient();
  const saved = useQuery(sessionQuery()).data?.pod.wordmark ?? "";
  const [text, setText] = useState(saved);
  useEffect(() => setText(saved), [saved]);
  const m = useMutation({
    mutationFn: () => setWordmark(text),
    onSuccess: (p) => {
      qc.setQueryData<Session>(["session"], (s) => (s ? { ...s, pod: p } : s));
      setText(p.wordmark);
      toast(p.wordmark ? "Wordmark saved" : "Wordmark back to twtxter");
    },
  });
  const { message, fields } = formErrors(m.error);
  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        m.mutate();
      }}
      className={cn("flex flex-col gap-3", ruled)}
    >
      <TextField
        label="Wordmark"
        value={text}
        onChange={setText}
        verbatim
        maxLength={16}
        placeholder="twtxter"
        autoComplete="off"
        hint="The word at the top of every page, before the blinking block. Up to 16 characters; empty for twtxter."
        error={fields.wordmark ?? message}
      />
      <div className="flex justify-end">
        <Button type="submit" variant="primary" disabled={text.trim() === saved || m.isPending}>
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Save wordmark
        </Button>
      </div>
    </form>
  );
}

/** The pod's description, which links to its pages unfurl with. */
export function PodDescription() {
  const qc = useQueryClient();
  const id = useId();
  const saved = useQuery(sessionQuery()).data?.pod.description ?? "";
  const [text, setText] = useState(saved);
  useEffect(() => setText(saved), [saved]);
  const m = useMutation({
    mutationFn: () => setPodDescription(text),
    onSuccess: (p) => {
      qc.setQueryData<Session>(["session"], (s) => (s ? { ...s, pod: p } : s));
      toast(p.description ? "Description saved" : "Description removed");
    },
  });
  const { message, fields } = formErrors(m.error);
  const error = fields.description ?? message;
  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        m.mutate();
      }}
      className={cn("flex flex-col gap-2", ruled)}
    >
      <label htmlFor={id} className="font-medium text-fg">
        Description
      </label>
      <p id={`${id}-hint`} className="-mt-1.5 text-small text-muted">
        A line about the pod. A link to its home page shows it in chat apps and link cards.
      </p>
      <textarea
        id={id}
        value={text}
        maxLength={300}
        rows={2}
        onChange={(e) => setText(e.target.value)}
        placeholder="Who it's for, and what people write here"
        aria-describedby={`${id}-hint`}
        aria-invalid={error ? true : undefined}
        className={cn(
          "w-full resize-none rounded-card border bg-canvas px-3.5 py-2.5 text-read text-fg outline-none placeholder:text-faint focus:border-accent/70",
          error ? "border-error" : "border-line-strong",
        )}
      />
      <FormError>{error}</FormError>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" disabled={text.trim() === saved || m.isPending}>
          {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Save description
        </Button>
      </div>
    </form>
  );
}

/** The switch that opens the pod to readers, signed out. */
export function OpenReading() {
  const qc = useQueryClient();
  const pod = useQuery(sessionQuery()).data?.pod;
  const m = useMutation({
    mutationFn: setOpenReading,
    onSuccess: (p) => qc.setQueryData<Session>(["session"], (s) => (s ? { ...s, pod: p } : s)),
    onError: () => toast.error("Couldn't change it. Try again."),
  });
  const on = m.isPending ? !!m.variables : !!pod?.openReading;
  return (
    <Field
      label="Anyone can read"
      hint="Signed out, people can read the pod's twts, conversations and profiles. Search engines are asked to index only profiles and twt pages."
    >
      <Switch checked={on} disabled={!pod || m.isPending} onChange={(v) => m.mutate(v)} label="Anyone can read the pod signed out" />
    </Field>
  );
}

/** When the pod moves the oldest twts of a long feed into an archive: a switch, and the two numbers. */
export function Archives() {
  const q = useQuery(adminArchivesQuery());
  if (!q.data) return <Pending q={q} />;
  return <ArchivesForm saved={q.data} />;
}

const digits = (s: string) => s.replace(/\D/g, "");

function ArchivesForm({ saved }: { saved: ArchiveSettings }) {
  const qc = useQueryClient();
  const [past, setPast] = useState(String(saved.past));
  const [keep, setKeep] = useState(String(saved.keep));
  useEffect(() => {
    setPast(String(saved.past));
    setKeep(String(saved.keep));
  }, [saved.past, saved.keep]);
  const done = (a: ArchiveSettings) => qc.setQueryData(["admin", "archives"], a);
  // The switch keeps the saved numbers, not those being typed.
  const turn = useMutation({
    mutationFn: (on: boolean) => setArchives({ ...saved, on }),
    onSuccess: done,
    onError: () => toast.error("Couldn't change it. Try again."),
  });
  const m = useMutation({
    mutationFn: () => setArchives({ on: saved.on, past: Number(past), keep: Number(keep) }),
    onSuccess: (a) => {
      done(a);
      toast("Archive limits saved");
    },
  });
  const { message, fields } = formErrors(m.error);
  const on = turn.isPending ? turn.variables : saved.on;
  const same = Number(past) === saved.past && Number(keep) === saved.keep;
  return (
    <>
      <Field
        label="Archive long feeds"
        hint="A post that takes someone's feed past the limit moves its oldest twts into a file beside it. They stay readable here and everywhere else, but can't be edited or deleted any more."
      >
        <Switch checked={on} disabled={turn.isPending || m.isPending} onChange={(v) => turn.mutate(v)} label="Archive long feeds" />
      </Field>
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate();
        }}
        className="flex flex-col gap-2"
      >
        <fieldset disabled={!on} className="grid grid-cols-2 items-start gap-4 disabled:opacity-50">
          <TextField
            label="Archive past"
            hint="twts in the feed"
            inputMode="numeric"
            maxLength={7}
            value={past}
            onChange={(v) => setPast(digits(v))}
            error={fields.past}
          />
          <TextField
            label="Keep the newest"
            hint="twts"
            inputMode="numeric"
            maxLength={7}
            value={keep}
            onChange={(v) => setKeep(digits(v))}
            error={fields.keep}
          />
        </fieldset>
        <FormError>{fields.past || fields.keep ? undefined : message}</FormError>
        <div className="flex justify-end">
          <Button type="submit" variant="primary" disabled={!on || same || m.isPending || turn.isPending}>
            {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
            Save limits
          </Button>
        </div>
      </form>
    </>
  );
}

// Certificates.

export function WaitingCerts() {
  const q = useQuery(adminCertsQuery());
  if (!q.data) return <Pending q={q} />;
  if (q.data.length === 0) {
    return (
      <Note>None waits for review. When a Gemini server presents a new certificate, its feeds pause until an admin decides here.</Note>
    );
  }
  return (
    <div className="flex flex-col gap-3">
      {q.data.map((r) => (
        <CertReview key={r.server} review={r} framed />
      ))}
    </div>
  );
}

// People.

export function People({ me }: { me: number }) {
  const qc = useQueryClient();
  const q = useQuery(adminUsersQuery());
  const [quotaFor, setQuotaFor] = useState<AdminUser | null>(null);
  const [disabling, setDisabling] = useState<AdminUser | null>(null);
  const [deleting, setDeleting] = useState<AdminUser | null>(null);
  const [reset, setReset] = useState<{ nick: string; url: string } | null>(null);
  const change = useMutation({
    mutationFn: ({ id, c }: { id: number; c: AdminUserChange; nick: string }) => changeUser(id, c),
    onSuccess: (u, { c }) => {
      setDisabling(null);
      toast(
        c.admin !== undefined
          ? u.isAdmin
            ? `${u.nick} is an admin now`
            : `${u.nick} is no longer an admin`
          : u.disabled
            ? `${u.nick} is disabled`
            : `${u.nick} can sign in again`,
      );
      refresh(qc);
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't change the account. Try again."),
  });
  const remove = useMutation({
    mutationFn: (u: AdminUser) => deleteUser(u.id),
    onSuccess: (_, u) => {
      setDeleting(null);
      toast(`${u.nick}'s account is deleted`);
      void qc.invalidateQueries(); // their feed may show anywhere
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't delete the account. Try again."),
  });
  const link = useMutation({
    mutationFn: (u: AdminUser) => makeResetLink(u.id),
    onSuccess: (l, u) => setReset({ nick: u.nick, url: l.url }),
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't make a link. Try again."),
  });
  if (!q.data) return <Pending q={q} />;
  return (
    <>
      <List label="People on the pod">
        {q.data.map((u) => {
          const self = u.id === me;
          return (
            <li key={u.id} className="flex items-center gap-3 px-3.5 py-2.5">
              <span className={cn("shrink-0", u.disabled && "opacity-50 grayscale")}>
                <Avatar feed={u.feed} size={36} />
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-center gap-2">
                  <Link
                    to="/f/$feedId"
                    params={{ feedId: String(u.feed.id) }}
                    className={cn(
                      "-mx-[3px] -my-[5px] truncate px-[3px] py-[5px] font-semibold hover:underline",
                      u.disabled ? "text-muted" : "text-fg",
                    )}
                  >
                    {u.nick}
                  </Link>
                  {self && <span className="text-meta text-faint">you</span>}
                  {u.isAdmin && <Tag>admin</Tag>}
                  {u.disabled && <Tag warn>disabled</Tag>}
                </div>
                <div className="flex flex-wrap gap-x-2.5 font-mono text-meta text-faint">
                  <span>{count(u.twts, "twt")}</span>
                  <span>follows {u.following}</span>
                  {u.seenAt ? <span>seen {shortAgo(u.seenAt)}</span> : <span>signed out</span>}
                  <span>
                    joined {shortAgo(u.createdAt)}
                    {u.invitedBy && ` via ${u.invitedBy}`}
                  </span>
                  {u.passkeys > 0 && <span>{count(u.passkeys, "passkey")}</span>}
                  {!u.isAdmin && u.inviteQuota > 0 && <span>{count(u.inviteQuota, "invite")} left</span>}
                </div>
              </div>
              <Menu>
                <MenuTrigger asChild>
                  <button
                    type="button"
                    aria-label={`Manage ${u.nick}`}
                    className="tap -mr-1.5 flex size-8 shrink-0 items-center justify-center rounded-full text-faint hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2"
                  >
                    <Ellipsis className="size-[18px]" strokeWidth={2} />
                  </button>
                </MenuTrigger>
                <MenuContent>
                  <MenuItem
                    icon={u.isAdmin ? <ShieldOff /> : <Shield />}
                    disabled={self || (u.disabled && !u.isAdmin)}
                    onSelect={() => change.mutate({ id: u.id, c: { admin: !u.isAdmin }, nick: u.nick })}
                  >
                    {u.isAdmin ? "Remove as admin" : "Make admin"}
                  </MenuItem>
                  <MenuItem icon={<Ticket />} disabled={u.isAdmin} onSelect={() => setQuotaFor(u)}>
                    Invites they may send…
                  </MenuItem>
                  <MenuItem icon={<KeyRound />} disabled={u.disabled} onSelect={() => link.mutate(u)}>
                    Make a password reset link
                  </MenuItem>
                  <MenuSeparator />
                  {u.disabled ? (
                    <>
                      <MenuItem icon={<RotateCcw />} onSelect={() => change.mutate({ id: u.id, c: { disabled: false }, nick: u.nick })}>
                        Enable the account
                      </MenuItem>
                      <MenuItem icon={<Trash2 />} danger onSelect={() => setDeleting(u)}>
                        Delete the account…
                      </MenuItem>
                    </>
                  ) : (
                    <MenuItem icon={<Ban />} danger disabled={self} onSelect={() => setDisabling(u)}>
                      Disable the account…
                    </MenuItem>
                  )}
                </MenuContent>
              </Menu>
            </li>
          );
        })}
      </List>
      {quotaFor && <QuotaDialog key={quotaFor.id} user={quotaFor} onClose={() => setQuotaFor(null)} />}
      <Confirm
        open={!!disabling}
        onClose={() => setDisabling(null)}
        title={`Disable ${disabling?.nick ?? ""}?`}
        action="Disable"
        pending={change.isPending}
        onConfirm={() => disabling && change.mutate({ id: disabling.id, c: { disabled: true }, nick: disabling.nick })}
      >
        They're signed out everywhere, and can't sign in until you enable the account again. Their feed stays online with everything they
        wrote. Once it's disabled, you can also delete the account.
      </Confirm>
      <Confirm
        open={!!deleting}
        onClose={() => setDeleting(null)}
        title={`Delete ${deleting?.nick ?? ""}?`}
        action="Delete"
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
      >
        This can't be undone. Their feed goes, with its {count(deleting?.twts ?? 0, "twt")}, avatar and uploads, and so do their domains and
        invites; people here who follow them stop. The nick {deleting?.nick} is free again: whoever takes it starts with an empty feed at
        the same address, which followers elsewhere keep fetching until they unfollow.
      </Confirm>
      <Dialog
        open={!!reset}
        onOpenChange={(o) => !o && setReset(null)}
        title="Password reset link"
        className="w-[min(520px,calc(100vw-24px))]"
      >
        <div className="flex flex-col gap-4 p-6">
          <h2 className="text-title font-semibold text-fg">A new password for {reset?.nick}</h2>
          {reset && (
            <NewLink
              url={reset.url}
              label="Reset link"
              note={`Send this to ${reset.nick}. It works once, for a day, and signs them out everywhere when used. It's shown only now.`}
            />
          )}
          <div className="flex justify-end">
            <Button variant="quiet" onClick={() => setReset(null)}>
              Done
            </Button>
          </div>
        </div>
      </Dialog>
    </>
  );
}

function QuotaDialog({ user, onClose }: { user: AdminUser; onClose: () => void }) {
  const qc = useQueryClient();
  const [n, setN] = useState(String(user.inviteQuota));
  const m = useMutation({
    mutationFn: () => changeUser(user.id, { inviteQuota: Number(n) }),
    onSuccess: (u) => {
      toast(u.inviteQuota ? `${u.nick} may invite ${count(u.inviteQuota, "more person", "more people")}` : `${u.nick} may invite no one`);
      refresh(qc);
      onClose();
    },
  });
  const { message, fields } = formErrors(m.error);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={`Invites for ${user.nick}`} className="w-[min(420px,calc(100vw-24px))]">
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate();
        }}
        className="flex flex-col gap-5 p-6"
      >
        <h2 className="text-title font-semibold text-fg">Invites for {user.nick}</h2>
        <TextField
          label="Invites left"
          type="number"
          inputMode="numeric"
          min={0}
          max={1000}
          value={n}
          onChange={setN}
          autoFocus
          error={fields.inviteQuota}
          hint="How many more people they may invite. Each link they make uses one, and a withdrawn link gives it back."
        />
        <FormError>{message}</FormError>
        <div className="flex justify-end gap-2">
          <Button variant="quiet" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={m.isPending || n.trim() === ""}>
            {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
            Save
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

// Invites.

const shownInvites = 50;

export function PodInvites() {
  const qc = useQueryClient();
  const q = useQuery(adminInvitesQuery());
  const withdraw = useMutation({
    mutationFn: withdrawAnyInvite,
    onSuccess: () => refresh(qc),
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't withdraw it."),
  });
  if (!q.data) return <Pending q={q} />;
  if (q.data.length === 0) return <Note>No invites yet. Anyone with invites left makes them in Settings.</Note>;
  return (
    <>
      <List label="Invites on the pod">
        {q.data.slice(0, shownInvites).map((inv) => (
          <li key={inv.id} className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
            <span className="min-w-0 flex-1">
              <span className="font-mono text-meta text-faint">{inv.by}</span>
              <span className="ml-2">
                <InviteStatus inv={inv} />
              </span>
            </span>
            {inv.status === "open" && (
              <Button
                size="sm"
                variant="quiet"
                className="-mr-1.5"
                onClick={() => withdraw.mutate(inv.id)}
                disabled={withdraw.isPending && withdraw.variables === inv.id}
              >
                Withdraw
              </Button>
            )}
          </li>
        ))}
      </List>
      {q.data.length > shownInvites && <Note>And {count(q.data.length - shownInvites, "older one")}.</Note>}
    </>
  );
}

// Feeds failing.

const trouble: Record<string, string> = { gone: "gone", cert_changed: "certificate changed" };

export function FailingFeeds() {
  const q = useQuery(failingFeedsQuery());
  if (!q.data) return <Pending q={q} />;
  if (q.data.length === 0) return <Note>Every feed people read was fetched fine last time.</Note>;
  return (
    <List label="Failing feeds">
      {q.data.map((f) => (
        <li key={f.id} className="flex items-start gap-3 px-3.5 py-2.5 text-small">
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-baseline gap-2">
              <Link
                to="/f/$feedId"
                params={{ feedId: String(f.id) }}
                className="-mx-1.5 -my-1.5 truncate px-1.5 py-1.5 font-semibold text-fg hover:underline"
              >
                {f.nick || new URL(f.url).host}
              </Link>
              <span className="shrink-0 font-mono text-meta text-warn">
                {trouble[f.status] ?? `failed ${f.failures === 1 ? "once" : `${f.failures} times`}`}
              </span>
            </div>
            <div className="truncate font-mono text-meta text-faint">{f.url}</div>
            {f.error && <p className="mt-0.5 line-clamp-2 text-meta text-muted [overflow-wrap:anywhere]">{f.error}</p>}
          </div>
          <span className="shrink-0 pt-0.5 text-meta text-faint">{count(f.readers, "reader")}</span>
          {f.status === "cert_changed" ? (
            <span aria-hidden className="-my-1.5 -mr-1.5 size-8 shrink-0" />
          ) : (
            <CheckNow id={f.id} nick={f.nick || new URL(f.url).host} className="-mr-1.5" />
          )}
        </li>
      ))}
    </List>
  );
}

// Domains.

export function Domains() {
  const qc = useQueryClient();
  const q = useQuery(adminDomainsQuery());
  const [removing, setRemoving] = useState<AdminDomain | null>(null);
  const verify = useMutation({
    mutationFn: verifyDomain,
    onSuccess: (d) => {
      toast(`${d.host} is verified`);
      refresh(qc);
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't verify it. Try again."),
  });
  const remove = useMutation({
    mutationFn: removeDomain,
    onSuccess: (_d, host) => {
      setRemoving(null);
      toast(`${host} removed`);
      refresh(qc);
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't remove it. Try again."),
  });
  const [adding, setAdding] = useState(false);
  if (!q.data) return <Pending q={q} />;
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="min-w-0 flex-1">
          <Note>A pod domain serves the feed of everyone who chooses it in Settings, at /~nick/twtxt.txt.</Note>
        </div>
        <Button variant="outline" onClick={() => setAdding(true)}>
          Add pod domain
        </Button>
      </div>
      {q.data.length === 0 && <Note>No custom domains yet.</Note>}
      {q.data.length > 0 && (
        <List label="Custom domains">
          {q.data.map((d) => (
            <li key={d.host} className="flex min-h-12 items-center gap-2 px-3.5 py-2 text-small">
              <div className="min-w-0 flex-1">
                <div className="truncate font-mono text-fg">{d.host}</div>
                <div className="text-meta text-faint">
                  {d.pod
                    ? `Pod domain, ${d.users ? `used by ${count(d.users, "person", "people")}` : "used by nobody yet"}`
                    : `${d.owner}'s feed, ${d.verifiedAt ? `verified ${shortAgo(d.verifiedAt)}` : "waiting for its TXT record. Verify skips the record, if you know it's theirs."}`}
                </div>
              </div>
              {!d.pod && !d.verifiedAt && (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => verify.mutate(d.host)}
                  disabled={verify.isPending && verify.variables === d.host}
                >
                  Verify
                </Button>
              )}
              <Button size="sm" variant="quiet" className="-mr-1.5" onClick={() => setRemoving(d)}>
                Remove
              </Button>
            </li>
          ))}
        </List>
      )}
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title={`Remove ${removing?.host ?? ""}?`}
        action="Remove"
        pending={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing.host)}
      >
        {removing?.pod
          ? removing.users
            ? `The feeds of the ${count(removing.users, "person", "people")} using it stop answering there, and stop listing it as an address. Anyone following them by it loses them until they follow another address.`
            : "Nobody uses it yet, so no feed changes."
          : `${removing?.owner}'s feed stops answering there, and stops listing it as an address. Anyone following it by that address loses it until they follow the pod's.`}
      </Confirm>
      <AddPodDomain open={adding} onOpenChange={setAdding} />
    </>
  );
}

function AddPodDomain({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient();
  const [host, setHost] = useState("");
  const m = useMutation({
    mutationFn: () => addPodDomain(host),
    onSuccess: (d) => {
      toast(`${d.host} added`);
      refresh(qc);
      onOpenChange(false);
      setHost("");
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
      title="Add a pod domain"
      className="w-[min(480px,calc(100vw-24px))]"
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate();
        }}
        className="flex flex-col gap-5 p-6"
      >
        <h2 className="text-title font-semibold text-fg">Add a pod domain</h2>
        <TextField
          label="Domain"
          value={host}
          onChange={setHost}
          placeholder="example.com"
          autoFocus
          error={fields.host}
          inputMode="url"
          verbatim
          hint="Point it at the pod first. Everyone here can then serve their feed there, at /~nick/twtxt.txt."
        />
        <FormError>{message}</FormError>
        <div className="flex justify-end gap-2">
          <Button variant="quiet" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={m.isPending || !host.trim()}>
            {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
            Add domain
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

// The publish hook.

const shownRuns = 20;

export function Hook() {
  const q = useQuery(adminHookQuery());
  const [open, setOpen] = useState<HookRun | null>(null);
  const h = q.data;
  if (!h) return <Pending q={q} />;
  return (
    <>
      {h.command ? (
        <div>
          <Note>Runs after each change to someone's feed, for at most {span(h.timeoutMs)}.</Note>
          <code className="mt-2 block overflow-x-auto rounded-card border border-line bg-canvas px-3 py-2 font-mono text-meta whitespace-pre text-fg">
            {h.command}
          </code>
        </div>
      ) : (
        <Note>
          No publish hook. Set <code className="font-mono text-fg">hook</code> under <code className="font-mono text-fg">[publish]</code> in
          the pod's config to copy each feed elsewhere after it changes.
        </Note>
      )}
      {h.runs.length > 0 ? (
        <List label="Latest runs">
          {h.runs.slice(0, shownRuns).map((r) => (
            <li key={r.id}>
              <button
                type="button"
                onClick={() => setOpen(r)}
                className="flex min-h-11 w-full items-center gap-3 px-3.5 py-2 text-left text-small hover:bg-surface-2"
              >
                {r.ok ? (
                  <Check className="size-4 shrink-0 text-muted" strokeWidth={2.25} aria-label="Ran" />
                ) : (
                  <X className="size-4 shrink-0 text-error" strokeWidth={2.25} aria-label="Failed" />
                )}
                <span className="min-w-0 flex-1 truncate">
                  <span className="font-semibold text-fg">{r.nick}</span> <span className="text-muted">{r.action}</span>
                </span>
                <span className="shrink-0 font-mono text-meta text-faint">
                  {r.durationMs.toLocaleString()} ms, {shortAgo(r.startedAt)}
                </span>
              </button>
            </li>
          ))}
        </List>
      ) : (
        h.command && <Note>It hasn't run yet.</Note>
      )}
      <Dialog open={!!open} onOpenChange={(o) => !o && setOpen(null)} title="Hook run" className="w-[min(680px,calc(100vw-24px))]">
        {open && (
          <div className="flex flex-col gap-3 p-6">
            <h2 className="text-title font-semibold text-fg">
              {open.ok ? "Ran" : "Failed"} for {open.nick}
            </h2>
            <p className="text-small text-muted">
              {open.action}, {fullTime(open.startedAt)}, {open.durationMs.toLocaleString()} ms
            </p>
            <pre
              // biome-ignore lint/a11y/noNoninteractiveTabindex: it scrolls, and the keyboard has to reach it for that
              tabIndex={0}
              role="group"
              aria-label="Output"
              className="max-h-[50vh] overflow-auto rounded-card border border-line bg-canvas px-3 py-2 font-mono text-[12.5px] leading-[1.6] whitespace-pre-wrap text-fg [overflow-wrap:anywhere]"
            >
              {open.output || "No output."}
            </pre>
            <div className="flex justify-end">
              <Button variant="quiet" onClick={() => setOpen(null)}>
                Close
              </Button>
            </div>
          </div>
        )}
      </Dialog>
    </>
  );
}
