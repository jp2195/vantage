import { expect, it } from 'vitest'
import { rolesText } from './asRoles'

it('writes roles as words, not as the API spells them', () => {
  expect(rolesText(['origin', 'transit', 'observed_peer'])).toBe('origin · transit · peer')
})
