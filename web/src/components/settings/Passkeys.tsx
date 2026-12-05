import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { toast } from "sonner";
import { formErrors } from "@/api/account";
import { addPasskey, cancelled, passkeysHere, passkeysQuery, removePasskey } from "@/api/passkeys";
import { sessionQuery } from "@/api/queries";
import { shortAgo } from "@/lib/time";
import { Button, Spinner } from "../ui/primitives";
import { Field } from "./Field";

/** Passkeys: signing in with this device's lock, besides the password. */
export function Passkeys() {
  const qc = useQueryClient();
  const pod = useQuery(sessionQuery()).data?.pod;
  const here = passkeysHere(pod?.passkeys);
  const q = useQuery({ ...passkeysQuery(), enabled: !!pod?.passkeys });
  const add = useMutation({
    mutationFn: addPasskey,
    onSuccess: (k) => {
      toast(`Passkey added: ${k.name}`);
      void qc.invalidateQueries({ queryKey: ["passkeys"] });
    },
    onError: (e) => {
      if (e instanceof DOMException && e.name === "InvalidStateError") toast.error("This device already has a passkey for your account.");
      else if (!cancelled(e)) toast.error(formErrors(e).message ?? "Couldn't add the passkey. Try again.");
    },
  });
  const remove = useMutation({
    mutationFn: removePasskey,
    onSuccess: () => {
      toast("Passkey removed");
      void qc.invalidateQueries({ queryKey: ["passkeys"] });
    },
    onError: () => toast.error("Couldn't remove the passkey. Try again."),
  });
  const hint = !pod?.passkeys
    ? "Passkeys need the pod to have a domain name."
    : !here
      ? "This browser can't use passkeys."
      : "Sign in with this device's lock, such as Touch ID, Face ID or Windows Hello, instead of your password.";
  const items = q.data ?? [];
  return (
    <>
      <Field label="Passkeys" hint={hint}>
        <Button variant="outline" onClick={() => add.mutate()} disabled={!here || add.isPending}>
          {add.isPending && <Spinner />}
          Add a passkey
        </Button>
      </Field>
      {items.length > 0 && (
        <ul aria-label="Your passkeys" className="-mt-1 divide-y divide-line rounded-[10px] border border-line">
          {items.map((k) => (
            <li key={k.id} className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
              <KeyRound className="size-4 shrink-0 text-muted" strokeWidth={1.75} aria-hidden />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-fg">{k.name}</span>
                <span className="font-mono text-meta text-faint">
                  {k.usedAt ? `used ${shortAgo(k.usedAt)}` : `added ${shortAgo(k.createdAt)}`}
                </span>
              </span>
              <Button
                size="sm"
                variant="quiet"
                className="-mr-1.5"
                onClick={() => remove.mutate(k.id)}
                disabled={remove.isPending && remove.variables === k.id}
              >
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
