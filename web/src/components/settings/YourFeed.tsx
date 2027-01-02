import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Plus, X } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { formErrors } from "@/api/account";
import {
  addDomain,
  deleteAvatar,
  deleteDomain,
  domainsQuery,
  profileQuery,
  putAvatar,
  putProfile,
  setImportProgress,
  setMainDomain,
  startImport,
  startUsingDomain,
  useImportProgress,
  verifyDomain,
} from "@/api/feed";
import { sessionQuery } from "@/api/queries";
import type { Domain, ImportProgress, Link, Profile } from "@/api/types.gen";
import { IMAGE_TYPES, rejectReason } from "@/lib/attach";
import { cn } from "@/lib/cn";
import { FormError, TextField } from "../auth/AuthPage";
import { VerifiedSeal } from "../feed/ProfileLinks";
import { Avatar } from "../twt/Avatar";
import { Button, Dialog, IconButton, Spinner, Switch } from "../ui/primitives";
import { Field, ruled } from "./Field";

/** The viewer's feed: its address, profile, follows, domains and import. */
export function YourFeedSettings() {
  const q = useQuery(profileQuery());
  const p = q.data;
  return (
    <>
      <Field
        label="Address"
        hint={
          p?.canImport
            ? "Where twtxt clients follow you. It's part of every twt's hash, so it's fixed once you post. A custom domain can take its place until then."
            : "Where twtxt clients follow you. It's part of every twt's hash, so it never changes."
        }
      >
        {p ? <CopyText text={p.url} label="Feed address" /> : <Spinner />}
      </Field>
      {p && <AvatarField profile={p} />}
      {p && <ProfileForm profile={p} />}
      {p && <FollowsPublic profile={p} />}
      {p && <StampClient profile={p} />}
      <Domains />
      {p && <Import canImport={p.canImport} />}
    </>
  );
}

/** The feed's avatar: uploaded, cropped square by the pod, or none. */
function AvatarField({ profile }: { profile: Profile }) {
  const qc = useQueryClient();
  const me = useQuery(sessionQuery()).data?.user?.feed;
  const done = (p: Profile) => {
    qc.setQueryData(["profile"], p);
    // The avatar shows in the rail, on every twt and on the feed's page.
    void qc.invalidateQueries();
  };
  const set = useMutation({
    mutationFn: putAvatar,
    onSuccess: (p) => {
      done(p);
      toast("Avatar saved");
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't save that image. Try another."),
  });
  const remove = useMutation({
    mutationFn: deleteAvatar,
    onSuccess: (p) => {
      done(p);
      toast("Avatar removed");
    },
    onError: () => toast.error("Couldn't remove it. Try again."),
  });
  const busy = set.isPending || remove.isPending;
  return (
    <Field label="Avatar" hint="A square image works best: the pod crops it to its middle. It's part of your feed, for every reader.">
      <div className="flex items-center gap-3">
        {me && <Avatar feed={{ ...me, avatar: profile.avatar ?? "" }} size={48} />}
        <label
          className={cn(
            "tap inline-flex h-9 cursor-pointer items-center gap-2 rounded-full border border-line-strong px-3.5 text-small font-medium text-fg transition-colors hover:bg-surface-2 focus-within:outline-2 focus-within:outline-accent",
            busy && "pointer-events-none opacity-60",
          )}
        >
          {/* The same width uploading or not, so nothing moves. */}
          <span className="grid">
            <span className={cn("col-start-1 row-start-1", set.isPending && "invisible")}>
              {profile.avatar ? "Change" : "Upload image"}
            </span>
            <span className={cn("col-start-1 row-start-1 inline-flex items-center justify-center", !set.isPending && "invisible")}>
              <Spinner />
            </span>
          </span>
          <input
            type="file"
            accept={IMAGE_TYPES.join(",")}
            className="sr-only"
            disabled={busy}
            onChange={(e) => {
              const f = e.target.files?.[0];
              e.target.value = "";
              if (!f) return;
              const why = rejectReason(f);
              if (why) toast.error(why);
              else set.mutate(f);
            }}
          />
        </label>
        {profile.avatar && (
          <Button size="sm" variant="quiet" onClick={() => remove.mutate()} disabled={busy}>
            Remove
          </Button>
        )}
      </div>
    </Field>
  );
}

function CopyText({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast.error("Couldn't copy. Select the text and copy it instead.");
    }
  };
  return (
    <div className="flex min-w-0 max-w-full items-center gap-1.5">
      <code className="min-w-0 truncate rounded-item bg-canvas px-2 py-1 font-mono text-small text-fg" title={text}>
        {text}
      </code>
      <IconButton label={copied ? `${label} copied` : `Copy ${label.toLowerCase()}`} onClick={copy}>
        {copied ? <Check className="size-4" strokeWidth={2.5} /> : <Copy className="size-4" strokeWidth={2} />}
      </IconButton>
    </div>
  );
}

