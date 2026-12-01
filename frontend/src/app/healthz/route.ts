/**
 * Liveness probe of the frontend container. It deliberately does not call the backend, so a
 * backend outage does not mark the frontend unhealthy (deployment.md).
 */
export const dynamic = "force-static";

export function GET(): Response {
  return Response.json({ status: "ok" });
}
