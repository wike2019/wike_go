<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Collection, Expand, Filter, Fold, Search, Top } from '@element-plus/icons-vue'
import {
  deleteChatSession,
  getChatKbOptions,
  getChatKnowledgeBases,
  getChatMessages,
  getChatMeta,
  getChatSessions,
  renameChatSession,
  streamChat,
  type ChatKbOptions,
  type ChatStreamBody,
} from '@/api/aiChat'
import type { ChatKnowledgeBase, ChatMessage, ChatMeta, ChatSession } from '@/types/aiChat'
import type { KbFilters, KbMetadataOptions } from '@/types/knowledge'
import MessageBubble from './components/MessageBubble.vue'
import SessionSidebar from './components/SessionSidebar.vue'

const SEARCH_KEY = 'wike:ai-chat-search'
const KB_KEY = 'wike:ai-chat-kb'

const suggestions = ['用简单的话解释什么是大模型', '帮我写一封请假邮件', '给下面这段话改得更通顺：今天天气很好我们去公园']

const meta = ref<ChatMeta>({ configured: false, model: '' })
const sessions = ref<ChatSession[]>([])
const currentId = ref<number | null>(null)
const messages = ref<ChatMessage[]>([])
const draft = ref('')
const webSearch = ref(localStorage.getItem(SEARCH_KEY) === '1')
const knowledgeBases = ref<ChatKnowledgeBase[]>([])
const kbId = ref<number | undefined>(Number(localStorage.getItem(KB_KEY)) || undefined)
const kbOptions = ref<KbMetadataOptions>()
const kbFilters = ref<{ tags: string[]; category: string; appliesTo: string }>({ tags: [], category: '', appliesTo: '' })
const streaming = ref(false)
const loadingMessages = ref(false)
const messageLoadFailed = ref(false)
const sidebarOpen = ref(window.matchMedia('(min-width: 961px)').matches)
const stickToBottom = ref(true)
const scroller = useTemplateRef('scroller')
const composer = useTemplateRef('composer')
let stopCtrl: AbortController | undefined
let messageCtrl: AbortController | undefined
let messageRevision = 0
let disposed = false

const current = computed(() => sessions.value.find((item) => item.id === currentId.value))
const canSend = computed(() => draft.value.trim().length > 0 && !streaming.value && !loadingMessages.value && !messageLoadFailed.value)
const currentKb = computed(() => knowledgeBases.value.find((kb) => kb.id === kbId.value))
const filterCount = computed(() => kbFilters.value.tags.length + (kbFilters.value.category ? 1 : 0) + (kbFilters.value.appliesTo ? 1 : 0))

onMounted(async () => {
  const [info, list] = await Promise.all([getChatMeta(), getChatSessions()])
  if (disposed) return
  meta.value = info
  sessions.value = list
  const bases = await getChatKnowledgeBases().catch(() => [])
  if (disposed) return
  knowledgeBases.value = bases
  if (kbId.value && !currentKb.value) kbId.value = undefined
  else if (kbId.value) loadKbOptions(kbId.value)
})

onBeforeUnmount(() => {
  disposed = true
  messageRevision++
  messageCtrl?.abort()
  stopCtrl?.abort()
})

watch(webSearch, (on) => {
  localStorage.setItem(SEARCH_KEY, on ? '1' : '0')
  if (on) kbId.value = undefined
})

// 知识库问答与联网搜索互斥；切换知识库时清空过滤条件
watch(kbId, (id) => {
  if (id) localStorage.setItem(KB_KEY, String(id))
  else localStorage.removeItem(KB_KEY)
  kbFilters.value = { tags: [], category: '', appliesTo: '' }
  kbOptions.value = undefined
  if (!id) return
  webSearch.value = false
  loadKbOptions(id)
})

function loadKbOptions(id: number) {
  getChatKbOptions(id)
    .then((o) => {
      if (!disposed && kbId.value === id) kbOptions.value = o
    })
    .catch(() => undefined)
}

function kbRequest(): ChatKbOptions {
  if (!kbId.value) return {}
  const f: KbFilters = {}
  if (kbFilters.value.tags.length) f.tags = kbFilters.value.tags
  if (kbFilters.value.category) f.category = kbFilters.value.category
  if (kbFilters.value.appliesTo) f.appliesTo = kbFilters.value.appliesTo
  return { kbId: kbId.value, kbFilters: f }
}
watch(messages, () => nextTick(scrollToBottom), { deep: true })

