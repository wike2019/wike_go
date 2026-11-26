<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CopyDocument, RefreshRight } from '@element-plus/icons-vue'
import { renderMarkdown } from '@/utils/markdown'
import type { ChatCitation, ChatMessage } from '@/types/aiChat'

const props = defineProps<{
  message: ChatMessage
  regenerating: boolean
  showRegenerate: boolean
}>()

const emit = defineEmits<{
  copy: [text: string]
  regenerate: []
  copyCode: [text: string]
}>()

const kbCitations = computed(() => props.message.citations?.filter((c) => c.kind === 'kb') ?? [])
const webCitations = computed(() => props.message.citations?.filter((c) => c.kind !== 'kb') ?? [])
const kbImages = computed(() => kbCitations.value.flatMap((c) => c.images ?? []))
const html = computed(() => (props.message.role === 'assistant' ? renderMarkdown(props.message.content, kbImages.value) : ''))
const thinking = ref(!props.message.content && !!props.message.reasoning)

watch(
  () => [props.message.content, props.message.reasoning ?? ''] as const,
  ([content, reasoning]) => {
    if (content) thinking.value = false
    else if (reasoning) thinking.value = true
  },
)

/** 同一文档的多个切片只靠标题分不清，补上最末级章节名 */
function kbLabel(c: ChatCitation) {
  const section = c.titlePath?.split(' > ').pop()
  return section && section !== c.title ? `${c.title} · ${section}` : c.title
}

function onToggle(event: Event) {
  const target = event.target
  if (target instanceof HTMLDetailsElement) thinking.value = target.open
}

function onClick(event: MouseEvent) {
  const target = event.target
  if (!(target instanceof HTMLElement)) return
  const button = target.closest('button[data-copy]')
  if (!button) return
  const code = button.closest('.md-code')?.querySelector('code')?.textContent ?? ''
  emit('copyCode', code)
}
</script>

<template>
  <article class="message" :class="message.role">
    <div v-if="message.role === 'user'" class="user">{{ message.content }}</div>
    <div v-else class="assistant">
      <div v-if="webCitations.length" class="sources">
        <span>已搜索到 {{ webCitations.length }} 个网页</span>
        <a v-for="(item, index) in webCitations" :key="item.url" :href="item.url" target="_blank" rel="noopener noreferrer">
          {{ index + 1 }}. {{ item.title }}
        </a>
      </div>
      <div v-else-if="kbCitations.length" class="sources">
        <span>参考了 {{ kbCitations.length }} 条知识库资料</span>
        <el-popover v-for="(item, index) in kbCitations" :key="item.chunkId ?? index" placement="bottom-start" :width="420" trigger="click">
          <template #reference>
            <button type="button" class="kb-source">{{ index + 1 }}. {{ kbLabel(item) }}</button>
          </template>
          <div class="kb-pop">
            <div class="kb-pop-title">{{ item.title }}</div>
            <div class="kb-pop-meta">
              <span v-if="item.titlePath">{{ item.titlePath }}</span>
              <span v-if="item.version">v{{ item.version }}</span>
              <span v-if="item.appliesTo">适用 {{ item.appliesTo }}</span>
              <span v-if="item.effectiveDate">生效 {{ item.effectiveDate }}</span>
              <span v-if="item.score">相关度 {{ item.score.toFixed(2) }}</span>
            </div>
            <div v-if="item.snippet" class="kb-pop-snippet">{{ item.snippet }}</div>
            <div v-if="item.images?.length" class="kb-pop-images">
              <el-image
                v-for="img in item.images"
                :key="img.id"
                :src="img.url"
                :preview-src-list="item.images.map((i) => i.url)"
                fit="contain"
                preview-teleported
              />
            </div>
            <a v-if="item.url" :href="item.url" target="_blank" rel="noopener noreferrer">查看来源</a>
          </div>
        </el-popover>
      </div>
      <p v-else-if="message.searching" class="searching">正在联网搜索…</p>
      <p v-else-if="message.kbSearching" class="searching">正在检索知识库…</p>
      <p v-if="message.searchNote" class="search-note">{{ message.searchNote }}</p>
      <details v-if="message.reasoning" class="think" :open="thinking" @toggle="onToggle">
        <summary>{{ message.content ? '已深度思考' : '思考中…' }}</summary>
        <p>{{ message.reasoning }}</p>
      </details>
      <div v-if="message.content" class="markdown" v-html="html" @click="onClick" />
      <span v-else-if="message.pending && !message.searching && !message.kbSearching" class="wait">正在思考</span>
      <p v-if="message.error" class="error">{{ message.error }}</p>
      <div v-if="!message.pending && (message.content || showRegenerate)" class="actions">
        <button v-if="message.content" type="button" aria-label="复制" @click="emit('copy', message.content)">
          <el-icon><CopyDocument /></el-icon>
        </button>
        <button v-if="showRegenerate" type="button" aria-label="重新生成" :disabled="regenerating" @click="emit('regenerate')">
          <el-icon><RefreshRight /></el-icon>
        </button>
      </div>
    </div>
  </article>
