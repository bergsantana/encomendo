/**
 * inAndroidShell says whether the admin runs inside the Android shell, the
 * Capacitor app that opens the hosted admin (ADR 0029). Capacitor injects its
 * `window.Capacitor` bridge into the pages of the admin origin, and
 * `isNativePlatform()` is true only there. It is read from the global, so the
 * admin does not depend on Capacitor's package, and it lives in its own
 * module so a test can replace it.
 */
export function inAndroidShell(): boolean {
  const bridge = (window as { Capacitor?: { isNativePlatform?: () => boolean } }).Capacitor
  return bridge?.isNativePlatform?.() === true
}