function ProfileForm({ profile }: { profile: Profile }) {
  const qc = useQueryClient();
  const [description, setDescription] = useState(profile.description);
  const nick = useQuery(sessionQuery()).data?.user?.nick;
  // What was saved, as text: a check that gives a link its seal changes
  // the profile, and mustn't undo what's being typed.
  const saved = JSON.stringify(profile.links.map(({ title, url }) => ({ title, url })));
  const [links, setLinks] = useState<Link[]>(() => JSON.parse(saved));
  useEffect(() => setDescription(profile.description), [profile.description]);
  useEffect(() => setLinks(JSON.parse(saved)), [saved]);
  const verified = new Set(profile.links.filter((l) => l.verified).map((l) => l.url));
  const save = useMutation({
    mutationFn: () => putProfile({ ...profile, description, links: links.filter((l) => l.url.trim()) }),
    onSuccess: (p) => {
      qc.setQueryData(["profile"], p);
      toast("Profile saved");
    },
  });
  const dirty = description !== profile.description || JSON.stringify(links) !== saved;
  const { message, fields } = formErrors(save.error);
  const setLink = (i: number, l: Partial<Link>) => setLinks((ls) => ls.map((x, j) => (j === i ? { ...x, ...l } : x)));
  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate();
      }}
      className={cn("flex flex-col gap-4", ruled)}
    >
      <div>
        <label htmlFor="profile-description" className="mb-1.5 block font-medium text-fg">
          Description
        </label>
        <textarea
          id="profile-description"
          value={description}
          maxLength={500}
          rows={2}
          onChange={(e) => setDescription(e.target.value)}
          placeholder="A line about you and what you post"
          className="w-full resize-none rounded-card border border-line-strong bg-canvas px-3.5 py-2.5 text-read text-fg outline-none placeholder:text-faint focus:border-accent/70"
        />
      </div>
      <fieldset className="min-w-0">
        <legend className="mb-1.5 font-medium text-fg">Links</legend>
        <div className="flex flex-col gap-2">
          {links.map((l, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: rows have no identity but their place
            <div key={i} className="flex items-center gap-2">
              <input
                aria-label={`Link ${i + 1} title`}
                value={l.title}
                placeholder="Title"
                onChange={(e) => setLink(i, { title: e.target.value })}
                className="h-10 w-[34%] min-w-0 rounded-card border border-line-strong bg-canvas px-3 text-read text-fg outline-none placeholder:text-faint focus:border-accent/70"
              />
              <div className="relative min-w-0 flex-1">
                <input
                  aria-label={`Link ${i + 1} address`}
                  value={l.url}
                  placeholder="https://"
                  inputMode="url"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  onChange={(e) => setLink(i, { url: e.target.value })}
                  className={cn(
                    "h-10 w-full min-w-0 rounded-card border border-line-strong bg-canvas px-3 font-mono text-small text-fg outline-none placeholder:text-faint focus:border-accent/70 pointer-coarse:text-read",
                    verified.has(l.url) && "pr-9",
                  )}
                />
                {verified.has(l.url) && <VerifiedSeal className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2" />}
              </div>
              <IconButton label={`Remove link ${i + 1}`} onClick={() => setLinks((ls) => ls.filter((_, j) => j !== i))}>
                <X className="size-4" />
              </IconButton>
            </div>
          ))}
        </div>
        {fields.links && <p className="mt-1.5 text-small text-error">{fields.links}</p>}
        {links.length < 12 && (
          <Button variant="quiet" size="sm" className="-ml-2 mt-1.5" onClick={() => setLinks((ls) => [...ls, { title: "", url: "" }])}>
            <Plus className="size-4" />
            Add link
          </Button>
        )}
        {nick && (
          <div className="mt-2 flex flex-col gap-1.5">
            <p className="text-small text-muted">
              To verify a link, put this in its page's head. On sites like Mastodon, add your profile's address to your account.
            </p>
            <CopyText text={`<link rel="me" href="${location.origin}/~${nick}">`} label="Tag" />
          </div>
        )}
      </fieldset>
      <FormError>{message}</FormError>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" disabled={!dirty || save.isPending}>
          {save.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
          Save profile
        </Button>
      </div>
    </form>
  );
}

