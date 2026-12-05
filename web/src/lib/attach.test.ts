import { describe, expect, it } from "vitest";
import { cleanAlt, imageLine, MaxUploadBytes, rejectReason } from "./attach";

describe("attach", () => {
  it("keeps alt text on one line, with Markdown that can't break", () => {
    expect(cleanAlt("  The bay\n at  [low] tide ")).toBe("The bay at (low) tide");
    expect(imageLine("a ] b", "https://pod/media/x.jpg")).toBe("![a ) b](https://pod/media/x.jpg)");
    expect([...cleanAlt("é".repeat(1200))].length).toBe(1000);
  });

  it("says why a file can't be attached", () => {
    const file = (size: number, type: string, name = "f") => new File([new Uint8Array(size)], name, { type });
    expect(rejectReason(file(10, "image/webp"))).toBeUndefined();
    expect(rejectReason(file(10, "image/heic", "IMG_1.heic"))).toBe("IMG_1.heic isn't a JPEG, PNG, GIF or WebP image.");
    expect(rejectReason(file(MaxUploadBytes + 1, "image/jpeg", "big.jpg"))).toBe("big.jpg is 10.0 MB. Images can be up to 10 MB.");
    expect(rejectReason(file(MaxUploadBytes, "image/jpeg"))).toBeUndefined();
  });
});
