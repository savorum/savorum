import { m } from "../lib/messages.ts"
import { failure, ifMatch } from "./client"
import { sessionFetch } from "./session"

/**
 * A JSON request to a webhook route under `/api/v1`. Library webhooks name the
 * library they were opened in; instance webhooks have no library.
 */
export async function integrationRequest<T>(
  path: string,
  method = "GET",
  body?: unknown,
  revision?: number,
  libraryID?: string,
): Promise<T> {
  const response = await sessionFetch(`/api/v1${path}`, {
    method,
    headers: {
      ...(libraryID && !path.startsWith("/instance-webhooks")
        ? { "X-Savorum-Library": libraryID }
        : {}),
      ...(body ? { "Content-Type": "application/json" } : {}),
      ...(revision ? { "If-Match": ifMatch(revision) } : {}),
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  })
  if (!response.ok)
    throw failure(
      { response, error: await response.json().catch(() => undefined) },
      m.integrations_failed(),
    )
  return (response.status === 204 ? undefined : await response.json()) as T
}
