import { networkOf, parseAddress } from './network'

export type SearchMode = 'prefix' | 'asn' | 'community'

/** A question ready to send: the term as the API takes it, and for a prefix
 *  search whether it names an address to be covered. */
export interface Question {
  term: string
  covers: boolean
}

/**
 * Reads a typed term as the question it is, or says what is wrong with it.
 *
 * Checked here, before anything is asked, for two reasons. A term no route
 * could match -- a word, an address where a prefix goes, "10.91.1.5/24" --
 * must not reach the point where an empty answer reads as "nobody has this
 * route". And the daemon's own refusals name its parameters (origin_asn=,
 * covers=), which nobody typing into this box has seen.
 *
 * A bare address asks which prefixes cover it, and a prefix asks for itself.
 * The term decides, not a checkbox: the API takes covers= for an address and
 * prefix= for a prefix and refuses either for the other, so a control could
 * only ever have been wrong. A prefix with host bits set names the network it
 * sits in, and the box then shows that network, so what is on screen is always
 * the question that was asked.
 */
export function readTerm(mode: SearchMode, raw: string): { question: Question } | { problem: string } {
  const v = raw.trim()
  if (mode === 'asn') {
    const asn = readAsn(v)
    return asn === undefined
      ? { problem: `“${v}” is not an AS number. Try 65010, AS65010 or 65000.1.` }
      : { question: { term: String(asn), covers: false } }
  }
  if (mode === 'community') {
    // Its shape only. Which types an extended community may name is the
    // daemon's to know, and its answer says which ones it takes.
    return /^[^\s:]+(:[^\s:]+)+$/.test(v)
      ? { question: { term: v, covers: false } }
      : { problem: `“${v}” is not a community. Try 65010:100, 65010:1:100 or rt:65010:100.` }
  }
  if (parseAddress(v)) return { question: { term: v, covers: true } }
  const network = networkOf(v)
  if (network) return { question: { term: network, covers: false } }
  return { problem: `“${v}” is not a prefix or an address. Try 10.0.0.0/24, 2001:db8::/32 or 10.0.0.1.` }
}

/** An AS number written plainly, with "AS" before it, or in the dotted form
 *  RFC 5396 gives 4-byte numbers. AS 0 is reserved and originates nothing. */
export function readAsn(raw: string): number | undefined {
  const m = raw.trim().match(/^(?:as)?\s*(\d{1,10})(?:\.(\d{1,5}))?$/i)
  if (!m) return undefined
  const [hi, lo] = [Number(m[1]), m[2] === undefined ? undefined : Number(m[2])]
  if (lo !== undefined && (hi > 65535 || lo > 65535)) return undefined
  const asn = lo === undefined ? hi : hi * 65536 + lo
  return asn >= 1 && asn <= 4294967295 ? asn : undefined
}
