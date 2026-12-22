import { describe, expect, it } from 'vitest'
import { readAsn, readTerm } from './searchTerm'

describe('readTerm', () => {
  it.each([
    ['10.91.0.0/16', '10.91.0.0/16', false],
    [' 10.91.0.0/16 ', '10.91.0.0/16', false],
    ['10.91.1.5/24', '10.91.1.0/24', false],
    ['10.91.1.5', '10.91.1.5', true],
    ['2001:db8::1', '2001:db8::1', true],
  ])('reads the prefix term %s as %s, covering %s', (raw, term, covers) => {
    expect(readTerm('prefix', raw)).toEqual({ question: { term, covers } })
  })

  it.each([
    ['prefix', 'notaprefix'],
    ['prefix', '10.0.0.0/33'],
    ['asn', 'word'],
    ['asn', '0'],
    ['asn', '4294967296'],
    ['community', 'junk'],
    ['community', '65000:'],
  ] as const)('says what is wrong with the %s term %s, in no API parameter names', (mode, raw) => {
    const got = readTerm(mode, raw)
    expect(got).toHaveProperty('problem')
    expect((got as { problem: string }).problem).toContain(`“${raw}”`)
    expect((got as { problem: string }).problem).not.toContain('=')
  })

  it.each(['65002:100', '65002:1:2', 'rt:65101:1', 'soo:65000:777', '10.255.0.3:900'])(
    'takes the community %s as typed',
    (raw) => expect(readTerm('community', raw)).toEqual({ question: { term: raw, covers: false } }),
  )
})

describe('readAsn', () => {
  it.each([['65002', 65002], ['AS65002', 65002], ['as 65002', 65002], ['65000.1', 4259840001], ['4294967295', 4294967295]])(
    '%s is AS %d',
    (raw, asn) => expect(readAsn(raw)).toBe(asn),
  )
  it.each(['65536.1', '1.65536', '1.', '-1', '1e3', ''])('%s is not one', (raw) => expect(readAsn(raw)).toBeUndefined())
})
