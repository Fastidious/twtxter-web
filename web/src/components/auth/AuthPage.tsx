import { Eye, EyeOff } from "lucide-react";
import { type ComponentProps, type ReactNode, useId, useState } from "react";
import { cn } from "@/lib/cn";
import { Wordmark } from "../layout/NavRail";
import { IconButton } from "../ui/primitives";

/**
 * Signing in, setting up and joining: a round sheet in the middle
 * of the page, outside the app's frame. On phones the page is the sheet.
 */
export function AuthPage({
  title,
  intro,
  children,
  footer,
}: {
  title: string;
  intro?: ReactNode;
  children?: ReactNode;
  footer?: ReactNode;
}) {
  return (
    <main id="content" className="flex min-h-dvh justify-center items-start px-5 pt-[max(40px,10vh)] pb-16">
      <div className="w-full max-w-[400px] md:max-w-[482px] md:rounded-sheet md:border md:border-line md:bg-sheet md:px-10 md:pt-9 md:pb-10">
        <Wordmark />
        <h1 className="mt-10 md:mt-8 text-display font-semibold tracking-[-0.01em] text-balance text-fg">{title}</h1>
        {intro && <div className="mt-3 text-read text-muted">{intro}</div>}
        {children && <div className="mt-8">{children}</div>}
        {footer && <div className="mt-10 border-t border-line pt-5 text-small text-muted">{footer}</div>}
      </div>
    </main>
  );
}

type FieldProps = Omit<ComponentProps<"input">, "onChange"> & {
  label: string;
  /** Shown until there's an error, which usually says the same; keepHint keeps it. */
  hint?: ReactNode;
  keepHint?: boolean;
  error?: string;
  onChange: (v: string) => void;
  /** Typed exactly: no capital to start, no autocorrect or spellcheck, as for a nick or an address. Passwords always are. */
  verbatim?: boolean;
};

/** A labelled input, its hint, and what's wrong with it. */
export function TextField({ label, hint: hintIn, keepHint, error, onChange, type = "text", verbatim, className, ...props }: FieldProps) {
  const id = useId();
  const hint = error && !keepHint ? undefined : hintIn;
  const [shown, setShown] = useState(false);
  const password = type === "password";
  // A password too: shown, it's a text field, which phones would capitalize and correct.
  const exact = verbatim || password ? ({ autoCapitalize: "none", autoCorrect: "off", spellCheck: false } as const) : {};
  const describedBy = [error && `${id}-error`, hint && `${id}-hint`].filter(Boolean).join(" ") || undefined;
  return (
    <div className={className}>
      <label htmlFor={id} className="mb-1.5 block font-medium text-fg">
        {label}
      </label>
      <div className="relative">
        <input
          id={id}
          type={password && shown ? "text" : type}
          onChange={(e) => onChange(e.target.value)}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          // 16px or more, or iOS zooms in on focus (and stays zoomed). Smaller
          // fields elsewhere add pointer-coarse:text-read; scripts/audit.mjs checks.
          className={cn(
            "h-12 w-full rounded-card border bg-canvas px-3.5 text-read text-fg outline-none placeholder:text-faint focus:border-accent/70",
            error ? "border-error" : "border-line-strong",
            password && "pr-12",
          )}
          {...exact}
          {...props}
        />
        {password && (
          <IconButton
            label={shown ? "Hide password" : "Show password"}
            onClick={() => setShown((s) => !s)}
            active={shown}
            className="absolute top-1/2 right-2 -translate-y-1/2"
          >
            {shown ? <EyeOff className="size-[18px]" strokeWidth={2} /> : <Eye className="size-[18px]" strokeWidth={2} />}
          </IconButton>
        )}
      </div>
      {error && (
        <p id={`${id}-error`} className="mt-1.5 text-small text-error">
          {error}
        </p>
      )}
      {hint && (
        <p id={`${id}-hint`} className="mt-1.5 text-small text-muted">
          {hint}
        </p>
      )}
    </div>
  );
}

/** A problem with the whole form, announced when it appears. */
export function FormError({ children }: { children?: ReactNode }) {
  return (
    <p role="alert" className={cn("text-small text-error", !children && "sr-only")}>
      {children}
    </p>
  );
}

/**
 * A new account's nick and password. The nick goes into the feed's address,
 * so the field shows that address as it's typed.
 */
export function AccountFields({
  podURL,
  nick,
  password,
  onNick,
  onPassword,
  errors,
}: {
  podURL: string;
  nick: string;
  password: string;
  onNick: (v: string) => void;
  onPassword: (v: string) => void;
  errors: Record<string, string>;
}) {
  const host = podURL.replace(/^https?:\/\//, "");
  return (
    <div className="flex flex-col gap-5">
      <TextField
        label="Nick"
        value={nick}
        onChange={(v) => onNick(v.toLowerCase())}
        autoComplete="username"
        verbatim
        maxLength={32}
        required
        error={errors.nick}
        keepHint
        hint={
          <>
            Your feed will be at{" "}
            <span className="font-mono text-fg [overflow-wrap:anywhere]">
              {host}/~{nick || "nick"}/twtxt.txt
            </span>
            . It can't change later.
          </>
        }
      />
      <TextField
        label="Password"
        type="password"
        value={password}
        onChange={onPassword}
        autoComplete="new-password"
        minLength={10}
        required
        error={errors.password}
        hint="At least 10 characters. A few words you'll remember work well."
      />
    </div>
  );
}
