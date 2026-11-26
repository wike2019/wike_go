<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import type { ChatMessage } from '@/types/meeting'

const props = defineProps<{ messages: ChatMessage[]; disabled?: boolean }>()
const emit = defineEmits<{ send: [text: string] }>()

const text = ref('')
const list = ref<HTMLElement>()

function submit() {
  if (!text.value.trim() || props.disabled) return
  emit('send', text.value)
  text.value = ''
}

function onKeydown(e: KeyboardEvent) {
  // 输入法组字过程中的回车不发送
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    submit()
  }
}

function formatTime(time: string) {
  return new Date(time).toLocaleTimeString('zh-CN', { hour12: false, hour: '2-digit', minute: '2-digit' })
}

watch(
  () => props.messages.length,
  async () => {
    await nextTick()
    list.value?.scrollTo({ top: list.value.scrollHeight })
  },
)
</script>

<template>
  <div class="chat">
    <div ref="list" class="messages">
      <div v-if="!messages.length" class="empty">暂无消息</div>
      <div v-for="m in messages" :key="m.id" class="message" :class="{ self: m.self }">
        <div class="meta">
          <span>{{ m.self ? '我' : m.name }}</span>
          <span>{{ formatTime(m.time) }}</span>
        </div>
        <div class="bubble">{{ m.text }}</div>
      </div>
    </div>
    <div class="composer">
      <el-input
        v-model="text"
        type="textarea"
        :rows="2"
        resize="none"
        maxlength="500"
        placeholder="输入消息，Enter 发送，Shift+Enter 换行"
        :disabled="disabled"
        @keydown="onKeydown"
      />
      <el-button type="primary" size="small" :disabled="disabled || !text.trim()" @click="submit">发送</el-button>
    </div>
  </div>
</template>

<style scoped>
.chat {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.messages {
  flex: 1;
  overflow-y: auto;
  padding: 12px;
}

.empty {
  margin-top: 40px;
  text-align: center;
  color: var(--el-text-color-placeholder);
}

.message {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  margin-bottom: 12px;
}

.message.self {
  align-items: flex-end;
}

.meta {
  display: flex;
  gap: 8px;
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.bubble {
  max-width: 90%;
  padding: 6px 10px;
  border-radius: 6px;
  background: var(--el-fill-color-light);
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 1.5;
}

.self .bubble {
  background: var(--el-color-primary-light-8);
}

.composer {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
  padding: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}
</style>
