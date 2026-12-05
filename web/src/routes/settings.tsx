import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { countsQuery, sessionQuery } from "@/api/queries";
import type { Settings } from "@/api/types.gen";
import { PageHeader } from "@/components/layout/PageHeader";
import { AccountSettings } from "@/components/settings/Account";
import { Field, Section } from "@/components/settings/Field";
import { FilterSettings, MutedSettings } from "@/components/settings/Filters";
import { Notifications } from "@/components/settings/Notifications";
import { YourFeedSettings } from "@/components/settings/YourFeed";
import { buttonStyles, Segmented, Switch } from "@/components/ui/primitives";
import { authorColor } from "@/lib/authorColor";
import { cn } from "@/lib/cn";
import { type Theme, themes, usePrefs } from "@/lib/prefs";

export const Route = createFileRoute("/settings")({ component: SettingsPage });

function SettingsPage() {
  const { settings, update, mode } = usePrefs();
  const admin = useQuery(sessionQuery()).data?.user?.isAdmin;
  const waiting = useQuery(countsQuery()).data?.admin ?? 0;
  const set =
    <K extends keyof Settings>(k: K) =>
    (v: Settings[K]) =>
      update({ [k]: v } as Partial<Settings>);
  return (
    <>
      <PageHeader title="Settings" />
      <div className="px-(--gutter) pb-16">
        {admin && (
          <Section title="Pod">
            <Field
              label="Pod admin"
              hint={
                waiting > 0
                  ? `${waiting === 1 ? "A certificate waits" : `${waiting} certificates wait`} for your review.`
                  : "People, invites, domains, certificates and the pod's health."
              }
            >
              <Link to="/admin" className={buttonStyles({ variant: waiting > 0 ? "primary" : "outline" })}>
                Open
              </Link>
            </Field>
          </Section>
        )}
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

        <Section title="Notifications">
          <Notifications />
        </Section>

        <Section title="Filters and mutes">
          <FilterSettings />
          <MutedSettings />
        </Section>

        <Section title="Your feed">
          <YourFeedSettings />
        </Section>

        <Section title="Account">
          <AccountSettings />
        </Section>
      </div>
    </>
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