function scrollToBottom() {
  const el = scroller.value
  if (el && stickToBottom.value) el.scrollTop = el.scrollHeight
}

function onScroll() {
  const el = scroller.value
  if (!el) return
  stickToBottom.value = el.scrollHeight - el.scrollTop - el.clientHeight < 80
}

function focusComposer() {
  nextTick(() => composer.value?.focus())
}

async function loadSessions() {
  const result = await getChatSessions()
  if (!disposed) sessions.value = result
}

async function openSession(id: number) {
  if (streaming.value) {
    ElMessage.info('请先停止当前回复')
    return
  }
  if (window.matchMedia('(max-width: 960px)').matches) sidebarOpen.value = false
  if (currentId.value === id && !messageLoadFailed.value) return
  const revision = ++messageRevision
  messageCtrl?.abort()
  const controller = new AbortController()
  messageCtrl = controller
  currentId.value = id
  messages.value = []
  loadingMessages.value = true
  messageLoadFailed.value = false
  try {
    const result = await getChatMessages(id, controller.signal)
    if (disposed || revision !== messageRevision) return
    messages.value = result
    const lastAsk = [...result].reverse().find((item) => item.role === 'user')
    if (lastAsk?.kbId && knowledgeBases.value.some((kb) => kb.id === lastAsk.kbId)) {
      kbId.value = lastAsk.kbId
    }
    stickToBottom.value = true
    focusComposer()
  } catch {
    if (!disposed && revision === messageRevision && !controller.signal.aborted) messageLoadFailed.value = true
  } finally {
    if (revision === messageRevision) {
      loadingMessages.value = false
      messageCtrl = undefined
    }
  }
}

function createChat() {
  if (streaming.value) {
    ElMessage.info('请先停止当前回复')
    return
  }
  messageRevision++
  messageCtrl?.abort()
  messageCtrl = undefined
  loadingMessages.value = messageLoadFailed.value = false
  currentId.value = null
  messages.value = []
  draft.value = ''
  if (window.matchMedia('(max-width: 960px)').matches) sidebarOpen.value = false
  focusComposer()
}

async function rename(session: ChatSession) {
  try {
    const { value } = await ElMessageBox.prompt('对话标题', '重命名', {
      inputValue: session.title,
      inputValidator: (text) => {
        const title = text.trim()
        if (!title) return '标题不能为空'
        if ([...title].length > 32) return '标题不能超过32个字符'
        return true
      },
      confirmButtonText: '保存',
      cancelButtonText: '取消',
    })
    await renameChatSession(session.id, value.trim())
    await loadSessions()
  } catch {
    // 取消重命名
  }
}

async function remove(session: ChatSession) {
  if (streaming.value && session.id === currentId.value) {
    ElMessage.info('请先停止当前回复')
    return
  }
  const confirmed = await ElMessageBox.confirm(`删除对话「${session.title}」？`, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return
  await deleteChatSession(session.id)
  if (currentId.value === session.id) createChat()
  await loadSessions()
}

function onComposerKeydown(event: KeyboardEvent) {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing) return
  event.preventDefault()
  void send()
}

async function send(text = draft.value) {
  const content = text.trim()
  if (!content || streaming.value || loadingMessages.value || messageLoadFailed.value) return
  if (!meta.value.configured) {
    ElMessage.warning('请先在系统配置中启用查询模型')
    return
  }
  const fromDraft = content === draft.value.trim()
  const snapshot = draft.value
  if (fromDraft) draft.value = ''
  const sessionId = currentId.value ?? undefined
  const kb = kbRequest()
  const useSearch = webSearch.value && !kb.kbId
  const user: ChatMessage = {
    id: -Date.now(),
    sessionId: sessionId ?? 0,
    role: 'user',
    content,
    webSearch: useSearch,
    kbId: kb.kbId,
    createdAt: new Date().toISOString(),
  }
  const assistant = reactive<ChatMessage>({
    id: -Date.now() - 1,
    sessionId: sessionId ?? 0,
    role: 'assistant',
    content: '',
    createdAt: new Date().toISOString(),
    pending: true,
    searching: useSearch,
    kbSearching: !!kb.kbId,
  })
  messages.value = [...messages.value, user, assistant]
  stickToBottom.value = true
  await runStream({ sessionId, content, search: useSearch, ...kb }, assistant, () => {
    messages.value = messages.value.filter((item) => item.id !== user.id && item.id !== assistant.id)
    if (fromDraft) draft.value = snapshot
  })
}

