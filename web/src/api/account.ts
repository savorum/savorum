import { m } from "../lib/messages.ts"
import { takeStartupResponse } from "../lib/startup-requests.ts"
import type { StorageStatus } from "../lib/storage-status.ts"
import { failure } from "./client"
import { sessionFetch } from "./session"

/**
 * A JSON request to an account, administration, or instance route under
 * `/api/v1`. A refusal throws an `ApiError` carrying the server's problem.
 */
export async function accountRequest<T = unknown>(
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const early =
    path === "/account" && method === "GET" && body === undefined
      ? await takeStartupResponse("/api/v1/account")
      : undefined
  const response =
    early ??
    (await sessionFetch(`/api/v1${path}`, {
      method,
      signal,
      ...(body === undefined
        ? {}
        : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }),
    }))
  if (!response.ok) {
    const problem: unknown = await response.json().catch(() => ({}))
    throw failure(
      { error: problem, response },
      m.account_state_the_request_could_not_be_completed(),
    )
  }
  return (response.status === 204 ? undefined : await response.json()) as T
}

export function getStorageStatus(): Promise<StorageStatus> {
  return accountRequest<StorageStatus>("/storage-status")
}
