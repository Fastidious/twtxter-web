import { cva, type VariantProps } from "class-variance-authority";
import { Check } from "lucide-react";
import { Dialog as D, DropdownMenu as DM, HoverCard as HC, Switch as SW, Tooltip as T } from "radix-ui";
import { type ComponentProps, type CSSProperties, forwardRef, type ReactNode, type SyntheticEvent, useRef } from "react";
import { cn } from "@/lib/cn";
import { Slider } from "./Slider";

/*
 * Corners are named in app.css (--radius-*): pills for controls, 12px for
 * fields and cards, 16px for menus, 20px for dialogs. Amber is kept for the primary action and for
 * unread marks; everything else is quiet.
 */

export const buttonStyles = cva(
  "inline-flex items-center justify-center gap-2 font-medium whitespace-nowrap transition-colors disabled:opacity-45 disabled:pointer-events-none select-none",
  {
    variants: {
      variant: {
        primary: "bg-accent text-on-accent hover:brightness-110 active:brightness-95",
        quiet: "text-muted hover:text-fg hover:bg-surface-2",
        outline: "border border-line-strong text-fg hover:bg-surface-2",
        danger: "bg-error text-on-accent hover:brightness-110",
        link: "text-accent hover:underline underline-offset-4 px-0",
      },
      size: {
        sm: "h-8 px-3 text-small rounded-full",
        md: "h-9 px-4 text-small rounded-full",
        lg: "h-11 px-5 text-twt rounded-full",
      },
    },
    defaultVariants: { variant: "quiet", size: "md" },
  },
);

export const Button = forwardRef<HTMLButtonElement, ComponentProps<"button"> & VariantProps<typeof buttonStyles>>(
  ({ className, variant, size, ...props }, ref) => (
    <button ref={ref} type="button" className={cn(buttonStyles({ variant, size }), className)} {...props} />
  ),
);

export const IconButton = forwardRef<
  HTMLButtonElement,
  ComponentProps<"button"> & { label: string; keys?: string; active?: boolean; tone?: string }
>(({ className, label, keys, active, tone, children, ...props }, ref) => (
  <Tip label={label} keys={keys}>
    <button
      ref={ref}
      type="button"
      aria-label={label}
      aria-pressed={active}
      className={cn(
        "tap inline-flex size-8 shrink-0 items-center justify-center rounded-full text-faint transition-colors hover:bg-surface-2 hover:text-fg",
        active && "text-accent hover:text-accent",
        className,
      )}
      style={tone ? { color: tone } : undefined}
      {...props}
    >
      {children}
    </button>
  </Tip>
));

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        "inline-flex min-w-[1.5em] items-center justify-center rounded-mark border border-line-strong bg-surface-2 px-1 font-mono text-[11px] leading-[18px] text-muted",
        className,
      )}
    >
      {children}
    </kbd>
  );
}

/** railed: the side menu's, whose names show from 1440px up; there the tip is only the key, or nothing without one. */
export function Tip({
  label,
  keys,
  railed,
  children,
  side,
}: {
  label: string;
  keys?: string;
  railed?: boolean;
  children: ReactNode;
  side?: "top" | "bottom" | "left" | "right";
}) {
  return (
    <T.Root delayDuration={450}>
      <T.Trigger asChild>{children}</T.Trigger>
      <T.Portal>
        <T.Content
          side={side ?? "bottom"}
          sideOffset={6}
          className={cn(
            "z-50 flex items-center gap-2 rounded-full bg-fg px-2.5 py-1 text-[12.5px] text-canvas shadow-pop",
            railed && (keys ? "min-[1440px]:px-2" : "min-[1440px]:hidden"),
          )}
        >
          <span className={cn(railed && "min-[1440px]:hidden")}>{label}</span>
          {keys && <span className={cn("font-mono text-[11px] opacity-60", railed && "min-[1440px]:opacity-100")}>{keys}</span>}
        </T.Content>
      </T.Portal>
    </T.Root>
  );
}

export const TooltipProvider = T.Provider;

// Menus.

