/**
 * Just enough address arithmetic to turn "10.91.1.5/24" into the network it
 * sits in, "10.91.1.0/24".
 *
 * An address is a number and a width. BigInt, because an IPv6 address does
 * not fit in a double.
 */
interface Address {
  value: bigint
  width: 32 | 128
}

export function parseAddress(text: string): Address | undefined {
  return text.includes(':') ? parseV6(text) : parseV4(text)
}

function parseV4(text: string): Address | undefined {
  const parts = text.split('.')
  if (parts.length !== 4) return undefined
  let value = 0n
  for (const p of parts) {
    // No leading zeros: the daemon refuses "010", which some tools read as 8.
    if (!/^(0|[1-9]\d{0,2})$/.test(p) || Number(p) > 255) return undefined
    value = (value << 8n) | BigInt(p)
  }
  return { value, width: 32 }
}

function parseV6(text: string): Address | undefined {
  const halves = text.split('::')
  if (halves.length > 2) return undefined
  const head = groups(halves[0])
  const tail = halves.length === 2 ? groups(halves[1]) : []
  if (!head || !tail) return undefined
  const missing = 8 - head.length - tail.length
  if (halves.length === 2 ? missing < 1 : missing !== 0) return undefined
  const all = [...head, ...Array<number>(missing).fill(0), ...tail]
  return { value: all.reduce((n, g) => (n << 16n) | BigInt(g), 0n), width: 128 }
}

/** The 16-bit groups of one side of a "::", or undefined if one is not hex.
 *  A dotted IPv4 tail counts as two groups. */
function groups(side: string): number[] | undefined {
  if (side === '') return []
  const parts = side.split(':')
  const out: number[] = []
  for (const [i, p] of parts.entries()) {
    if (i === parts.length - 1 && p.includes('.')) {
      const v4 = parseV4(p)
      if (!v4) return undefined
      out.push(Number(v4.value >> 16n), Number(v4.value & 0xffffn))
    } else if (/^[0-9a-f]{1,4}$/i.test(p)) {
      out.push(parseInt(p, 16))
    } else {
      return undefined
    }
  }
  return out
}

function format({ value, width }: Address): string {
  if (width === 32) {
    return [24n, 16n, 8n, 0n].map((s) => String((value >> s) & 255n)).join('.')
  }
  const g = Array.from({ length: 8 }, (_, i) => Number((value >> BigInt(112 - 16 * i)) & 0xffffn))
  // RFC 5952: the longest run of zero groups becomes "::", the first of equals,
  // and a single zero group is written out.
  let start = -1
  let length = 1
  for (let i = 0; i < 8; i++) {
    let n = 0
    while (i + n < 8 && g[i + n] === 0) n++
    if (n > length) [start, length] = [i, n]
  }
  const hex = (part: number[]) => part.map((x) => x.toString(16)).join(':')
  if (start < 0) return hex(g)
  return `${hex(g.slice(0, start))}::${hex(g.slice(start + length))}`
}

/** The network a CIDR names, with its host bits cleared, or undefined when the
 *  text is not a CIDR at all. */
export function networkOf(text: string): string | undefined {
  const [addr, len, ...rest] = text.split('/')
  if (rest.length || len === undefined || !/^(0|[1-9]\d{0,2})$/.test(len)) return undefined
  const a = parseAddress(addr)
  if (!a || Number(len) > a.width) return undefined
  const host = BigInt(a.width - Number(len))
  return `${format({ ...a, value: (a.value >> host) << host })}/${len}`
}
