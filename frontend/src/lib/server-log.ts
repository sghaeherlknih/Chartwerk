/**
 * Structured JSON logging for server-side frontend code (coding.md): one event per line on
 * stdout/stderr with timestamp, severity, event type and correlation ID. Never pass tokens,
 * cookies, usernames or request bodies as attributes (security.md).
 */

type Severity = "INFO" | "WARN" | "ERROR";

type LogAttributes = Record<string, string | number | boolean | undefined>;

/** Writes one structured log event. */
export function logServerEvent(severity: Severity, event: string, message: string, attributes: LogAttributes = {}): void {
  const line = JSON.stringify({
    timestamp: new Date().toISOString(),
    severity,
    event,
    message,
    ...attributes,
  });
  if (severity === "ERROR") {
    console.error(line);
    return;
  }
  console.log(line);
}
