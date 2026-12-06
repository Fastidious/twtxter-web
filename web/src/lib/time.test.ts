import { describe, expect, it } from "vitest";
import { agoParts } from "./time";

const now = new Date(2026, 11, 6, 12, 0, 0).getTime();
const phrase = (ms: number) => {
  const p = agoParts(ms, now);
  return p.before + p.value + p.after;
};

describe("agoParts", () => {
  it("reads as a sentence at every age", () => {
    expect(phrase(now - 3_000)).toBe("just now");
    expect(phrase(now - 45_000)).toBe("45s ago");
    expect(phrase(now - 3 * 3_600_000)).toBe("3h ago");
    expect(phrase(now - 6 * 86_400_000)).toBe("6d ago");
    // Past a week it's a date, which "ago" would garble.
    const old = new Date(2026, 10, 3, 9, 0, 0).getTime();
    const date = new Date(old).toLocaleDateString(undefined, { month: "short", day: "numeric" });
    expect(agoParts(old, now)).toEqual({ before: "on ", value: date, after: "" });
  });
});