async function regenerate() {
  if (!currentId.value || streaming.value || loadingMessages.value || messageLoadFailed.value) return
  const last = messages.value.at(-1)
  const previous = last?.role === 'assistant'
    ? { content: last.content, reasoning: last.reasoning, error: last.error, citations: last.citations, searchNote: last.searchNote }
    : undefined
  const assistant: ChatMessage = last?.role === 'assistant'
    ? last
    : reactive<ChatMessage>({ id: -Date.now(), sessionId: currentId.value, role: 'assistant', content: '', createdAt: new Date().toISOString() })
  assistant.content = ''
  assistant.reasoning = ''
  assistant.error = ''
  assistant.citations = undefined
  assistant.searchNote = ''
  const kb = kbRequest()
  const useSearch = webSearch.value && !kb.kbId
  assistant.searching = useSearch
  assistant.kbSearching = !!kb.kbId
  assistant.pending = true
  if (last?.role !== 'assistant') messages.value = [...messages.value, assistant]
  await runStream({ regenerateId: currentId.value, search: useSearch, ...kb }, assistant, () => {
    if (!previous) {
      messages.value = messages.value.filter((item) => item.id !== assistant.id)
      return
    }
    assistant.content = previous.content
    assistant.reasoning = previous.reasoning
    assistant.error = previous.error
    assistant.citations = previous.citations
    assistant.searchNote = previous.searchNote
    assistant.searching = false
    assistant.kbSearching = false
  })
}

async function runStream(
  body: ChatStreamBody,
  assistant: ChatMessage,
  rollback: () => void,
) {
  streaming.value = true
  const controller = new AbortController()
  stopCtrl = controller
  let accepted = false
  try {
    await streamChat(body, (event) => {
      if (disposed) return
      if (event.type === 'session' && event.id) {
        accepted = true
        currentId.value = event.id
        if (!sessions.value.some((item) => item.id === event.id)) {
          sessions.value = [{ id: event.id, title: event.title || '新对话', createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() }, ...sessions.value]
        }
      } else if (event.type === 'search') {
        accepted = true
        assistant.searching = false
        assistant.citations = event.results ?? []
        assistant.searchNote = event.message || ''
      } else if (event.type === 'knowledge') {
        accepted = true
        assistant.kbSearching = false
        assistant.citations = event.results ?? []
        assistant.searchNote = [event.message, ...(event.degraded ?? [])].filter(Boolean).join('；')
      } else if (event.type === 'delta') {
        accepted = true
        assistant.content += event.content ?? ''
        assistant.reasoning = (assistant.reasoning ?? '') + (event.reasoning ?? '')
      } else if (event.type === 'done' && event.messageId) {
        assistant.id = event.messageId
        assistant.pending = false
      } else if (event.type === 'error') {
        assistant.error = event.message || '回复失败'
        assistant.pending = false
      }
    }, controller.signal)
  } catch (error) {
    if (!disposed) {
      const message = error instanceof Error && error.name !== 'AbortError' ? error.message : '回复超时'
      if (!accepted) {
        rollback()
        if (!controller.signal.aborted) ElMessage.error(message)
      } else if (!controller.signal.aborted) {
        assistant.error = message
      }
    }
  } finally {
    assistant.pending = false
    assistant.kbSearching = false
    if (!disposed) {
      const sid = currentId.value
      await loadSessions().catch(() => undefined)
      if (!disposed && sid && currentId.value === sid) await syncMessages(sid, assistant)
      if (!disposed) focusComposer()
    }
    streaming.value = false
    stopCtrl = undefined
  }
}

function stop() {
  stopCtrl?.abort()
}

async function syncMessages(id: number, assistant: ChatMessage) {
  try {
    const remote = await getChatMessages(id)
    if (disposed || currentId.value !== id) return
    const remoteLast = remote.at(-1)
    if (assistant.content && remoteLast?.role !== 'assistant') return
    const errorText = assistant.error
    const note = assistant.searchNote
    messages.value = remote
    const last = messages.value.at(-1)
    if (last?.role === 'assistant') {
      if (errorText) last.error = errorText
      if (note) last.searchNote = note
    }
  } catch {
    // 保留页面上已经显示的内容
  }
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制')
  } catch {
    ElMessage.error('复制失败')
  }
}

function isLastAssistant(message: ChatMessage): boolean {
  return message.role === 'assistant' && messages.value.at(-1) === message
}
</script>

