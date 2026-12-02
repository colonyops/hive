import {
  renderCanvasMarkdown,
  renderFenceCode,
  type CanvasMarkdownPart,
  type Highlight,
} from '@hive/ui/lib/githubMarkdown'
import type { CodeHighlight } from '@hive/ui/lib/highlight'
import { documentMermaidPalette, mermaidErrorMessage, renderMermaid } from '@hive/ui/lib/mermaid'
import type { Theme } from '@hive/ui/lib/themes'
import markdownCSS from '@hive/ui/styles/markdown.css?raw'

const tokens = [
  'app',
  'raised',
  'card',
  'chip',
  'border',
  'strong',
  'text',
  'text-2',
  'text-3',
  'text-4',
  'accent',
  'accent-contrast',
  'severity-warning',
  'severity-success',
  'kind-issue',
  'kind-pr',
]

// theme.css colours shiki's tokens, and a page does not load theme.css.
const css = `
.hive-markdown {
  ${tokens.map((token) => `--color-${token}: var(--hv-${token});`).join('\n  ')}
  --font-mono: ui-monospace, Menlo, monospace;
  color: var(--hv-text);
  font-size: 0.84375rem;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
.hive-markdown .shiki,
.hive-markdown .shiki span {
  color: var(--shiki-app);
}
.hive-markdown-diagram {
  margin: 0.625rem 0;
  overflow-x: auto;
}
.hive-markdown-diagram svg {
  display: block;
  max-width: 100%;
  height: auto;
  margin: 0 auto;
}
.hive-markdown-diagram-error {
  margin: 0.25rem 0 0.625rem;
  color: var(--hv-severity-error);
  font-size: 0.9em;
}
${markdownCSS}`

type FencePart = Extract<CanvasMarkdownPart, { kind: 'fence' }>

/** What a page gets back: the HTML, and the stylesheet when the page asked for it. */
export interface AppletRendered {
  html: string
  css?: string
}

function escapeHTML(text: string): string {
  return text.replace(/[&<>"']/g, (char) => `&#${char.charCodeAt(0)};`)
}

const wrap = (html: string, withStyles: boolean): AppletRendered => ({
  html: `<div class="markdown-body hive-markdown">${html}</div>`,
  ...(withStyles ? { css } : {}),
})

/**
 * Markdown and code for applet pages, drawn with the app's renderer, code
 * themes and Mermaid palette. The colours shiki and Mermaid bake into the
 * HTML are the theme in view when the call ran; a page renders again on its
 * `theme` event to follow a change.
 */
export function createAppletMarkdown(highlighter: CodeHighlight, theme: () => Theme) {
  // The highlighter answers from a cache that renders fill in the background. A page
  // asks once and waits, so render, wait for the queue, and render again from the cache.
  async function withHighlight<T>(render: (highlight: Highlight) => T): Promise<T> {
    await highlighter.idle()
    render(highlighter.highlight)
    await highlighter.idle()
    return render(highlighter.highlight)
  }

  async function diagram(part: FencePart): Promise<string> {
    try {
      const svg = await renderMermaid(part.source, documentMermaidPalette(theme()))
      return `<div class="hive-markdown-diagram">${svg}</div>`
    } catch (cause: unknown) {
      return `${renderFenceCode(part)}<p class="hive-markdown-diagram-error">${escapeHTML(mermaidErrorMessage(cause))}</p>`
    }
  }

  return {
    async markdown(source: string, withStyles: boolean): Promise<AppletRendered> {
      const parts = await withHighlight((highlight) =>
        renderCanvasMarkdown(source, { highlight, isFence: (lang) => lang === 'mermaid' }),
      )
      const html = await Promise.all(parts.map(async (part) => (part.kind === 'html' ? part.html : diagram(part))))
      return wrap(html.join(''), withStyles)
    },

    async highlight(code: string, lang: string, withStyles: boolean): Promise<AppletRendered> {
      const part: FencePart = { kind: 'fence', lang, source: code.endsWith('\n') ? code : `${code}\n` }
      return wrap(await withHighlight((highlight) => renderFenceCode(part, highlight)), withStyles)
    },
  }
}
