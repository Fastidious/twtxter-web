import { describe, expect, it } from "vitest";
import { firefoxAndroid } from "./safeArea";

describe("firefoxAndroid", () => {
  it("knows Firefox on Android phones and tablets", () => {
    expect(firefoxAndroid("Mozilla/5.0 (Android 15; Mobile; rv:160.0) Gecko/160.0 Firefox/160.0")).toBe(true);
    expect(firefoxAndroid("Mozilla/5.0 (Android 14; Tablet; rv:150.0) Gecko/150.0 Firefox/150.0")).toBe(true);
  });

  it("leaves other browsers alone", () => {
    // Chrome on Android
    expect(
      firefoxAndroid("Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Mobile Safari/537.36"),
    ).toBe(false);
    // Firefox on iOS is WebKit
    expect(
      firefoxAndroid(
        "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) FxiOS/150.0 Mobile/15E148 Safari/605.1.15",
      ),
    ).toBe(false);
    // Firefox on a desktop
    expect(firefoxAndroid("Mozilla/5.0 (X11; Linux x86_64; rv:160.0) Gecko/20100101 Firefox/160.0")).toBe(false);
  });
});
