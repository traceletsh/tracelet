import { describe, expect, it } from 'vitest'
import { highlight } from './highlight'

describe('highlight', () => {
  it('marks up tokens', () => {
    const html = highlight('sentry_sdk.init(dsn="x")', 'python')
    expect(html).toContain('<span class="hljs-string">&quot;x&quot;</span>')
  })

  it('escapes HTML in code, also for unknown languages', () => {
    for (const lang of ['javascript', 'cobol']) {
      const html = highlight('const a = "<img src=x onerror=alert(1)>"', lang)
      expect(html).not.toContain('<img')
      expect(html).toMatch(/&(lt|#60);img/)
    }
  })
})
