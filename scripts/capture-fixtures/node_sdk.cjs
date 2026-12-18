// Sends a typical mix of Sentry payloads from the Node.js SDK to SENTRY_DSN.
// Local paths, the host name and the time zone are replaced before sending, so fixtures carry
// no machine details.
const os = require('node:os')
const path = require('node:path')
const Sentry = require('@sentry/node')

const replace = [
  [__dirname, '/app'],
  [path.dirname(require.resolve('@sentry/node/package.json')), '/app/node_modules/@sentry/node'],
  [os.homedir(), '/home/user'],
]

function scrub(event) {
  let text = JSON.stringify(event)
  for (const [from, to] of replace) text = text.split(from).join(to)
  const out = JSON.parse(text)
  if (out.contexts) {
    delete out.contexts.culture
    if (out.contexts.device) delete out.contexts.device.boot_time
  }
  return out
}

function scrubSpan(span) {
  const out = scrub(span)
  if (out.attributes) {
    delete out.attributes['device.boot_time']
    delete out.attributes['culture.timezone']
    delete out.attributes['culture.locale']
  }
  return out
}

Sentry.init({
  dsn: process.env.SENTRY_DSN,
  serverName: 'app-server-1',
  release: 'shop@1.4.2',
  environment: 'production',
  tracesSampleRate: 1.0,
  enableLogs: true,
  beforeSend: scrub,
  beforeSendTransaction: scrub,
  beforeSendLog: scrub,
  beforeSendSpan: scrubSpan,
})

function checkout(cart) {
  return cart.items.reduce((sum, item) => sum + item.price, 0)
}

function placeOrder() {
  Sentry.addBreadcrumb({ category: 'cart', message: 'Loaded cart', level: 'info' })
  return checkout({})
}

async function main() {
  Sentry.setUser({ id: '42', email: 'jane@example.com' })
  Sentry.setTag('customer.plan', 'pro')

  try {
    placeOrder()
  } catch (err) {
    Sentry.captureException(err)
  }

  Sentry.captureMessage('Payment provider responded slowly', 'warning')

  await Sentry.startSpan({ op: 'http.server', name: 'POST /orders' }, async () => {
    await Sentry.startSpan({ op: 'db.query', name: 'SELECT * FROM orders WHERE id = $1' }, () => {})
  })

  Sentry.logger.error('Order failed', { orderId: 1001 })

  await Sentry.flush(5000)
}

main()