<template>
  <div class="ai-chat">
    <SessionSidebar
      :sessions="sessions"
      :current-id="currentId"
      :open="sidebarOpen"
      @select="openSession"
      @create="createChat"
      @rename="rename"
      @remove="remove"
    />
    <button v-if="sidebarOpen" type="button" class="mobile-backdrop" aria-label="关闭对话列表" @click="sidebarOpen = false" />

    <section class="main">
      <header class="topbar">
        <button type="button" class="icon-btn" :aria-label="sidebarOpen ? '收起对话列表' : '展开对话列表'" @click="sidebarOpen = !sidebarOpen">
          <el-icon><Fold v-if="sidebarOpen" /><Expand v-else /></el-icon>
        </button>
        <span class="current-title">{{ current?.title || '大模型聊天' }}</span>
        <span v-if="meta.model" class="model">{{ meta.model }}</span>
      </header>

      <div ref="scroller" class="messages" @scroll="onScroll">
        <div v-if="loadingMessages" class="welcome" role="status">正在加载对话…</div>
        <div v-else-if="messageLoadFailed" class="welcome" role="alert">
          <p>消息加载失败，请重试</p>
          <el-button @click="currentId && openSession(currentId)">重试</el-button>
        </div>
        <div v-else-if="!messages.length" class="welcome">
          <h2>今天有什么可以帮你？</h2>
          <p v-if="meta.configured && currentKb">基于知识库「{{ currentKb.name }}」回答，没有找到相关资料时会如实告知</p>
          <p v-else-if="meta.configured">向 {{ meta.model }} 提问，回答会逐字显示</p>
          <p v-else class="warn">尚未配置查询模型。请让管理员在「系统配置」的 AI 配置中填写接口地址和模型名称。</p>
          <div class="suggestions">
            <button v-for="item in suggestions" :key="item" type="button" @click="send(item)">{{ item }}</button>
          </div>
        </div>
        <MessageBubble
          v-for="message in messages"
          :key="message.id + message.role"
          :message="message"
          :regenerating="streaming"
          :show-regenerate="isLastAssistant(message)"
          @copy="copyText"
          @copy-code="copyText"
          @regenerate="regenerate"
        />
      </div>

      <div class="composer-wrap">
        <div class="composer">
          <el-input
            ref="composer"
            v-model="draft"
            type="textarea"
            :autosize="{ minRows: 1, maxRows: 8 }"
            resize="none"
            placeholder="给大模型发送消息"
            @keydown="onComposerKeydown"
          />
          <div class="composer-bar">
            <div class="tools">
              <button
                type="button"
                class="search-toggle"
                :class="{ on: webSearch }"
                :aria-pressed="webSearch"
                @click="webSearch = !webSearch"
              >
                <el-icon><Search /></el-icon>
                联网搜索
              </button>
              <el-select
                v-if="knowledgeBases.length"
                v-model="kbId"
                clearable
                filterable
                size="small"
                placeholder="知识库"
                class="kb-select"
                :class="{ on: kbId }"
                :disabled="streaming"
              >
                <template #prefix><el-icon><Collection /></el-icon></template>
                <el-option v-for="kb in knowledgeBases" :key="kb.id" :value="kb.id" :label="kb.name">
                  <span>{{ kb.name }}</span>
                  <span class="kb-count">{{ kb.docCount }} 篇</span>
                </el-option>
              </el-select>
              <el-popover v-if="kbId" placement="top-start" :width="300" trigger="click">
                <template #reference>
                  <button type="button" class="search-toggle" :class="{ on: filterCount }">
                    <el-icon><Filter /></el-icon>
                    {{ filterCount ? `过滤 ${filterCount}` : '过滤' }}
                  </button>
                </template>
                <el-form label-width="68px" size="small" class="kb-filter">
                  <el-form-item label="标签">
                    <el-select v-model="kbFilters.tags" multiple filterable collapse-tags placeholder="任一标签">
                      <el-option v-for="t in kbOptions?.tags ?? []" :key="t" :value="t" :label="t" />
                    </el-select>
                  </el-form-item>
                  <el-form-item label="分类">
                    <el-select v-model="kbFilters.category" clearable filterable placeholder="全部">
                      <el-option v-for="c in kbOptions?.categories ?? []" :key="c" :value="c" :label="c" />
                    </el-select>
                  </el-form-item>
                  <el-form-item label="适用版本">
                    <el-select v-model="kbFilters.appliesTo" clearable filterable placeholder="全部">
                      <el-option v-for="v in kbOptions?.appliesTo ?? []" :key="v" :value="v" :label="v" />
                    </el-select>
                  </el-form-item>
                </el-form>
              </el-popover>
            </div>
            <span class="keys">Enter 发送，Shift + Enter 换行</span>
            <button v-if="streaming" type="button" class="send" aria-label="停止生成" @click="stop">
              <i class="square" />
            </button>
            <button v-else type="button" class="send" aria-label="发送" :disabled="!canSend" @click="send()">
              <el-icon><Top /></el-icon>
            </button>
          </div>
        </div>
        <p class="hint">内容由 AI 生成，请仔细甄别</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.ai-chat {
  position: relative;
  display: flex;
  height: calc(100vh - 56px - 32px);
  min-height: 560px;
  margin: -16px;
  overflow: hidden;
  background: #fff;
  color: #1f2329;
}

