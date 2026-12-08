// Firefox for Android, from 150, gives env(safe-area-inset-bottom) the
// height of Android's button bar while its address bar sits at the top and
// shows (it comes back as you scroll up), and 0 once it hides. The page
// never goes under that bar, so what keeps clear of it by the inset (the
// tab bar, the write button, a conversation's reply bar) showed a strip of
// nothing below it. There, the foot's inset is none.
// https://bugzilla.mozilla.org/show_bug.cgi?id=2057232: drop this once
// Firefox gets it right.

/** Firefox for Android, or another browser on GeckoView. Not Firefox on iOS (FxiOS): that's WebKit. */
export function firefoxAndroid(userAgent: string): boolean {
  return /Android.*\bFirefox\//.test(userAgent);
}

/** Sets --safe-bottom, the inset to keep clear of at the foot of the screen, to none on Firefox for Android. */
export function bootSafeArea() {
  if (firefoxAndroid(navigator.userAgent)) document.documentElement.style.setProperty("--safe-bottom", "0px");
}