function FollowsPublic({ profile }: { profile: Profile }) {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: (on: boolean) => putProfile({ ...profile, followsPublic: on }),
    onSuccess: (p) => qc.setQueryData(["profile"], p),
    onError: () => toast.error("Couldn't change it. Try again."),
  });
  const on = m.isPending ? (m.variables ?? profile.followsPublic) : profile.followsPublic;
  return (
    <Field label="Share whom you follow" hint="Lists them in your feed, and tells the feeds you follow that you're reading.">
      <Switch checked={on} onChange={(v) => m.mutate(v)} label="Share whom you follow" />
    </Field>
  );
}

function StampClient({ profile }: { profile: Profile }) {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: (on: boolean) => putProfile({ ...profile, stampClient: on }),
    onSuccess: (p) => qc.setQueryData(["profile"], p),
    onError: () => toast.error("Couldn't change it. Try again."),
  });
  const on = (m.isPending ? m.variables : profile.stampClient) ?? true;
  return (
    <Field label="Name the client in your feed" hint="Adds a # client line with this pod's software and its version.">
      <Switch checked={on} onChange={(v) => m.mutate(v)} label="Name the client in your feed" />
    </Field>
  );
}

function Domains() {
  const q = useQuery(domainsQuery());
  const [adding, setAdding] = useState(false);
  const items = q.data ?? [];
  return (
    <>
      <Field label="Custom domains" hint="Serve your feed at an address of your own, such as an existing feed's, so it keeps its hashes.">
        <Button variant="outline" onClick={() => setAdding(true)}>
          Add domain
        </Button>
      </Field>
      {items.length > 0 && (
        <ul aria-label="Your domains" className="-mt-1 divide-y divide-line rounded-card border border-line">
          {items.map((d) => (
            <DomainRow key={d.host} d={d} />
          ))}
        </ul>
      )}
      <AddDomainDialog open={adding} onOpenChange={setAdding} />
    </>
  );
}

