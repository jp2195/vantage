import { describe, expect, it } from 'vitest'
import { peerId, peerLabel, peerQuery } from './peerId'

describe('peerId', () => {
  it('tells two peers with one address in two VRFs apart', () => {
    const rows = ['', '65000:10', '65000:20'].map((peer_rd) => ({ peer_ip: '10.0.0.2', peer_rd }))
    expect(rows.map(peerId)).toEqual(['10.0.0.2', '10.0.0.2@65000:10', '10.0.0.2@65000:20'])
    expect(rows.map(peerLabel)).toEqual(['10.0.0.2', '10.0.0.2 (65000:10)', '10.0.0.2 (65000:20)'])
  })

  it('becomes the two parameters that name one peer', () => {
    expect(peerQuery('2001:db8::2@65000:10')).toEqual({ peer: '2001:db8::2', peer_rd: '65000:10' })
    expect(peerQuery('2001:db8::2')).toEqual({ peer: '2001:db8::2', peer_rd: '0:0' })
    expect(peerQuery(undefined)).toEqual({})
  })
})