.main {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
}

.topbar {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 52px;
  padding: 0 16px;
  flex-shrink: 0;
}

.icon-btn,
.send {
  display: flex;
  align-items: center;
  justify-content: center;
  border: 0;
  cursor: pointer;
}

.icon-btn {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: transparent;
  color: #646a73;
}

.icon-btn:hover {
  background: #f4f4f5;
}

.current-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 600;
}

.model {
  margin-left: auto;
  padding: 2px 8px;
  border-radius: 999px;
  background: #f4f6ff;
  color: #4d6bfe;
  font-size: 12px;
}

.messages {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 12px 20px 8px;
}

.welcome {
  max-width: 720px;
  margin: 12vh auto 0;
  text-align: center;
}

.welcome h2 {
  margin: 0;
  font-size: 30px;
  font-weight: 600;
  background: linear-gradient(90deg, #4d6bfe, #7a5af8);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.welcome p {
  margin: 12px 0 0;
  color: #8a8f99;
}

.welcome .warn {
  color: #b88230;
}

.suggestions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
  margin-top: 28px;
}

.suggestions button {
  max-width: 100%;
  padding: 10px 14px;
  border: 1px solid #eceef2;
  border-radius: 12px;
  background: #fff;
  color: #1f2329;
  cursor: pointer;
}

.suggestions button:hover {
  border-color: #c9d4ff;
  background: #f7f8ff;
}

.composer-wrap {
  flex-shrink: 0;
  padding: 8px 20px 14px;
}

.composer {
  max-width: 768px;
  margin: 0 auto;
  padding: 12px 12px 8px;
  border: 1px solid #e6e8ee;
  border-radius: 18px;
  background: #fff;
  box-shadow: 0 8px 24px rgba(31, 35, 41, 0.06);
}

.composer:focus-within {
  border-color: #c9d4ff;
}

.composer :deep(.el-textarea__inner) {
  padding: 0 4px;
  border: 0;
  box-shadow: none;
  background: transparent;
  line-height: 1.6;
}

.composer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 8px;
  color: #a0a6b1;
  font-size: 12px;
}

.search-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid #e6e8ee;
  border-radius: 999px;
  background: #fff;
  color: #646a73;
  font-size: 13px;
  cursor: pointer;
}

.search-toggle.on {
  border-color: #c9d4ff;
  background: #f4f6ff;
  color: #4d6bfe;
}

.tools {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.kb-select {
  width: 150px;
}

.kb-select :deep(.el-select__wrapper) {
  border-radius: 999px;
  min-height: 28px;
}

.kb-select.on :deep(.el-select__wrapper) {
  background: #f4f6ff;
  box-shadow: 0 0 0 1px #c9d4ff inset;
}

.kb-count {
  float: right;
  margin-left: 12px;
  color: #a0a6b1;
  font-size: 12px;
}

.kb-filter :deep(.el-form-item) {
  margin-bottom: 10px;
}

@media (max-width: 640px) {
  .keys {
    display: none;
  }
}

.send {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: #4d6bfe;
  color: #fff;
}

.send:disabled {
  background: #d5d8e0;
  cursor: not-allowed;
}

.square {
  width: 10px;
  height: 10px;
  border-radius: 2px;
  background: #fff;
}

.hint {
  max-width: 768px;
  margin: 8px auto 0;
  color: #b0b4bc;
  font-size: 12px;
  text-align: center;
}

.mobile-backdrop {
  display: none;
}

@media (max-width: 960px) {
  .mobile-backdrop {
    display: block;
    position: absolute;
    z-index: 3;
    inset: 0;
    border: 0;
    background: rgba(0, 0, 0, 0.2);
  }
}
</style>
