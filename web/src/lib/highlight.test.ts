import { describe, expect, it } from 'vitest'
import { highlight, highlightLines } from './highlight'

describe('highlight', () => {
  it('colors tokens', async () => {
    const html = await highlight('sentry_sdk.init(dsn="x")', 'python')
    expect(html).toContain('<span style="color:#A5D6FF">"x"</span>')
    expect(html).toContain('<span style="color:#FFA657">dsn</span>')
  })

  it('covers every snippet language', async () => {
    for (const lang of ['go', 'javascript', 'python', 'shell']) {
      expect(await highlight('x = 1', lang)).toContain('<span style="color:')
    }
  })

  it('keeps lines apart', async () => {
    expect(await highlight('a = 1\nb = 2', 'python')).toContain('<br>')
  })

  it('escapes HTML in code, also for unknown languages', async () => {
    for (const lang of ['javascript', 'cobol']) {
      const html = await highlight('const a = "<img src=x onerror=alert(1)>"', lang)
      expect(html).not.toContain('<img')
      expect(html).toMatch(/&(lt|#60|#x3C);img/i)
    }
  })
})

describe('highlightLines', () => {
  it('returns one colored line per line, blank ones included', async () => {
    const lines = await highlightLines(['def f():', '', '    return "<b>"'], 'python')
    expect(lines).toHaveLength(3)
    expect(lines[0]).toContain('<span style="color:')
    expect(lines[2]).not.toContain('<b>')
  })

  it('escapes lines of languages without a grammar', async () => {
    expect(await highlightLines(['a <b>', 'c'], 'text')).toEqual(['a &#60;b&#62;', 'c'])
  })
})
