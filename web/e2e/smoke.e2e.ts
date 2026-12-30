import { once } from 'node:events'
import { createServer, type IncomingMessage } from 'node:http'
import type { AddressInfo } from 'node:net'
import { expect, type Page, test } from '@playwright/test'

test.describe.configure({ mode: 'serial' })

const owner = { name: 'Ada Owner', email: 'ada@example.com', password: 'correct-horse-battery' }

let page: Page

test.beforeAll(async ({ browser }) => {
  page = await (await browser.newContext()).newPage()
})

let dsn: URL

test('first account', async () => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/setup$/)
  await page.getByLabel('Name').fill(owner.name)
  await page.getByLabel('Email').fill(owner.email)
  await page.getByLabel('Password', { exact: true }).fill(owner.password)
  await page.getByRole('button', { name: 'Create admin account' }).click()
  await expect(page).toHaveURL(/\/o\/default$/)
  await expect(page.getByText('Getting started')).toBeVisible()
})

test('log out and in', async () => {
  await page.getByRole('button', { name: new RegExp(owner.name) }).click()
  await page.getByRole('menuitem', { name: 'Log out' }).click()
  await expect(page).toHaveURL(/\/login/)
  await page.getByLabel('Email').fill(owner.email)
  await page.getByLabel('Password', { exact: true }).fill('wrong-password')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await page.getByLabel('Password', { exact: true }).fill(owner.password)
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page).toHaveURL(/\/o\/default/)
})

test('project and its DSN', async () => {
  await page.goto('/o/default/projects')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('radio', { name: /python/i }).click()
  await page.getByLabel('Name').fill('shop')
  await page.getByRole('dialog').getByRole('button', { name: 'Create project' }).click()
  await expect(page).toHaveURL(/\/projects\/shop/)
  await page.goto('/o/default/projects/shop/setup')
  dsn = new URL(await page.getByRole('textbox', { name: 'DSN' }).inputValue())
  expect(dsn.username).toMatch(/^[0-9a-f]{32}$/)
})

test('an event becomes an issue', async () => {
  const project = dsn.pathname.slice(1)
  const envelope = [
    JSON.stringify({ event_id: 'fc6d8c0c43fc4630ad850ee518f1b9d0' }),
    JSON.stringify({ type: 'event' }),
    JSON.stringify({
      level: 'error',
      platform: 'python',
      release: 'shop@1.0.0',
      exception: {
        values: [
          {
            type: 'ZeroDivisionError',
            value: 'division by zero',
            stacktrace: {
              frames: [{ filename: 'app.py', function: 'checkout', lineno: 12, in_app: true }],
            },
          },
        ],
      },
    }),
  ].join('\n')
  const res = await page.request.post(`/api/${project}/envelope/?sentry_key=${dsn.username}`, {
    data: envelope,
    headers: { 'Content-Type': 'application/x-sentry-envelope' },
  })
  expect(res.ok()).toBe(true)
  await page.goto('/o/default/projects/shop/setup')
  await expect(page.getByText(/^Event received/)).toBeVisible()
  await page.getByRole('link', { name: 'Issues' }).click()
  await expect(
    page.getByRole('link', { name: /ZeroDivisionError: division by zero/ }),
  ).toBeVisible()
})

test('resolve and assign an issue', async () => {
  await page.getByRole('link', { name: /ZeroDivisionError: division by zero/ }).click()
  await expect(page.getByRole('heading', { name: /ZeroDivisionError/ })).toBeVisible()
  await page.getByRole('button', { name: 'Change assignee' }).click()
  await page.getByRole('menuitemradio', { name: new RegExp(`${owner.name} \\(you\\)`) }).click()
  await expect(page.getByRole('button', { name: 'Change assignee' })).toHaveText(
    new RegExp(owner.name),
  )
  await page.getByRole('button', { name: 'Resolve', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Reopen' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('button', { name: 'Reopen' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Change assignee' })).toHaveText(
    new RegExp(owner.name),
  )
})

test('test an alert channel', async () => {
  const received: IncomingMessage[] = []
  const receiver = createServer((req, res) => {
    received.push(req)
    req.resume()
    res.end()
  })
  receiver.listen(0, '127.0.0.1')
  await once(receiver, 'listening')
  const { port } = receiver.address() as AddressInfo
  try {
    await page.goto('/o/default/settings/alerts')
    await page.getByRole('button', { name: 'Add channel' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('button', { name: 'Webhook' }).click()
    await dialog.getByLabel('Name').fill('Pager')
    await dialog.getByLabel('Endpoint URL').fill(`http://127.0.0.1:${port}/hook`)
    await dialog.getByRole('button', { name: 'Add channel' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Done' }).click()
    await page.getByRole('button', { name: 'Send a test alert to Pager' }).click()
    await expect(page.getByText('Test alert sent to Pager.')).toBeVisible()
    expect(received).toHaveLength(1)
    expect(received[0].headers['tracelet-signature']).toBeTruthy()
  } finally {
    receiver.close()
  }
})

test('invite a member', async ({ browser }) => {
  await page.goto('/o/default/settings/members')
  await page.getByRole('button', { name: 'Invite member' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Email').fill('bo@example.com')
  await dialog.getByRole('button', { name: 'Create invite link' }).click()
  const link = await dialog.getByRole('textbox', { name: 'Invite link' }).inputValue()
  await dialog.getByRole('button', { name: 'Done' }).click()

  const invited = await (await browser.newContext()).newPage()
  await invited.goto(link)
  await invited.getByLabel('Your name').fill('Bo Member')
  await invited.getByLabel('Choose a password', { exact: true }).fill('another-long-password')
  await invited.getByRole('button', { name: 'Create account and join' }).click()
  await expect(invited).toHaveURL(/\/o\/default/)
  await invited.goto('/o/default/projects')
  await expect(invited.getByRole('link', { name: /shop/i })).toBeVisible()
  await invited.context().close()

  await page.reload()
  await expect(page.getByText('bo@example.com')).toBeVisible()
})

test('an OpenTelemetry trace', async () => {
  const end = BigInt(Date.now()) * 1_000_000n
  const traceId = '5b8efff798038103d269b633813fc60c'
  const body = {
    resourceSpans: [
      {
        resource: { attributes: [{ key: 'service.name', value: { stringValue: 'shop' } }] },
        scopeSpans: [
          {
            spans: [
              {
                traceId,
                spanId: 'eee19b7ec3c1b174',
                name: 'GET /checkout',
                kind: 2,
                startTimeUnixNano: String(end - 120_000_000n),
                endTimeUnixNano: String(end),
                attributes: [{ key: 'http.request.method', value: { stringValue: 'GET' } }],
              },
            ],
          },
        ],
      },
    ],
  }
  const res = await page.request.post('/v1/traces', {
    data: body,
    headers: { 'x-tracelet-key': dsn.username },
  })
  expect(res.ok()).toBe(true)
  await page.goto('/o/default/traces')
  await page
    .getByRole('link', { name: /GET \/checkout/ })
    .first()
    .click()
  await expect(page).toHaveURL(new RegExp(`/traces/${traceId}`))
  await expect(page.getByText('GET /checkout').first()).toBeVisible()
})
