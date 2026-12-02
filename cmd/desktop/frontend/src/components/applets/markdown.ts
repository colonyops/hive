import { renderGithubMarkdown } from '@hive/ui/lib/githubMarkdown'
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
]

const css = `
.hive-markdown {
  ${tokens.map((token) => `--color-${token}: var(--hv-${token});`).join('\n  ')}
  --color-kind-issue: var(--hv-severity-success);
  --color-kind-pr: var(--hv-accent);
  --font-mono: ui-monospace, Menlo, monospace;
  color: var(--hv-text);
  font-size: 0.84375rem;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
${markdownCSS}`

export function renderAppletMarkdown(source: string): { html: string; css: string } {
  return {
    html: `<div class="markdown-body hive-markdown">${renderGithubMarkdown(source)}</div>`,
    css,
  }
}
