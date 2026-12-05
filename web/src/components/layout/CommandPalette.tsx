import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Command } from "cmdk";
import { Keyboard, ListTree, Moon, Palette, PenLine, Search, Shield, Sun } from "lucide-react";
import { type ReactNode, useState } from "react";
import { nicksQuery, sessionQuery } from "@/api/queries";
import { themes, usePrefs } from "@/lib/prefs";
import { useUI } from "@/lib/ui";
import { Author } from "../twt/Author";
import { Avatar } from "../twt/Avatar";
import { Dialog } from "../ui/primitives";
import { nav } from "./nav";

/** ⌘K: every view, action and setting, plus feeds by nick. */
export function CommandPalette() {
  const ui = useUI();
  const navigate = useNavigate();
  const { settings, update, mode } = usePrefs();
  const [q, setQ] = useState("");
  const feeds = useQuery({ ...nicksQuery(q.replace(/^@/, "")), enabled: ui.palette && q.trim().length > 0 });
  const admin = useQuery(sessionQuery()).data?.user?.isAdmin;

  const run = (fn: () => void) => () => {
    ui.setPalette(false);
    setQ("");
    fn();
  };

  return (
    <Dialog
      open={ui.palette}
      onOpenChange={(o) => {
        ui.setPalette(o);
        if (!o) setQ("");
      }}
      title="Commands"
      className="top-[14vh] w-[min(620px,calc(100vw-24px))] overflow-hidden"
    >
      <Command loop className="flex flex-col" label="Commands">
        <div className="flex items-center gap-3 border-b border-line px-4">
          <Search className="size-[18px] shrink-0 text-faint" strokeWidth={2} />
          <Command.Input
            value={q}
            onValueChange={setQ}
            autoFocus
            placeholder="Go to, do, or find a feed"
            className="h-14 flex-1 bg-transparent text-lead text-fg outline-none placeholder:text-faint"
          />
        </div>
        <Command.List className="max-h-[min(440px,60vh)] overflow-y-auto overscroll-contain p-2 [&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-2.5 [&_[cmdk-group-heading]]:pb-1.5 [&_[cmdk-group-heading]]:text-meta [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-faint">
          <Command.Empty className="px-3 py-8 text-center text-small text-muted">
            Nothing matches. Try a view, a setting or a nick.
          </Command.Empty>

          {(feeds.data?.length ?? 0) > 0 && (
            <Command.Group heading="Feeds">
              {feeds.data?.map((f) => (
                <Command.Item
                  key={f.url}
                  value={`feed ${f.nick} ${f.handle} ${q}`}
                  onSelect={run(() => navigate({ to: "/f/$feedId", params: { feedId: String(f.id) } }))}
                  className="flex h-11 cursor-pointer items-center gap-3 rounded-[8px] px-2.5 text-small aria-selected:bg-surface-2"
                >
                  <Avatar feed={f} size={24} />
                  <Author feed={{ ...f, ambiguous: true }} card={false} link={false} />
                </Command.Item>
              ))}
            </Command.Group>
          )}

          <Command.Group heading="Go to">
            {nav.map((n) => {
              const Icon = n.icon;
              return (
                <Item key={n.to} icon={<Icon />} keys={n.key} value={`go ${n.label}`} onSelect={run(() => navigate({ to: n.to }))}>
                  {n.label}
                </Item>
              );
            })}
            {admin && (
              <Item icon={<Shield />} value="go pod admin people invites domains" onSelect={run(() => navigate({ to: "/admin" }))}>
                Pod admin
              </Item>
            )}
          </Command.Group>

          <Command.Group heading="Do">
            <Item icon={<PenLine />} keys="n" value="new twt write post" onSelect={run(() => ui.openCompose({ kind: "new" }))}>
              New twt
            </Item>
            <Item
              icon={<ListTree />}
              keys="t"
              value="thread layout tree flat"
              onSelect={run(() => update({ threadView: settings.threadView === "flat" ? "tree" : "flat" }))}
            >
              {settings.threadView === "flat" ? "Show conversations as trees" : "Show conversations flat, oldest first"}
            </Item>
            <Item icon={<Keyboard />} keys="?" value="keyboard shortcuts help" onSelect={run(() => ui.setHelp(true))}>
              Keyboard shortcuts
            </Item>
          </Command.Group>

          <Command.Group heading="Appearance">
            <Item
              icon={mode === "dark" ? <Sun /> : <Moon />}
              value="mode light dark"
              onSelect={run(() => update({ mode: mode === "dark" ? "light" : "dark" }))}
            >
              {mode === "dark" ? "Light mode" : "Dark mode"}
            </Item>
            {themes.map((t) => (
              <Item key={t.id} icon={<Palette />} value={`theme ${t.name}`} onSelect={run(() => update({ theme: t.id }))}>
                {t.name} theme {settings.theme === t.id && <span className="text-faint">(current)</span>}
              </Item>
            ))}
          </Command.Group>

          {/* The fallback: always offered, never outranking a real match. */}
          {q.trim() && (
            <Command.Group heading="Search" forceMount>
              <Item
                icon={<Search />}
                value="search-twts-fallback"
                forceMount
                onSelect={run(() => navigate({ to: "/search", search: { q } }))}
              >
                Search twts for <span className="font-medium text-fg">“{q}”</span>
              </Item>
            </Command.Group>
          )}
        </Command.List>
      </Command>
    </Dialog>
  );
}

function Item({
  icon,
  keys,
  value,
  forceMount,
  onSelect,
  children,
}: {
  icon: ReactNode;
  keys?: string;
  value: string;
  forceMount?: boolean;
  onSelect: () => void;
  children: ReactNode;
}) {
  return (
    <Command.Item
      value={value}
      forceMount={forceMount}
      onSelect={onSelect}
      className="flex h-10 cursor-pointer items-center gap-3 rounded-[8px] px-2.5 text-small text-muted aria-selected:bg-surface-2 aria-selected:text-fg"
    >
      <span className="flex size-4 items-center justify-center [&>svg]:size-4 [&>svg]:stroke-[1.75]">{icon}</span>
      <span className="flex-1 text-fg">{children}</span>
      {keys && <span className="keyhint font-mono text-meta text-faint">{keys}</span>}
    </Command.Item>
  );
}
