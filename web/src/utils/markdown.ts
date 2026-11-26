import MarkdownIt from 'markdown-it'
import type { ChatImage } from '@/types/aiChat'

const md = new MarkdownIt({ html: false, linkify: true, breaks: true })

/** 知识库图片在回答中的地址，需换成带签名的地址才能显示 */
const KB_IMAGE_PATH = /^\/api\/v1\/kb\/images\/(\d+)$/

md.validateLink = (url: string) => {
  const value = url.trim().toLowerCase()
  return value.startsWith('https://') || value.startsWith('http://') || value.startsWith('mailto:') || KB_IMAGE_PATH.test(value)
}

md.renderer.rules.link_open = (tokens, idx, options, _env, self) => {
  const token = tokens[idx]
  if (KB_IMAGE_PATH.test(String(token.attrGet('href') ?? ''))) token.attrs = (token.attrs ?? []).filter(([name]) => name !== 'href')
  token.attrSet('target', '_blank')
  token.attrSet('rel', 'noopener noreferrer')
  return self.renderToken(tokens, idx, options)
}

type RenderEnv = {
  images?: ChatImage[]
}

/** 只显示本条回答引用的知识库图片，其他图片（包括外部图片）只显示替代文字 */
md.renderer.rules.image = (tokens, idx, _options, rawEnv) => {
  const env = rawEnv as RenderEnv | undefined
  const token = tokens[idx]
  const id = Number(KB_IMAGE_PATH.exec(String(token.attrGet('src') ?? '').trim())?.[1])
  const image = id ? env?.images?.find((img) => img.id === id) : undefined
  if (!image) return escapeHtml(token.content)
  return `<img class="kb-image" src="${escapeHtml(image.url)}" alt="${escapeHtml(token.content)}" loading="lazy">`
}

md.renderer.rules.fence = (tokens, idx) => {
  const token = tokens[idx]
  const lang = escapeHtml(token.info.trim().split(/\s+/)[0] ?? '')
  const code = escapeHtml(token.content.replace(/\n$/, ''))
  return `<div class="md-code"><div class="md-code-bar"><span>${lang || '代码'}</span><button type="button" data-copy>复制</button></div><pre><code>${code}</code></pre></div>`
}

function escapeHtml(value: string): string {
  return value.replace(/[&<>"']/g, (char) => {
    switch (char) {
      case '&':
        return '&amp;'
      case '<':
        return '&lt;'
      case '>':
        return '&gt;'
      case '"':
        return '&quot;'
      default:
        return '&#39;'
    }
  })
}

/** 把模型回复转成可安全插入页面的 HTML；images 为可显示的知识库图片 */
export function renderMarkdown(source: string, images?: ChatImage[]): string {
  const env: RenderEnv = { images }
  return md.render(source, env)
}
