import { describe, expect, it } from 'vitest'
import { formatBytes, usesSourceMaps } from './sourcemaps'

describe('formatBytes', () => {
  it('reads like a file size', () => {
    expect(formatBytes(0)).toBe('0 bytes')
    expect(formatBytes(1)).toBe('1 byte')
    expect(formatBytes(999)).toBe('999 bytes')
    expect(formatBytes(1000)).toBe('1.0 KB')
    expect(formatBytes(1_450_000)).toBe('1.4 MB')
    expect(formatBytes(25_600_000)).toBe('26 MB')
    expect(formatBytes(3e12)).toBe('3.0 TB')
  })
})

describe('usesSourceMaps', () => {
  it('is for JavaScript projects', () => {
    expect(usesSourceMaps('javascript')).toBe(true)
    expect(usesSourceMaps('node')).toBe(true)
    expect(usesSourceMaps('python')).toBe(false)
  })
})