</template>

<style scoped>
.message {
  display: flex;
  margin: 0 auto 22px;
  max-width: 768px;
}

.message.user {
  justify-content: flex-end;
}

.user {
  max-width: min(100%, 560px);
  padding: 10px 16px;
  border-radius: 14px;
  background: #f4f4f5;
  white-space: pre-wrap;
  line-height: 1.7;
}

.assistant {
  width: 100%;
  min-width: 0;
}

.sources,
.searching,
.search-note {
  margin: 0 0 10px;
  color: #8a8f99;
  font-size: 13px;
}

.sources {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.sources a {
  max-width: 240px;
  overflow: hidden;
  padding: 4px 8px;
  border-radius: 8px;
  background: #f4f6ff;
  color: #4d6bfe;
  text-overflow: ellipsis;
  white-space: nowrap;
  text-decoration: none;
}

.sources a:hover,
.kb-source:hover {
  background: #e8edff;
}

.kb-source {
  max-width: 240px;
  overflow: hidden;
  padding: 4px 8px;
  border: 0;
  border-radius: 8px;
  background: #f4f6ff;
  color: #4d6bfe;
  font-size: 13px;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
}

.kb-pop {
  font-size: 13px;
  line-height: 1.6;
}

.kb-pop-title {
  font-weight: 600;
}

.kb-pop-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 2px 0 6px;
  color: #8a8f99;
  font-size: 12px;
}

.kb-pop-snippet {
  max-height: 200px;
  overflow: auto;
  white-space: pre-wrap;
  color: #1f2329;
}

.kb-pop-images {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}

.kb-pop-images .el-image {
  width: 96px;
  height: 96px;
  border-radius: 4px;
  background: #f4f4f5;
}

.search-note {
  color: #b88230;
}

.think {
  margin-bottom: 10px;
  color: #8a8f99;
  font-size: 13px;
}

.think summary {
  width: fit-content;
  cursor: pointer;
  list-style: none;
}

.think summary::-webkit-details-marker {
  display: none;
}

.think p {
  margin: 8px 0 0;
  padding-left: 12px;
  border-left: 2px solid #e6e8ee;
  white-space: pre-wrap;
  line-height: 1.7;
}

.markdown {
  line-height: 1.75;
  word-break: break-word;
}

.markdown :deep(p),
.markdown :deep(ul),
.markdown :deep(ol),
.markdown :deep(pre),
.markdown :deep(blockquote) {
  margin: 0.55em 0;
}

.markdown :deep(ul),
.markdown :deep(ol) {
  padding-left: 1.4em;
}

.markdown :deep(code) {
  padding: 0.1em 0.35em;
  border-radius: 4px;
  background: #f4f4f5;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 0.92em;
}

.markdown :deep(.md-code) {
  margin: 12px 0;
  overflow: hidden;
  border-radius: 10px;
  background: #f7f8fa;
}

.markdown :deep(.md-code-bar) {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 12px;
  color: #8a8f99;
  font-size: 12px;
}

.markdown :deep(.md-code-bar button) {
  border: 0;
  background: transparent;
  color: #4d6bfe;
  cursor: pointer;
}

.markdown :deep(.md-code pre) {
  margin: 0;
  padding: 0 12px 12px;
  overflow: auto;
}

.markdown :deep(.md-code code) {
  padding: 0;
  background: transparent;
}

.markdown :deep(a) {
  color: #4d6bfe;
}

.markdown :deep(.kb-image) {
  display: block;
  max-width: min(100%, 480px);
  margin: 8px 0;
  border-radius: 8px;
}

.markdown :deep(blockquote) {
  margin-left: 0;
  padding-left: 12px;
  border-left: 3px solid #e6e8ee;
  color: #646a73;
}

.wait::after {
  content: '';
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-left: 8px;
  border-radius: 50%;
  background: #4d6bfe;
  animation: blink 1s infinite;
}

.error {
  margin: 8px 0 0;
  color: var(--el-color-danger);
}

.actions {
  display: flex;
  gap: 4px;
  margin-top: 6px;
  opacity: 0;
}

.message:hover .actions,
.actions:focus-within {
  opacity: 1;
}

.actions button {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: #8a8f99;
  cursor: pointer;
}

.actions button:hover:not(:disabled) {
  background: #f4f4f5;
  color: #1f2329;
}

@keyframes blink {
  50% {
    opacity: 0.25;
  }
}
</style>