/** Menus don't lock the page's scroll (Radix's default), so opening one moves nothing. */
export function Menu(props: ComponentProps<typeof DM.Root>) {
  return <DM.Root modal={false} {...props} />;
}
export const MenuTrigger = DM.Trigger;

/** onCloseAutoFocus: closed, a menu gives the focus back to its button, unless the event's default is prevented. */
export function MenuContent({
  children,
  align = "end",
  onCloseAutoFocus,
}: {
  children: ReactNode;
  align?: "start" | "end" | "center";
  onCloseAutoFocus?: (e: Event) => void;
}) {
  return (
    <DM.Portal>
      <DM.Content
        align={align}
        sideOffset={6}
        collisionPadding={12}
        onCloseAutoFocus={onCloseAutoFocus}
        className="fade-in z-50 min-w-[220px] rounded-pop border border-line-strong bg-surface p-1.5 shadow-pop outline-none"
      >
        {children}
      </DM.Content>
    </DM.Portal>
  );
}

export function MenuItem({
  children,
  icon,
  keys,
  danger,
  onSelect,
  disabled,
}: {
  children: ReactNode;
  icon?: ReactNode;
  keys?: string;
  danger?: boolean;
  onSelect?: () => void;
  disabled?: boolean;
}) {
  return (
    <DM.Item
      disabled={disabled}
      onSelect={onSelect}
      className={cn(
        "flex h-9 cursor-pointer select-none items-center gap-3 rounded-item px-2.5 text-small text-fg outline-none data-[disabled]:opacity-40 data-[highlighted]:bg-surface-2",
        danger && "text-error",
      )}
    >
      <span className="flex size-4 items-center justify-center text-muted [&>svg]:size-4">{icon}</span>
      <span className="flex-1">{children}</span>
      {keys && <span className="keyhint font-mono text-[11.5px] text-faint">{keys}</span>}
    </DM.Item>
  );
}

/** Choosing one of a few, in a menu: the narrow form of Segmented. */
export function MenuRadio<V extends string>({
  value,
  onChange,
  options,
}: {
  value: V;
  onChange: (v: V) => void;
  options: readonly { value: V; label: string }[];
}) {
  return (
    <DM.RadioGroup value={value} onValueChange={(v) => onChange(v as V)}>
      {options.map((o) => (
        <DM.RadioItem
          key={o.value}
          value={o.value}
          className="flex h-9 cursor-pointer select-none items-center gap-3 rounded-item px-2.5 text-small text-fg outline-none data-[highlighted]:bg-surface-2"
        >
          <span className="flex size-4 items-center justify-center text-accent">
            <DM.ItemIndicator>
              <Check className="size-4" strokeWidth={2} />
            </DM.ItemIndicator>
          </span>
          <span className="flex-1">{o.label}</span>
        </DM.RadioItem>
      ))}
    </DM.RadioGroup>
  );
}

export function MenuSeparator() {
  return <DM.Separator className="my-1.5 h-px bg-line" />;
}

// Dialogs.

export function Dialog({
  open,
  onOpenChange,
  title,
  children,
  className,
  style,
  describe,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  title: string;
  children: ReactNode;
  className?: string;
  style?: CSSProperties;
  describe?: string;
}) {
  // Our dialogs open from shortcuts, without a Radix Trigger to return to,
  // so give focus back to whatever had it (a twt row, say) when they close.
  // Noted while rendering the opening, before a child's autoFocus moves it.
  const back = useRef<HTMLElement | null>(null);
  const wasOpen = useRef(false);
  if (open !== wasOpen.current) {
    wasOpen.current = open;
    if (open) {
      const from = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      // A menu's item is gone by then: back to the button that opened the menu.
      const menu = from?.closest('[role="menu"]')?.getAttribute("aria-labelledby");
      back.current = (menu && document.getElementById(menu)) || from;
    }
  }
  // A portal still passes React events up the tree that rendered it, so a
  // click in a dialog opened from a twt row would open the twt as well.
  // The dialog is its own layer: its clicks end here.
  const keep = (e: SyntheticEvent) => e.stopPropagation();
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay
          onClick={keep}
          className="fade-in fixed inset-0 z-40 bg-[color-mix(in_oklab,var(--tx-canvas)_70%,transparent)] backdrop-blur-[2px]"
        />
        <D.Content
          onClick={keep}
          aria-describedby={describe ? undefined : undefined}
          onCloseAutoFocus={(e) => {
            e.preventDefault();
            if (back.current?.isConnected) back.current.focus({ preventScroll: true });
            back.current = null;
          }}
          className={cn(
            "rise-in fixed left-1/2 top-[12vh] z-50 w-[min(600px,calc(100vw-24px))] -translate-x-1/2 rounded-sheet border border-line-strong bg-surface shadow-pop outline-none",
            className,
          )}
          style={style}
        >
          <D.Title className="sr-only">{title}</D.Title>
          {describe && <D.Description className="sr-only">{describe}</D.Description>}
          {children}
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}

