import { describe, expect, it } from 'vitest'

import { plainKey } from '@/lib/config'
import { parseDoc } from '@/lib/yaml/doc'

import { isCredential, isCredentialKey, linkWarning, looksRandom, withoutLogin } from './secrets'

describe('credentials', () => {
  it('knows them by their keys, however a kernel writes these', () => {
    for (const key of [
      'password',
      'obfs-password',
      'uuid',
      'psk',
      'pre_shared_key',
      'private-key',
      'auth-str',
      'Authorization',
      'Cookie',
      'X-Api-Key',
      'access_token',
      'users',
      '+users',
      'secret!',
    ])
      expect(isCredentialKey(plainKey(key)), key).toBe(true)
    for (const key of [
      'public-key',
      'public_key',
      'key_path',
      'skip-auth-prefixes',
      'auth_user',
      'url',
      'server',
      'User-Agent',
      'tolerance',
    ])
      expect(isCredentialKey(plainKey(key)), key).toBe(false)
  })

  it('takes a switch for none, unless it is a text', () => {
    const isOne = (value: string) =>
      isCredential('auth', parseDoc(`auth: ${value}\n`).get('auth', true))
    for (const value of ['true', 'False', 'TRUE', '~', '""', '[]'])
      expect(isOne(value), value).toBe(false)
    for (const value of ['"true"', 'yes!', '0123', '[true]']) expect(isOne(value), value).toBe(true)
  })

  it('takes who logs in out of a link', () => {
    expect(withoutLogin('https://me:p@ss@example.com/a@b')).toBe('https://example.com/a@b')
    expect(withoutLogin('quic+x://me@example.com')).toBe('quic+x://example.com')
    for (const link of ['https://example.com/a@b', 'https://example.com?a@b', 'me@example.com'])
      expect(withoutLogin(link)).toBe(link)
  })

  it('tells tokens from names', () => {
    for (const text of [
      '4f9d2c7be81a4f6d9c0b7a53',
      'aB3dE5fG7hJ9kL2mN4pQ',
      'q8w3e7r1t5y9u2i4o6p0',
      'c3VwZXIgc2VjcmV0IHRva2VuIDEyMw==',
      '3f2504e0-4f89-41d3-9a0c-0305e82c3301',
    ])
      expect(looksRandom(text), text).toBe(true)
    for (const text of [
      'geosite-category-ads-all',
      'ACL4SSR_Online_Full_NoAuto',
      'ui/metacubexd-v1-18-5',
      'release-2024-12-24-build5',
      'LoyalsoldierV2rayRulesDat',
      'chrome',
      '10.0.0.0/8',
      '节点选择',
    ])
      expect(looksRandom(text), text).toBe(false)
  })

  it('warns about links that may let others in', () => {
    for (const link of [
      'https://example.com/list?token=abc',
      'https://me:pass@example.com/list',
      'https://sub.example.com/link/aB3dE5fG7hJ9kL2mN4pQ',
      'ss://YWVzOmh1bnRlcjI@1.2.3.4:443',
    ])
      expect(linkWarning(link), link).not.toBeNull()
    for (const link of [
      'https://www.gstatic.com/generate_204',
      'https://cdn.jsdelivr.net/gh/a/b@0123456789abcdef0123456789abcdef01234567/x.mrs',
      'https://raw.githubusercontent.com/a/b/0123456789abcdef0123456789abcdef01234567/x.txt',
      'https://github.com/MetaCubeX/metacubexd/archive/refs/heads/gh-pages.zip',
      'mio://sources/',
      'not a link',
    ])
      expect(linkWarning(link), link).toBeNull()
  })
})
