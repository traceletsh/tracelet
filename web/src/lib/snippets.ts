import type { Platform } from './projects'

export interface Snippet {
  title: string
  description?: string
  language: string
  code: string
}

export interface Guide {
  steps: Snippet[]
  docsUrl: string
}

// guide returns the setup steps for a platform's Sentry SDK, configured with the given DSN.
export function guide(platform: Platform, dsn: string): Guide {
  switch (platform) {
    case 'javascript':
      return {
        docsUrl: 'https://docs.sentry.io/platforms/javascript/',
        steps: [
          { title: 'Install the SDK', language: 'shell', code: 'npm install @sentry/browser' },
          {
            title: 'Initialize it',
            description: 'Do this as early as possible when your app starts.',
            language: 'javascript',
            code: `import * as Sentry from "@sentry/browser";

Sentry.init({
  dsn: "${dsn}",
});`,
          },
          {
            title: 'Send a test error',
            language: 'javascript',
            code: 'Sentry.captureException(new Error("Hello from Tracelet"));',
          },
        ],
      }
    case 'node':
      return {
        docsUrl: 'https://docs.sentry.io/platforms/javascript/guides/node/',
        steps: [
          { title: 'Install the SDK', language: 'shell', code: 'npm install @sentry/node' },
          {
            title: 'Create instrument.js',
            language: 'javascript',
            code: `const Sentry = require("@sentry/node");

Sentry.init({
  dsn: "${dsn}",
});`,
          },
          {
            title: 'Load it first',
            description:
              'Require it before any other module. With ES modules, start Node with --import ./instrument.mjs instead.',
            language: 'javascript',
            code: 'require("./instrument.js");',
          },
          {
            title: 'Send a test error',
            language: 'javascript',
            code: 'Sentry.captureException(new Error("Hello from Tracelet"));',
          },
        ],
      }
    case 'python':
      return {
        docsUrl: 'https://docs.sentry.io/platforms/python/',
        steps: [
          { title: 'Install the SDK', language: 'shell', code: 'pip install sentry-sdk' },
          {
            title: 'Initialize it',
            description: 'Do this as early as possible when your app starts.',
            language: 'python',
            code: `import sentry_sdk

sentry_sdk.init(
    dsn="${dsn}",
)`,
          },
          {
            title: 'Send a test error',
            language: 'python',
            code: 'division_by_zero = 1 / 0',
          },
        ],
      }
    case 'go':
      return {
        docsUrl: 'https://docs.sentry.io/platforms/go/',
        steps: [
          {
            title: 'Install the SDK',
            language: 'shell',
            code: 'go get github.com/getsentry/sentry-go',
          },
          {
            title: 'Initialize it',
            description: 'Flush before the program exits so buffered events are sent.',
            language: 'go',
            code: `import (
	"errors"
	"log"
	"time"

	"github.com/getsentry/sentry-go"
)

func main() {
	err := sentry.Init(sentry.ClientOptions{
		Dsn: "${dsn}",
	})
	if err != nil {
		log.Fatalf("sentry.Init: %s", err)
	}
	defer sentry.Flush(2 * time.Second)
}`,
          },
          {
            title: 'Send a test error',
            language: 'go',
            code: 'sentry.CaptureException(errors.New("hello from Tracelet"))',
          },
        ],
      }
    case 'other':
      return {
        docsUrl: 'https://docs.sentry.io/platforms/',
        steps: [
          {
            title: 'Use any Sentry SDK',
            description:
              'Install the SDK for your language and pass it this DSN, usually in its init call or the SENTRY_DSN environment variable.',
            language: 'shell',
            code: `SENTRY_DSN=${dsn}`,
          },
        ],
      }
  }
}