/** Asks before something that can't be taken back. Cancel has the focus, so a stray Enter does nothing. */
export function Confirm({
  open,
  onClose,
  title,
  children,
  action,
  onConfirm,
  pending,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  children: ReactNode;
  action: string;
  onConfirm: () => void;
  pending?: boolean;
}) {
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()} title={title} className="w-[min(440px,calc(100vw-24px))]">
      <div className="flex flex-col gap-4 p-6">
        <h2 className="text-title font-semibold text-fg">{title}</h2>
        <p className="text-small text-muted">{children}</p>
        <div className="flex justify-end gap-2">
          <Button variant="quiet" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="danger" onClick={onConfirm} disabled={pending}>
            {pending && <Spinner className="border-on-accent/40 border-t-on-accent" />}
            {action}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

export const DialogClose = D.Close;

// Hover cards.

export function Hover({ trigger, children }: { trigger: ReactNode; children: ReactNode }) {
  return (
    <HC.Root openDelay={420} closeDelay={120}>
      <HC.Trigger asChild>{trigger}</HC.Trigger>
      <HC.Portal>
        <HC.Content
          sideOffset={8}
          collisionPadding={12}
          className="fade-in z-50 w-[320px] rounded-pop border border-line-strong bg-surface p-4 shadow-pop outline-none"
        >
          {children}
        </HC.Content>
      </HC.Portal>
    </HC.Root>
  );
}

export function Spinner({ className }: { className?: string }) {
  return (
    <span
      role="status"
      aria-label="Loading"
      className={cn("inline-block size-4 animate-spin rounded-full border-2 border-line-strong border-t-accent", className)}
    />
  );
}

/**
 * A row of mutually exclusive choices, with a pill that slides to the one
 * picked. Every label has the same weight, chosen or not, so the row keeps
 * its width. keep: see Slider.
 */
export function Segmented<V extends string>({
  value,
  options,
  onChange,
  label,
  keep,
  className,
}: {
  value: V;
  options: readonly { value: V; label: ReactNode; disabled?: boolean }[];
  onChange: (v: V) => void;
  label: string;
  keep?: string;
  className?: string;
}) {
  return (
    <div
      role="radiogroup"
      aria-label={label}
      className={cn("relative inline-flex rounded-full border border-line bg-canvas p-0.5", className)}
    >
      <Slider at={value} keep={keep} />
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          data-on={value === o.value || undefined}
          disabled={o.disabled}
          onClick={() => onChange(o.value)}
          className={cn(
            "relative h-8 rounded-full px-3 text-small font-medium whitespace-nowrap transition-colors disabled:opacity-40",
            value === o.value ? "text-fg" : "text-muted enabled:hover:text-fg",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Switch({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: string;
  disabled?: boolean;
}) {
  return (
    <SW.Root
      checked={checked}
      onCheckedChange={onChange}
      aria-label={label}
      disabled={disabled}
      className="tap h-6 w-10 shrink-0 rounded-full bg-line-strong transition-colors duration-300 data-[state=checked]:bg-accent disabled:cursor-not-allowed disabled:opacity-50"
    >
      <SW.Thumb className="block size-5 translate-x-0.5 rounded-full bg-canvas shadow transition-transform duration-300 ease-in-out data-[state=checked]:translate-x-[18px]" />
    </SW.Root>
  );
}
