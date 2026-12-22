import type { RouteLocationRaw } from 'vue-router'
import { networkOf, parseAddress } from './network'
import { readAsn } from './searchTerm'

/**
 * Where the sidebar's jump box sends a typed term, or undefined when the
 * term is not one of the shapes it knows.
 *
 * Every answer is a Looking glass search, because that is the screen that
 * answers "who sees this?" for all four shapes. The term is classified by
 * its form alone -- nothing is fetched to decide -- so the jump is instant
 * and works before any screen has loaded data:
 *
 *   10.91.0.0/16, 2001:db8::/32   an exact prefix
 *   10.255.0.2, 2001:db8::1       an address: every prefix covering it
 *   AS65002, as65002, 65002       an origin AS
 *   65002:100, 65002:1:2          a standard or large community
 *
 * A bare number is an ASN, not an IPv4 address: "65002" written by an
 * operator means the AS. The Looking glass parses the term again with
 * Number() for an ASN, so the "AS" prefix is stripped here.
 */
export function jumpTarget(raw: string): RouteLocationRaw | undefined {
  const term = raw.trim()
  if (!term) return undefined

  const asn = readAsn(term)
  if (asn !== undefined) return lookingGlass({ mode: 'asn', q: String(asn) })

  // Two or three all-digit parts. Checked before IPv6, which it never
  // matches: an IPv6 address has a "::" or a hex letter or more parts.
  if (/^\d{1,10}:\d{1,10}(:\d{1,10})?$/.test(term)) {
    return lookingGlass({ mode: 'community', q: term })
  }

  if (parseAddress(term)) return lookingGlass({ mode: 'prefix', q: term, covers: '1' })
  const network = networkOf(term)
  return network ? lookingGlass({ mode: 'prefix', q: network }) : undefined
}

function lookingGlass(query: Record<string, string>): RouteLocationRaw {
  return { path: '/looking-glass', query }
}
