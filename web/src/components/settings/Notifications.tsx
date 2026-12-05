import { useEffect, useState } from "react";
import { toast } from "sonner";
import { type PushState, pushState, sendTestPush, turnOffPush, turnOnPush } from "@/api/push";
import { Button, Switch } from "../ui/primitives";
import { Field } from "./Field";

const why: Partial<Record<PushState, string>> = {
  install:
    "On iPhone and iPad, notifications come to twtxter on the Home Screen: tap Share, then Add to Home Screen, and open it from there.",
  unsupported: "This browser can't show notifications from twtxter.",
  prototype: "Notifications come from a pod: this prototype has none to send them.",
  denied: "Notifications are blocked for this site. Allow them in the browser's settings for it, then come back here.",
};

/** Notifications of mentions and replies, in this browser. */
export function Notifications() {
  const [state, setState] = useState<PushState | undefined>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    pushState().then(setState, () => setState("unsupported"));
  }, []);
  const can = state === "on" || state === "off";
  const toggle = async (on: boolean) => {
    setBusy(true);
    try {
      const next = await (on ? turnOnPush() : turnOffPush());
      setState(next);
      if (next === "on") toast("Notifications on");
      else if (!on) toast("Notifications off");
    } catch {
      toast.error(on ? "Couldn't turn notifications on. Try again." : "Couldn't turn notifications off. Try again.");
    } finally {
      setBusy(false);
    }
  };
  const test = async () => {
    try {
      const { sent } = await sendTestPush();
      toast(sent === 1 ? "Test sent" : `Test sent to ${sent} browsers`);
    } catch {
      toast.error("Couldn't send the test. Try again.");
    }
  };
  return (
    <>
      <Field label="Mentions and replies" hint={state && !can ? why[state] : "In this browser, while twtxter isn't open in front of you."}>
        <Switch checked={state === "on"} disabled={!can || busy} onChange={toggle} label="Notify me of mentions and replies" />
      </Field>
      <Field label="Test" hint="Sends a notification to every browser where they're on.">
        <Button variant="outline" size="sm" disabled={state !== "on"} onClick={test}>
          Send a test
        </Button>
      </Field>
    </>
  );
}
