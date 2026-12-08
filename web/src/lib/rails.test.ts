import { describe, expect, it } from "vitest";
import { railDevicePixels } from "./rails";

describe("railDevicePixels", () => {
  it("draws the whole device pixels nearest 1.5 CSS px", () => {
    expect(railDevicePixels(1.25)).toBe(2);
    // Firefox's 1.3x is 60/46.
    expect(railDevicePixels(60 / 46)).toBe(2);
    expect(railDevicePixels(1.5)).toBe(2);
    expect(railDevicePixels(60 / 34)).toBe(3);
    expect(railDevicePixels(2)).toBe(3);
    expect(railDevicePixels(2.5)).toBe(4);
  });

  it("settles a tie on the even count", () => {
    expect(railDevicePixels(1)).toBe(2);
    expect(railDevicePixels(3)).toBe(4);
  });

  it("never draws less than a pixel", () => {
    expect(railDevicePixels(0.3)).toBe(1);
    expect(railDevicePixels(0.5)).toBe(1);
  });
});
