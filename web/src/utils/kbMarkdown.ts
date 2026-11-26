import MarkdownIt from 'markdown-it'
import type { KbImageView } from '@/types/knowledge'

/** 知识库原文预览：不渲染 HTML；图片只显示后端已解析并签名的，其余显示为文字；块级元素带 data-line 用于定位切片 */
const md = new MarkdownIt({ html: false, linkify: true })

const SAFE_LINK = /^(https?:|mailto:|#)/i

md.core.ruler.push('kb_line', (state) => {
  for (const token of state.tokens) {
    if (token.map && token.nesting !== -1) token.attrSet('data-line', `${token.map[0] + 1}-${token.map[1]}`)
  }
})

md.renderer.rules.link_open = (tokens, idx, options, _env, self) => {
  const token = tokens[idx]
  if (!SAFE_LINK.test(String(token.attrGet('href') ?? ''))) token.attrs = (token.attrs ?? []).filter(([name]) => name !== 'href')
  token.attrSet('target', '_blank')
  token.attrSet('rel', 'noopener noreferrer')
  return self.renderToken(tokens, idx, options)
}

md.renderer.rules.fence = (tokens, idx) => {
  const token = tokens[idx]
  const line = String(token.attrGet('data-line') ?? '')
  return `<pre data-line="${escapeHtml(line)}"><code>${escapeHtml(token.content.replace(/\n$/, ''))}</code></pre>`
}

type RenderEnv = {
  resolve?: (src: string) => KbImageView | undefined
}

md.renderer.rules.image = (tokens, idx, _options, rawEnv) => {
  const env = rawEnv as RenderEnv | undefined
  const token = tokens[idx]
  const alt = token.content
  const image = env?.resolve?.(String(token.attrGet('src') ?? ''))
  if (!image?.url) {
    const reason = image?.reason ? `（${image.reason}）` : ''
    return `<span class="kb-img-missing">[图片${alt ? `：${escapeHtml(alt)}` : ''}${escapeHtml(reason)}]</span>`
  }
  const title = image.summary || alt
  return `<img src="${escapeHtml(image.url)}" alt="${escapeHtml(alt)}" title="${escapeHtml(title)}" loading="lazy" data-image-id="${image.imageId}">`
}

function escapeHtml(value: string): string {
  return value.replace(/[&<>"']/g, (char) => `&#${char.charCodeAt(0)};`)
}

/** 后端记录的图片地址最长 500 个字符，超出部分截断为「…」，如 data URI */
export function matchImage(images: KbImageView[], src: string): KbImageView | undefined {
  const value = src.trim()
  return images.find((img) => {
    if (img.dest === value) return true
    if (img.dest.endsWith('…')) return value.startsWith(img.dest.slice(0, -1))
    try {
      return decodeURI(img.dest) === decodeURI(value)
    } catch {
      return false
    }
  })
}

/** 把知识库文档正文转成可安全插入页面的 HTML */
export function renderKbMarkdown(body: string, images: KbImageView[]): string {
  const env: RenderEnv = { resolve: (src) => matchImage(images, src) }
  return md.render(body, env)
}

/** 判断 data-line（形如 3-8，行号从 1 开始，含首尾）是否与切片的行范围相交 */
export function lineInRange(attr: string | null, start: number, end: number): boolean {
  const [from, to] = (attr ?? '').split('-').map(Number)
  if (!from || !to) return false
  return from <= end && to >= start
}
