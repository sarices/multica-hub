import {
  fetchAllManagedMembers,
  fetchAllManagedWorkspaces,
  fetchManagedMembers,
} from './api'
import { fetchAutopilotRuns } from '../autopilot/api'

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal?.aborted) {
      resolve()
      return
    }
    const timer = window.setTimeout(() => {
      signal?.removeEventListener('abort', handleAbort)
      resolve()
    }, ms)
    function handleAbort() {
      window.clearTimeout(timer)
      resolve()
    }
    signal?.addEventListener('abort', handleAbort, { once: true })
  })
}

interface PollOptions {
  attempts?: number
  intervalMs?: number
  signal?: AbortSignal
}

export async function pollUntil<T>(
  check: (attempt: number) => Promise<T | null>,
  options: PollOptions = {},
): Promise<T | null> {
  const attempts = options.attempts ?? 10
  const intervalMs = options.intervalMs ?? 500
  for (let attempt = 0; attempt < attempts; attempt += 1) {
    if (options.signal?.aborted) {
      return null
    }
    if (attempt > 0) {
      await sleep(intervalMs, options.signal)
      if (options.signal?.aborted) {
        return null
      }
    }
    try {
      const result = await check(attempt)
      if (result !== null) {
        return result
      }
    } catch {
      // Transient polling failures are tolerated; the page refresh reports
      // persistent errors with the regular error UI.
    }
  }
  return null
}

export type VerificationOutcome = 'confirmed' | 'pending'

export async function waitForWorkspaceDeletion(
  instanceId: string,
  workspaceId: string,
  signal?: AbortSignal,
): Promise<VerificationOutcome> {
  const confirmed = await pollUntil(
    async () => {
      const snapshot = await fetchAllManagedWorkspaces(instanceId, undefined, signal)
      const stillPresent = snapshot.workspaces.some(
        (workspace) =>
          workspace.id === workspaceId && (workspace.instance_id ?? instanceId) === instanceId,
      )
      return stillPresent ? null : true
    },
    { attempts: 12, intervalMs: 500, signal },
  )
  return confirmed ? 'confirmed' : 'pending'
}

export async function waitForMemberRemoval(
  instanceId: string,
  workspaceId: string,
  memberId: string,
  signal?: AbortSignal,
): Promise<VerificationOutcome> {
  const confirmed = await pollUntil(
    async () => {
      const snapshot = await fetchAllManagedMembers(instanceId, workspaceId, undefined, signal)
      const stillPresent = snapshot.members.some(
        (member) =>
          member.id === memberId &&
          member.workspace_id === workspaceId &&
          (member.instance_id ?? instanceId) === instanceId,
      )
      return stillPresent ? null : true
    },
    { attempts: 12, intervalMs: 500, signal },
  )
  return confirmed ? 'confirmed' : 'pending'
}

export async function waitForMemberRole(
  instanceId: string,
  workspaceId: string,
  memberId: string,
  expectedRole: string,
  signal?: AbortSignal,
): Promise<VerificationOutcome> {
  const confirmed = await pollUntil(
    async () => {
      const snapshot = await fetchAllManagedMembers(instanceId, workspaceId, undefined, signal)
      const member = snapshot.members.find(
        (item) =>
          item.id === memberId &&
          item.workspace_id === workspaceId &&
          (item.instance_id ?? instanceId) === instanceId,
      )
      return member && (member.role ?? '').toLowerCase() === expectedRole.toLowerCase()
        ? true
        : null
    },
    { attempts: 12, intervalMs: 500, signal },
  )
  return confirmed ? 'confirmed' : 'pending'
}

export async function waitForMemberMissingOrRole(
  instanceId: string,
  workspaceId: string,
  memberId: string,
  expectedRole: string,
  signal?: AbortSignal,
): Promise<'missing' | 'changed' | 'unchanged'> {
  let lastState: 'unchanged' | 'missing' | 'changed' = 'unchanged'
  await pollUntil(
    async () => {
      const snapshot = await fetchAllManagedMembers(instanceId, workspaceId, undefined, signal)
      const member = snapshot.members.find(
        (item) =>
          item.id === memberId &&
          item.workspace_id === workspaceId &&
          (item.instance_id ?? instanceId) === instanceId,
      )
      if (!member) {
        lastState = 'missing'
        return true
      }
      if ((member.role ?? '').toLowerCase() === expectedRole.toLowerCase()) {
        lastState = 'changed'
        return true
      }
      return null
    },
    { attempts: 6, intervalMs: 500, signal },
  )
  return lastState
}

export async function checkWorkspacePresence(
  instanceId: string,
  workspaceId: string,
  signal?: AbortSignal,
): Promise<'present' | 'missing' | 'unknown'> {
  try {
    const snapshot = await fetchAllManagedWorkspaces(instanceId, undefined, signal)
    const present = snapshot.workspaces.some(
      (workspace) =>
        workspace.id === workspaceId && (workspace.instance_id ?? instanceId) === instanceId,
    )
    return present ? 'present' : 'missing'
  } catch {
    return 'unknown'
  }
}

export async function checkMemberPresence(
  instanceId: string,
  workspaceId: string,
  memberId: string,
  signal?: AbortSignal,
): Promise<
  | { state: 'missing' }
  | { state: 'present'; role: string }
  | { state: 'unknown' }
> {
  try {
    const response = await fetchManagedMembers(
      { instanceId, workspaceId, limit: 500, offset: 0 },
      signal,
    )
    const member = response.members.find(
      (item) =>
        item.id === memberId &&
        item.workspace_id === workspaceId &&
        (item.instance_id ?? instanceId) === instanceId,
    )
    if (!member) {
      return { state: 'missing' }
    }
    return { state: 'present', role: member.role ?? '' }
  } catch {
    return { state: 'unknown' }
  }
}

export async function waitForNewRun(
  runId: string,
  signal?: AbortSignal,
): Promise<boolean> {
  const found = await pollUntil(
    async () => {
      const response = await fetchAutopilotRuns({ limit: 100 }, signal)
      return response.runs.some((run) => run.id === runId) ? true : null
    },
    { attempts: 10, intervalMs: 750, signal },
  )
  return found === true
}
