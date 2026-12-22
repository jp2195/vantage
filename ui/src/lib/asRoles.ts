import type { AsNode } from '@/api/generated'

/** An AS's roles in a graph, in words. The API's `observed_peer` is the AS of
 *  a peer a monitored router has a session with. */
const NAMES: Record<string, string> = { observed_peer: 'peer' }

export function rolesText(roles: AsNode['roles']): string {
  return roles.map((r) => NAMES[r] ?? r).join(' · ')
}
