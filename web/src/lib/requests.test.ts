import { afterEach, describe, expect, it, vi } from 'vitest'
import * as alerts from './alerts'
import * as auth from './auth'
import * as notifications from './notifications'
import * as organizations from './organizations'
import * as projects from './projects'
import * as tokens from './tokens'

afterEach(() => vi.unstubAllGlobals())

const limit = { count: 10, window_seconds: 60, total: 0 }

const cases: [string, () => Promise<unknown>, string, string, unknown?][] = [
  ['logIn', () => auth.logIn({ email: 'a@b.c' }), 'POST', '/auth/login', { email: 'a@b.c' }],
  ['signUp', () => auth.signUp({ name: 'A' }), 'POST', '/auth/signup', { name: 'A' }],
  ['logout', () => auth.logout(), 'POST', '/auth/logout'],
  ['setUpInstance', () => auth.setUpInstance({ name: 'A' }), 'POST', '/setup', { name: 'A' }],
  [
    'createOrganization',
    () => organizations.createOrganization({ name: 'Acme' }),
    'POST',
    '/organizations',
    { name: 'Acme' },
  ],
  [
    'updateOrganization',
    () => organizations.updateOrganization('acme', { name: 'Acme' }),
    'PATCH',
    '/organizations/acme',
    { name: 'Acme' },
  ],
  [
    'completeOnboarding',
    () => organizations.completeOnboarding('acme'),
    'POST',
    '/organizations/acme/onboarding/complete',
  ],
  [
    'setMemberRole',
    () => organizations.setMemberRole('acme', 7, 'admin'),
    'PATCH',
    '/organizations/acme/members/7',
    { role: 'admin' },
  ],
  [
    'removeMember',
    () => organizations.removeMember('acme', 7),
    'DELETE',
    '/organizations/acme/members/7',
  ],
  [
    'createInvite',
    () => organizations.createInvite('acme', { email: 'a@b.c' }),
    'POST',
    '/organizations/acme/invites',
    { email: 'a@b.c' },
  ],
  [
    'revokeInvite',
    () => organizations.revokeInvite('acme', 3),
    'DELETE',
    '/organizations/acme/invites/3',
  ],
  ['acceptInvite', () => organizations.acceptInvite('tok'), 'POST', '/invites/tok/accept'],
  [
    'createToken',
    () => tokens.createToken('acme', 'CI', 30),
    'POST',
    '/organizations/acme/tokens',
    { name: 'CI', expires_in_days: 30 },
  ],
  ['revokeToken', () => tokens.revokeToken('acme', 2), 'DELETE', '/organizations/acme/tokens/2'],
  [
    'setWeeklySummary',
    () => notifications.setWeeklySummary('acme', true),
    'PATCH',
    '/organizations/acme/notifications',
    { weekly_summary: true },
  ],
  [
    'previewWeeklySummary',
    () => notifications.previewWeeklySummary('acme'),
    'POST',
    '/organizations/acme/notifications/weekly-summary/preview',
  ],
  [
    'createChannel',
    () => alerts.createChannel('acme', { kind: 'slack' }),
    'POST',
    '/organizations/acme/alerts/channels',
    { kind: 'slack' },
  ],
  [
    'updateChannel',
    () => alerts.updateChannel('acme', 4, { name: 'Ops' }),
    'PATCH',
    '/organizations/acme/alerts/channels/4',
    { name: 'Ops' },
  ],
  [
    'testChannel',
    () => alerts.testChannel('acme', 4),
    'POST',
    '/organizations/acme/alerts/channels/4/test',
  ],
  [
    'deleteChannel',
    () => alerts.deleteChannel('acme', 4),
    'DELETE',
    '/organizations/acme/alerts/channels/4',
  ],
  [
    'createRule',
    () => alerts.createRule('acme', { name: 'New' }),
    'POST',
    '/organizations/acme/alerts/rules',
    { name: 'New' },
  ],
  [
    'updateRule',
    () => alerts.updateRule('acme', 5, { enabled: false }),
    'PATCH',
    '/organizations/acme/alerts/rules/5',
    { enabled: false },
  ],
  [
    'deleteRule',
    () => alerts.deleteRule('acme', 5),
    'DELETE',
    '/organizations/acme/alerts/rules/5',
  ],
  [
    'createProject',
    () => projects.createProject('acme', { name: 'Web' }),
    'POST',
    '/organizations/acme/projects',
    { name: 'Web' },
  ],
  [
    'updateProject',
    () => projects.updateProject('acme', 'web', { scrub_data: false }),
    'PATCH',
    '/organizations/acme/projects/web',
    { scrub_data: false },
  ],
  [
    'deleteProject',
    () => projects.deleteProject('acme', 'web'),
    'DELETE',
    '/organizations/acme/projects/web',
  ],
  [
    'createProjectKey',
    () => projects.createProjectKey('acme', 'web', 'CI'),
    'POST',
    '/organizations/acme/projects/web/keys',
    { label: 'CI' },
  ],
  [
    'updateProjectKey',
    () => projects.updateProjectKey('acme', 'web', 9, { span_rate_limit: limit }),
    'PATCH',
    '/organizations/acme/projects/web/keys/9',
    { span_rate_limit: limit },
  ],
  [
    'deleteProjectKey',
    () => projects.deleteProjectKey('acme', 'web', 9),
    'DELETE',
    '/organizations/acme/projects/web/keys/9',
  ],
]

describe('requests', () => {
  it.each(cases)('%s', async (_, call, method, path, body) => {
    const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    await call()
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe(`/api/v1${path}`)
    expect(init.method).toBe(method)
    expect(init.body === undefined ? undefined : JSON.parse(init.body)).toEqual(body)
  })
})
