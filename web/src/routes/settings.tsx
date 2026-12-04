import { createFileRoute } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { Settings } from "@/api/types.gen";
import { PageHeader } from "@/components/layout/PageHeader";
import { Segmented, Switch } from "@/components/ui/primitives";
import { authorColor } from "@/lib/authorColor";
import { cn } from "@/lib/cn";
import { type Theme, themes, usePrefs } from "@/lib/prefs";

export const Route = createFileRoute("/settings")({ component: SettingsPage });

function SettingsPage() {
  const { settings, update, mode } = usePrefs();
  const set =
    <K extends keyof Settings>(k: K) =>
    (v: Settings[K]) =>
      update({ [k]: v } as Partial<Settings>);
  return (
    <>
      <PageHeader title="Settings" />
      <div className="px-(--gutter) pb-16">
        <Section title="Appearance">
          <div className="grid grid-cols-2 gap-3">
            {themes.map((t) => (
              <ThemeCard
                key={t.id}
                theme={t.id}
                name={t.name}
                mode={mode}
                on={settings.theme === t.id}
                onPick={() => update({ theme: t.id })}
              />
            ))}
          </div>
          <Field label="Light or dark" hint="Auto follows your system.">
            <Segmented
              label="Light or dark"
              value={settings.mode}
              onChange={set("mode")}
              options={[
                { value: "auto", label: "Auto" },
                { value: "light", label: "Light" },
                { value: "dark", label: "Dark" },
              ]}
            />
          </Field>
        </Section>

        <Section title="Reading">
          <Field label="Timeline" hint="Conversations groups replies under the twt that started them.">
            <Segmented
              label="Timeline"
              value={settings.timeline}
              onChange={set("timeline")}
              options={[
                { value: "chronological", label: "Latest" },
                { value: "grouped", label: "Conversations" },
              ]}
            />
          </Field>
          <Field label="Conversations" hint="Flat lists every reply oldest first, saying what each one answers.">
            <Segmented
              label="Conversations"
              value={settings.threadView}
              onChange={set("threadView")}
              options={[
                { value: "tree", label: "Tree" },
                { value: "flat", label: "Flat" },
              ]}
            />
          </Field>
          <Field label="Mark as read" hint="Or only when you press u, or A for a whole view.">
            <Segmented
              label="Mark as read"
              value={settings.markRead}
              onChange={set("markRead")}
              options={[
                { value: "on-select", label: "When selected" },
                { value: "explicit", label: "Only when I say" },
              ]}
            />
          </Field>
          <Field label="Show domains" hint="Nicks aren't unique; the domain tells two feeds apart.">
            <Segmented
              label="Show domains"
              value={settings.showDomain}
              onChange={set("showDomain")}
              options={[
                { value: "always", label: "Always" },
                { value: "ambiguous", label: "When nicks clash" },
                { value: "never", label: "Never" },
              ]}
            />
          </Field>
          <Field label="Hide bots" hint="Feeds that call themselves bots stay out of your timeline.">
            <Switch label="Hide bots" checked={settings.hideBots} onChange={set("hideBots")} />
          </Field>
        </Section>

        <Section title="Writing">
          <Field label="Hold before publishing" hint="A held twt waits before it reaches your feed, so you can still fix or delete it.">
            <Segmented
              label="Hold before publishing"
              value={String(settings.holdSeconds)}
              onChange={(v) => update({ holdSeconds: Number(v) })}
              options={[
                { value: "0", label: "Off" },
                { value: "60", label: "1 min" },
                { value: "150", label: "2½ min" },
                { value: "300", label: "5 min" },
              ]}
            />
          </Field>
          <Field label="Length guide" hint="twtxt has no limit. A guide only colors the count once you pass it.">
            <Segmented
              label="Length guide"
              value={String(settings.softLimit)}
              onChange={(v) => update({ softLimit: Number(v) })}
              options={[
                { value: "0", label: "None" },
                { value: "140", label: "140" },
                { value: "280", label: "280" },
                { value: "500", label: "500" },
              ]}
            />
          </Field>
        </Section>
      </div>
    </>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border-b border-line py-7 last:border-0">
      <h2 className="mb-4 text-title font-semibold text-fg">{title}</h2>
      <div className="flex flex-col gap-5">{children}</div>
    </section>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
      <div className="min-w-[200px] flex-1">
        <div className="font-medium text-fg">{label}</div>
        {hint && <p className="mt-0.5 text-small text-muted">{hint}</p>}
      </div>
      {children}
    </div>
  );
}

const sample = [0x3a91c2, 0x8be1f0, 0x12ab77];

/** A theme, previewed in its own colors: a twt with three authors' inks. */
function ThemeCard({
  theme,
  name,
  mode,
  on,
  onPick,
}: {
  theme: Theme;
  name: string;
  mode: "dark" | "light";
  on: boolean;
  onPick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onPick}
      aria-pressed={on}
      data-theme={theme}
      data-mode={mode}
      className={cn(
        "overflow-hidden rounded-[12px] border bg-canvas text-left transition-shadow",
        on ? "border-accent shadow-[0_0_0_1px_var(--tx-accent)]" : "border-line-strong hover:border-faint",
      )}
    >
      <div className="flex gap-2.5 p-3">
        <span className="size-7 shrink-0 rounded-[6px]" style={{ background: authorColor(sample[0] ?? 0, theme, mode) }} />
        <div className="min-w-0 flex-1 text-[12.5px] leading-snug">
          <span className="font-semibold" style={{ color: authorColor(sample[0] ?? 0, theme, mode) }}>
            ada
          </span>{" "}
          <span className="text-fg">
            thanks <span style={{ color: authorColor(sample[1] ?? 0, theme, mode) }}>@lin</span> and{" "}
            <span style={{ color: authorColor(sample[2] ?? 0, theme, mode) }}>@oskar</span>
          </span>
          <div className="mt-2 flex items-center gap-1.5">
            <span className="h-1.5 w-10 rounded-full bg-line-strong" />
            <span className="h-1.5 w-6 rounded-full bg-line" />
            <span className="ml-auto h-4 w-9 rounded-[4px] bg-accent" />
          </div>
        </div>
      </div>
      <div className="flex items-center justify-between border-t border-line bg-surface px-3 py-2">
        <span className="text-small font-medium text-fg">{name}</span>
        {on && <span className="size-2 rounded-full bg-accent" />}
      </div>
    </button>
  );
}
