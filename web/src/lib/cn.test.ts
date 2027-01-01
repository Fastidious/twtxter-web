import { describe, expect, it } from "vitest";
import { cn } from "./cn";

describe("cn", () => {
  it("keeps a text color beside a size from our type scale", () => {
    expect(cn("bg-accent text-on-accent", "h-9 text-small")).toBe("bg-accent text-on-accent h-9 text-small");
    expect(cn("text-small", "text-meta")).toBe("text-meta");
    expect(cn("text-fg", "text-muted")).toBe("text-muted");
  });

  it("lets one of our corners replace another", () => {
    expect(cn("rounded-full", "rounded-item")).toBe("rounded-item");
    expect(cn("rounded-sheet", "max-sm:rounded-none")).toBe("rounded-sheet max-sm:rounded-none");
  });
});
