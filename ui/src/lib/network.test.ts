import { describe, expect, it } from 'vitest'
import { networkOf, parseAddress } from './network'

describe('networkOf', () => {
  it.each([
    ['10.91.1.5/24', '10.91.1.0/24'],
    ['10.91.0.0/16', '10.91.0.0/16'],
    ['10.255.0.2/32', '10.255.0.2/32'],
    ['203.0.113.9/0', '0.0.0.0/0'],
    ['2001:db8:e1::5/64', '2001:db8:e1::/64'],
    ['2001:DB8:0:0:1:0:0:1/128', '2001:db8::1:0:0:1/128'],
    ['2001:db8:0:1:1:1:1:1/128', '2001:db8:0:1:1:1:1:1/128'],
    ['::/0', '::/0'],
    ['fe80::1/10', 'fe80::/10'],
    ['::ffff:192.0.2.1/128', '::ffff:c000:201/128'],
  ])('%s is in %s', (text, network) => expect(networkOf(text)).toBe(network))

  it.each(['10.0.0.0', '10.0.0.0/33', '10.0.0/24', '10.0.0.256/24', '010.0.0.0/8', '10.0.0.0/08', '10.0.0.0/8/9',
    '2001:db8::1::/64', '2001:db8::/129', '1:2:3:4:5:6:7:8:9/64', 'word/24', ''])(
    '%s names no network',
    (text) => expect(networkOf(text)).toBeUndefined(),
  )
})

describe('parseAddress', () => {
  it.each(['10.0.0.1', '::', '2001:db8::1', '1:2:3:4:5:6:7:8', '::ffff:192.0.2.1'])('reads %s', (t) =>
    expect(parseAddress(t)).toBeDefined())
  it.each(['10.0.0', '1:2:3:4:5:6:7', '12345::', 'g::', '1:2:3:4:5:6:7::8:9', ''])('refuses %s', (t) =>
    expect(parseAddress(t)).toBeUndefined())
})
