/**
 * Local ways to draw attention to a fired alert: a short tone (generated, no audio file) and a
 * system notification while the tab is in the background. Both stay inside the browser; nothing
 * is sent to a push service.
 */

let audioContext: AudioContext | null = null;

/** Plays two short beeps. Browsers allow audio only after the user interacted with the page. */
export function playAlertTone(): void {
  try {
    audioContext ??= new AudioContext();
    const context = audioContext;
    void context.resume();
    for (const [offset, frequency] of [
      [0, 880],
      [0.18, 1175],
    ] as const) {
      const oscillator = context.createOscillator();
      const gain = context.createGain();
      oscillator.frequency.value = frequency;
      oscillator.type = "sine";
      const start = context.currentTime + offset;
      gain.gain.setValueAtTime(0.0001, start);
      gain.gain.exponentialRampToValueAtTime(0.25, start + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, start + 0.15);
      oscillator.connect(gain).connect(context.destination);
      oscillator.start(start);
      oscillator.stop(start + 0.16);
    }
  } catch (error) {
    console.warn("Alert tone could not be played", error);
  }
}

export type DesktopPermission = NotificationPermission | "unsupported";

export function desktopPermission(): DesktopPermission {
  return typeof Notification === "undefined" ? "unsupported" : Notification.permission;
}

/** Asks for permission to show system notifications; call it from a user action. */
export async function requestDesktopPermission(): Promise<DesktopPermission> {
  if (typeof Notification === "undefined") {
    return "unsupported";
  }
  try {
    return await Notification.requestPermission();
  } catch (error) {
    console.warn("Notification permission request failed", error);
    return Notification.permission;
  }
}

/** Shows a system notification when allowed and the page is not visible. */
export function showDesktopNotification(title: string, body: string, tag: string): void {
  if (desktopPermission() !== "granted" || document.visibilityState === "visible") {
    return;
  }
  try {
    new Notification(title, { body, tag });
  } catch (error) {
    console.warn("System notification could not be shown", error);
  }
}
