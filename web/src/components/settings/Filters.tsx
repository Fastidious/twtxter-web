import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { formErrors } from "@/api/account";
import { useMute } from "@/api/actions";
import { addFilter, deleteFilter, filtersQuery, mutesQuery, useMuteThread } from "@/api/reading";
import type { Filter } from "@/api/types.gen";
import { Author } from "../twt/Author";
import { Avatar } from "../twt/Avatar";
import { Button, Segmented, Spinner } from "../ui/primitives";
import { Field, ruled } from "./Field";

/** Filters: twts by others that match a word or a pattern, hidden or dimmed. */
export function FilterSettings() {
  const q = useQuery(filtersQuery());
  const items = q.data ?? [];
  return (
    <>
      <Field
        label="Filters"
        hint="Hide or dim twts by others that contain a word, or match a regular expression. Your own twts are never filtered."
      >
        {null}
      </Field>
      <AddFilter />
      {items.length > 0 && (
        <ul aria-label="Your filters" className="-mt-1 divide-y divide-line rounded-card border border-line">
          {items.map((f) => (
            <FilterRow key={f.id} f={f} />
          ))}
        </ul>
      )}
    </>
  );
}

function AddFilter() {
  const qc = useQueryClient();
  const [kind, setKind] = useState<"keyword" | "regex">("keyword");
  const [action, setAction] = useState<"hide" | "dim">("hide");
  const [value, setValue] = useState("");
  const m = useMutation({
    mutationFn: addFilter,
    onSuccess: (f) => {
      setValue("");
      // What it hides or dims changes in every list, thread and count.
      void qc.invalidateQueries();
      toast(f.action === "hide" ? "Filter added. Matching twts are hidden." : "Filter added. Matching twts are dimmed.");
    },
  });
  const { message, fields } = formErrors(m.error);
  const error = fields.value ?? message;
  return (
    <form
      noValidate
      aria-label="Add a filter"
      onSubmit={(e) => {
        e.preventDefault();
        m.mutate({ kind, value, action });
      }}
      className="flex flex-col gap-2.5"
    >
      <input
        id="filter-value"
        aria-label={kind === "keyword" ? "Word or phrase to filter" : "Regular expression to filter"}
        aria-invalid={!!error}
        aria-describedby={error ? "filter-error" : undefined}
        value={value}
        onChange={(e) => {
          setValue(e.target.value);
          if (m.error) m.reset();
        }}
        placeholder={kind === "keyword" ? "A word or phrase, in any case" : "A regular expression, such as (?i)\\bcrypto\\b"}
        spellCheck={kind === "keyword"}
        className={
          "h-10 w-full min-w-0 rounded-card border border-line-strong bg-canvas px-3 text-read text-fg outline-none placeholder:text-faint focus:border-accent/70 aria-invalid:border-error " +
          (kind === "regex" ? "font-mono text-small pointer-coarse:text-read" : "")
        }
      />
      <p id="filter-error" className="min-h-5 text-small text-error" aria-live="polite">
        {error}
      </p>
      <div className="-mt-2 flex flex-wrap items-center gap-2">
        <Segmented
          label="Match"
          value={kind}
          onChange={(v) => {
            setKind(v);
            m.reset();
          }}
          options={[
            { value: "keyword", label: "Word" },
            { value: "regex", label: "Pattern" },
          ]}
        />
        <Segmented
          label="Then"
          value={action}
          onChange={setAction}
          options={[
            { value: "hide", label: "Hide" },
            { value: "dim", label: "Dim" },
          ]}
        />
        <Button type="submit" variant="outline" className="ml-auto" disabled={!value.trim() || m.isPending}>
          Add filter
        </Button>
      </div>
    </form>
  );
}

function FilterRow({ f }: { f: Filter }) {
  const qc = useQueryClient();
  const remove = useMutation({
    mutationFn: () => deleteFilter(f.id),
    onSuccess: () => void qc.invalidateQueries(),
    onError: () => toast.error("Couldn't remove it. Try again."),
  });
  return (
    <li className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
      <span className={f.kind === "regex" ? "min-w-0 truncate font-mono text-fg" : "min-w-0 truncate text-fg"} title={f.value}>
        {f.kind === "regex" ? f.value : `“${f.value}”`}
      </span>
      <span className="shrink-0 text-muted">
        {f.kind === "regex" ? "Pattern" : "Word"}, {f.action === "hide" ? "hidden" : "dimmed"}
      </span>
      <Button
        size="sm"
        variant="quiet"
        className="-mr-1.5 ml-auto"
        aria-label={`Remove the filter ${f.value}`}
        onClick={() => remove.mutate()}
        disabled={remove.isPending}
      >
        Remove
      </Button>
    </li>
  );
}

/** What the viewer muted: feeds and conversations, each with a way back. */
export function MutedSettings() {
  const q = useQuery(mutesQuery());
  const mute = useMute();
  const muteThread = useMuteThread();
  if (q.isPending) return <Spinner />;
  const m = q.data ?? { feeds: [], threads: [] };
  if (!m.feeds.length && !m.threads.length) {
    return (
      <Field
        label="Muted"
        hint="Nothing yet. Mute a feed or a conversation from a twt's menu: it stays out of your lists, and brings no news."
      >
        {null}
      </Field>
    );
  }
  return (
    <>
      {m.feeds.length > 0 && (
        <div className={ruled}>
          <h3 className="mb-2 font-medium text-fg">Muted feeds</h3>
          <ul aria-label="Muted feeds" className="divide-y divide-line rounded-card border border-line">
            {m.feeds.map((f) => (
              <li key={f.id} className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
                <Avatar feed={f} size={24} />
                <Author feed={f} className="min-w-0 flex-1" />
                <Button size="sm" variant="quiet" className="-mr-1.5" onClick={() => mute.mutate({ feed: f, on: false })}>
                  Unmute
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
      {m.threads.length > 0 && (
        <div className={ruled}>
          <h3 className="mb-2 font-medium text-fg">Muted conversations</h3>
          <ul aria-label="Muted conversations" className="divide-y divide-line rounded-card border border-line">
            {m.threads.map((t) => (
              <li key={t.root} className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
                <span className="min-w-0 flex-1 truncate text-muted">
                  {t.twt ? (
                    <>
                      <span className="font-medium text-fg">{t.twt.feed.nick}</span> {t.twt.snippet}
                    </>
                  ) : (
                    <span className="font-mono">#{t.root}</span>
                  )}
                </span>
                <Button size="sm" variant="quiet" className="-mr-1.5" onClick={() => muteThread.mutate({ hash: t.root, on: false })}>
                  Unmute
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  );
}
