"""Sends a typical mix of Sentry payloads from the Python SDK to SENTRY_DSN.

Local paths and the host name are replaced before sending, so fixtures carry no machine details.
"""

import inspect
import json
import os
import sys

import sentry_sdk

HERE = os.path.dirname(os.path.abspath(__file__))
REPLACE = [(HERE, "/app"), (sys.prefix, "/venv"), (os.path.expanduser("~"), "/home/user")]

# 3.x copies the command line into span attributes, where before_send cannot reach it.
sys.argv[0] = os.path.join("/app", os.path.basename(sys.argv[0]))


def scrub(event, _hint=None):
    text = json.dumps(event)
    for old, new in REPLACE:
        text = text.replace(json.dumps(old)[1:-1], new)
    return json.loads(text)


MAJOR = int(sentry_sdk.VERSION.split(".")[0])
options = dict(
    dsn=os.environ["SENTRY_DSN"],
    server_name="app-server-1",
    release="shop@1.4.2",
    environment="production",
    before_send=scrub,
    before_send_transaction=scrub,
)
if MAJOR >= 2:
    options.update(traces_sample_rate=1.0, enable_logs=True, before_send_log=scrub)
# Option names change between SDK versions; pass only the ones this version knows.
known = inspect.signature(sentry_sdk.consts.ClientConstructor.__init__).parameters
sentry_sdk.init(**{k: v for k, v in options.items() if k in known})


def checkout(cart):
    return sum(cart.values()) / len(cart)


def place_order(user_id):
    sentry_sdk.add_breadcrumb(category="cart", message="Loaded cart", level="info")
    return checkout({})


sentry_sdk.set_user({"id": "42", "email": "jane@example.com"})
sentry_sdk.set_tag("customer.plan", "pro")

try:
    place_order(42)
except ZeroDivisionError:
    sentry_sdk.capture_exception()

sentry_sdk.capture_message("Payment provider responded slowly", level="warning")

if MAJOR >= 2:
    if hasattr(sentry_sdk, "start_transaction"):
        with sentry_sdk.start_transaction(op="http.server", name="POST /orders"):
            with sentry_sdk.start_span(op="db.query", name="SELECT * FROM orders WHERE id = %s"):
                pass
    else:
        # 3.x only takes OpenTelemetry-style spans, with op as an attribute.
        with sentry_sdk.start_span(name="POST /orders", attributes={"sentry.op": "http.server"}):
            with sentry_sdk.start_span(
                name="SELECT * FROM orders WHERE id = %s", attributes={"sentry.op": "db.query"}
            ):
                pass

    sentry_sdk.logger.error("Order {order_id} failed", order_id=1001)

    sentry_sdk.get_isolation_scope().add_attachment(bytes=b"order_id=1001\n", filename="order.txt")
    try:
        raise ValueError("Invalid coupon code")
    except ValueError:
        sentry_sdk.capture_exception()

sentry_sdk.flush()
