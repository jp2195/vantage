/**
 * Which peer a row is about, as one string.
 *
 * A router can have peers with one address in several VRFs, and then only the
 * routing instance (`peer_rd`) tells them apart. Screens carry a peer as one
 * string -- a URL parameter, a picker option, a scope, a map key -- so the
 * instance is part of it: "10.0.0.2@65000:10", or the bare address for the
 * global instance. `peerQuery` turns it back into the API's two parameters.
 */
export interface PeerKey {
  peer_ip: string
  peer_rd?: string
}

export function peerId(p: PeerKey): string {
  return p.peer_rd ? `${p.peer_ip}@${p.peer_rd}` : p.peer_ip
}

/** The same peer for a person to read. */
export function peerLabel(p: PeerKey | string): string {
  const [ip, rd] = (typeof p === 'string' ? p : peerId(p)).split('@')
  return rd ? `${ip} (${rd})` : ip
}

/**
 * The API parameters that name this peer and no other. A bare address asks for
 * the global instance ("0:0"): leaving peer_rd out would ask for every
 * instance that uses the address.
 */
export function peerQuery(id: string): { peer: string; peer_rd: string }
export function peerQuery(id: string | undefined): { peer?: string; peer_rd?: string }
export function peerQuery(id: string | undefined): { peer?: string; peer_rd?: string } {
  if (!id) return {}
  const [peer, rd] = id.split('@')
  return { peer, peer_rd: rd || '0:0' }
}