function DomainRow({ d: initial }: { d: Domain }) {
  const qc = useQueryClient();
  const [d, setD] = useState(initial);
  useEffect(() => setD(initial), [initial]);
  const verify = useMutation({
    mutationFn: () => verifyDomain(d.host),
    onSuccess: (v) => {
      setD(v);
      if (v.verifiedAt) {
        toast(`${v.host} verified`);
        void qc.invalidateQueries({ queryKey: ["domains"] });
        void qc.invalidateQueries({ queryKey: ["profile"] });
      }
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't check it. Try again."),
  });
  const remove = useMutation({
    mutationFn: () => deleteDomain(d.host),
    // A main domain takes the feed's handle with it.
    onSuccess: () => void qc.invalidateQueries(),
    onError: () => toast.error(d.pod ? "Couldn't stop using it. Try again." : "Couldn't remove it. Try again."),
  });
  const use = useMutation({
    mutationFn: () => startUsingDomain(d.host),
    onSuccess: (items) => {
      qc.setQueryData(["domains"], items);
      void qc.invalidateQueries({ queryKey: ["profile"] });
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't start using it. Try again."),
  });
  const nick = useQuery(sessionQuery()).data?.user?.nick;
  // Serving the feed: verified, or a pod domain in use.
  const live = d.pod ? d.inUse : !!d.verifiedAt;
  const main = useMutation({
    mutationFn: (on: boolean) => setMainDomain(d.host, on),
    onSuccess: (items, on) => {
      qc.setQueryData(["domains"], items);
      // The handle shows on every twt, in the rail and on the feed's page.
      void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "domains" });
      toast(on ? `You're ${nick}@${d.host} now` : "The pod's address is your main one again");
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't change it. Try again."),
  });
  return (
    <li className="flex flex-col gap-2.5 px-3.5 py-3 text-small">
      <div className="flex min-h-8 items-center gap-3">
        <span className="min-w-0 truncate font-mono text-fg">{d.host}</span>
        <span className={cn("shrink-0", live ? "text-accent" : "text-muted")}>
          {d.main ? "Main address" : d.pod ? (d.inUse ? "In use" : "Pod domain") : d.verifiedAt ? "Verified" : "Waiting for DNS"}
        </span>
        {d.pod && !d.inUse ? (
          <Button size="sm" variant="outline" className="ml-auto" onClick={() => use.mutate()} disabled={use.isPending}>
            {use.isPending && <Spinner />}
            Use
          </Button>
        ) : (
          <Button size="sm" variant="quiet" className="-mr-1.5 ml-auto" onClick={() => remove.mutate()} disabled={remove.isPending}>
            {d.pod ? "Stop using" : "Remove"}
          </Button>
        )}
      </div>
      {d.pod && !d.inUse ? (
        <div className="flex flex-col gap-1">
          <p className="text-muted">One of the pod's domains. Use it, and your feed answers here too:</p>
          <p className="truncate font-mono text-fg" title={d.feedUrl}>
            {d.feedUrl}
          </p>
        </div>
      ) : live ? (
        <>
          <CopyText text={d.feedUrl} label="Feed address on this domain" />
          {d.switchable && (
            <div className="flex flex-col items-start gap-2">
              <p className="text-muted">
                {d.main
                  ? "Your feed's identity: twts are hashed with it. Once you post it can't change."
                  : `Make it your main address to post as ${nick}@${d.host}. Twts are hashed with it, so once you post it can't change.`}
              </p>
              <Button
                size="sm"
                variant={d.main ? "quiet" : "outline"}
                className={cn(d.main && "-ml-2")}
                onClick={() => main.mutate(!d.main)}
                disabled={main.isPending}
              >
                {main.isPending && <Spinner />}
                {d.main ? "Use the pod's address" : "Make main address"}
              </Button>
            </div>
          )}
        </>
      ) : (
        <>
          <p className="text-muted">Point the domain at this pod, then add a TXT record to prove it's yours:</p>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-1">
            <dt className="text-muted">Name</dt>
            <dd className="min-w-0">
              <CopyText text={d.recordName} label="Record name" />
            </dd>
            <dt className="text-muted">Value</dt>
            <dd className="min-w-0">
              <CopyText text={d.recordValue} label="Record value" />
            </dd>
          </dl>
          {d.error && <p className="text-error">{d.error}</p>}
          <div>
            <Button size="sm" variant="outline" onClick={() => verify.mutate()} disabled={verify.isPending}>
              {verify.isPending && <Spinner />}
              Verify
            </Button>
          </div>
        </>
      )}
    </li>
  );
}

function AddDomainDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient();
  const [host, setHost] = useState("");
  const [path, setPath] = useState("");
  const m = useMutation({
    mutationFn: addDomain,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
      onOpenChange(false);
      setHost("");
      setPath("");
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
      title="Add a custom domain"
      className="w-[min(480px,calc(100vw-24px))]"
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate({ host, path: path.trim() || undefined });
        }}
        className="flex flex-col gap-5 p-6"
      >
        <h2 className="text-title font-semibold text-fg">Add a custom domain</h2>
        <TextField
          label="Domain"
          value={host}
          onChange={setHost}
          placeholder="feed.example.com"
          autoFocus
          error={fields.host}
          inputMode="url"
          verbatim
        />
        <TextField
          label="Feed path"
          value={path}
          onChange={setPath}
          placeholder="/twtxt.txt"
          error={fields.path}
          verbatim
          hint="Where on the domain your feed lives. Moving an existing feed here? Use its path, so its twts keep their hashes."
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

const stages: Record<string, string> = {
  fetching: "Fetching the feed",
  archives: "Fetching its archives",
  following: "Following whom it follows",
  writing: "Writing your feed",
  done: "Imported",
  failed: "The import failed",
};

function progressLine(p: ImportProgress): string {
  const parts = [`${p.twts} twts`];
  if (p.archives) parts.push(`${p.archives} archive${p.archives === 1 ? "" : "s"}`);
  if (p.follows) parts.push(`${p.follows} follow${p.follows === 1 ? "" : "s"}`);
  return parts.join(", ");
}

function Import({ canImport }: { canImport: boolean }) {
  const [open, setOpen] = useState(false);
  const p = useImportProgress();
  const running = !!p && p.stage !== "done" && p.stage !== "failed";
  return (
    <>
      <Field
        label="Import a feed"
        hint={
          canImport || running
            ? "Bring the feed you had elsewhere, with its archives and follows. Its twts keep their hashes, so conversations hold together."
            : "Only before you post here: your feed already has twts."
        }
      >
        <Button variant="outline" onClick={() => setOpen(true)} disabled={!canImport && !running}>
          Import…
        </Button>
      </Field>
      <ImportDialog open={open} onOpenChange={setOpen} />
    </>
  );
}

function ImportDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [url, setUrl] = useState("");
  const p = useImportProgress();
  const m = useMutation({
    mutationFn: startImport,
    onSuccess: (first) => setImportProgress(first),
  });
  const { message, fields } = formErrors(m.error);
  const running = !!p && p.stage !== "done" && p.stage !== "failed";
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o);
        if (!o) {
          m.reset();
          if (!running) setImportProgress(null);
        }
      }}
      title="Import a feed"
      className="w-[min(480px,calc(100vw-24px))]"
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          m.mutate({ url });
        }}
        className="flex flex-col gap-5 p-6"
      >
        <h2 className="text-title font-semibold text-fg">Import a feed</h2>
        <TextField
          label="Feed URL"
          value={url}
          onChange={setUrl}
          placeholder="https://example.com/twtxt.txt"
          autoFocus
          inputMode="url"
          verbatim
          error={fields.url}
          disabled={running || p?.stage === "done"}
          hint="Its first # url stays its identity; this pod's address is added after it."
        />
        <div role="status" className="min-h-11 text-small">
          {p && (
            <>
              <div className={cn("flex items-center gap-2 font-medium", p.stage === "failed" ? "text-error" : "text-fg")}>
                {running && <Spinner />}
                {stages[p.stage] ?? p.stage}
              </div>
              <div className="mt-0.5 text-muted">{p.error || progressLine(p)}</div>
            </>
          )}
        </div>
        <FormError>{message}</FormError>
        <div className="flex justify-end gap-2">
          <Button variant="quiet" onClick={() => onOpenChange(false)}>
            {p?.stage === "done" ? "Close" : "Cancel"}
          </Button>
          {p?.stage !== "done" && (
            <Button type="submit" variant="primary" disabled={m.isPending || running || !url.trim()}>
              {m.isPending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
              Import
            </Button>
          )}
        </div>
      </form>
    </Dialog>
  );
}
