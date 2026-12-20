import type { HighlighterCore } from 'shiki/core'

// Shiki uses the same grammars and themes as VS Code. It and the few grammars the setup snippets
// and stack traces need are loaded on first use, so pages without code don't download them.
const languages = {
  go: () => import('shiki/langs/go.mjs'),
  javascript: () => import('shiki/langs/javascript.mjs'),
  json: () => import('shiki/langs/json.mjs'),
  python: () => import('shiki/langs/python.mjs'),
  shell: () => import('shiki/langs/shellscript.mjs'),
}

const theme = 'github-dark-default'

let highlighter: Promise<HighlighterCore> | undefined

function load() {
  highlighter ??= (async () => {
    const [{ createHighlighterCore }, { createJavaScriptRegexEngine }] = await Promise.all([
      import('shiki/core'),
      import('shiki/engine/javascript'),
    ])
    return createHighlighterCore({
      themes: [import('shiki/themes/github-dark-default.mjs')],
      langs: Object.values(languages).map((l) => l()),
      engine: createJavaScriptRegexEngine(),
    })
  })().catch((err) => {
    highlighter = undefined
    throw err
  })
  return highlighter
}

export function escapeHTML(code: string): string {
  return code.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}

// highlight returns HTML for code: colored spans and <br> line breaks, with the code escaped.
// Languages without a grammar are only escaped.
export async function highlight(code: string, language: string): Promise<string> {
  if (!(language in languages)) return escapeHTML(code)
  const h = await load()
  return h.codeToHtml(code, {
    lang: language === 'shell' ? 'shellscript' : language,
    theme,
    structure: 'inline',
  })
}

// highlightLines colors lines of code as one piece, so constructs spanning lines color right,
// and returns the HTML of each line.
export async function highlightLines(lines: string[], language: string): Promise<string[]> {
  const html = await highlight(lines.join('\n'), language)
  const out = html.split('<br>')
  return out.length === lines.length ? out : lines.map(escapeHTML)
}
