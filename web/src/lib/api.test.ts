import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, api, isApiError } from './api'

function mockFetch(status: number, body?: unknown) {
  const fetchMock = vi
    .fn()
    .mockResolvedValue(new Response(body === undefined ? null : JSON.stringify(body), { status }))
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('api', () => {
  it('sends JSON to /api/v1 and parses the response', async () => {
    const fetchMock = mockFetch(200, { ok: true })
    await expect(api('POST', '/auth/login', { email: 'a@b.c' })).resolves.toEqual({ ok: true })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/v1/auth/login')
    expect(init.method).toBe('POST')
    expect(init.credentials).toBe('same-origin')
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(init.body).toBe('{"email":"a@b.c"}')
  })

  it('returns undefined for 204', async () => {
    mockFetch(204)
    await expect(api('POST', '/auth/logout')).resolves.toBeUndefined()
  })

  it('turns the error envelope into an ApiError', async () => {
    mockFetch(400, {
      error: { code: 'invalid', message: 'Fix it.', fields: { email: 'Required.' } },
    })
    const err = (await api('POST', '/setup', {}).catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 400, code: 'invalid', message: 'Fix it.' })
    expect(err.fields).toEqual({ email: 'Required.' })
    expect(isApiError(err, 'invalid')).toBe(true)
    expect(isApiError(err, 'other')).toBe(false)
  })

  it('handles non-JSON errors', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('bad gateway', { status: 502 })))
    await expect(api('GET', '/me')).rejects.toMatchObject({ status: 502, code: 'http_error' })
  })
})
