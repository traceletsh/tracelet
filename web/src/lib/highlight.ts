import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import go from 'highlight.js/lib/languages/go'
import javascript from 'highlight.js/lib/languages/javascript'
import python from 'highlight.js/lib/languages/python'

// Only the core and the snippet languages are bundled; the full build is ~1 MB.
hljs.registerLanguage('shell', bash)
hljs.registerLanguage('javascript', javascript)
hljs.registerLanguage('python', python)
hljs.registerLanguage('go', go)

// highlight returns HTML for code, with the input escaped. Unknown languages are only escaped.
export function highlight(code: string, language: string): string {
  if (hljs.getLanguage(language)) {
    return hljs.highlight(code, { language, ignoreIllegals: true }).value
  }
  return code.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}
