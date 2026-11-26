<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { User } from '@element-plus/icons-vue'
import type { MailAddress } from '@/types/mail'
import { formatAddress, mailKey, mergeAddresses, parseAddressList } from '@/utils/mail'

const COLLAPSED_COUNT = 24

const props = defineProps<{
  label: string
  /** 其他字段已使用的地址，同一地址只能出现一次 */
  taken: Set<string>
  disabled?: boolean
}>()
const list = defineModel<MailAddress[]>({ required: true })
const emit = defineEmits<{ pick: [] }>()

const text = ref('')
const expanded = ref(false)
const visible = computed(() => (expanded.value ? list.value : list.value.slice(0, COLLAPSED_COUNT)))

/** 把输入框中的文字解析为地址；返回是否有无效内容 */
function commit(source = text.value): boolean {
  const { valid, invalid } = parseAddressList(source)
  const { list: next, added, duplicated } = mergeAddresses(list.value, valid, props.taken)
  list.value = next
  text.value = invalid.join(', ')
  const notes: string[] = []
  if (duplicated) notes.push(`${duplicated} 个重复地址已忽略`)
  if (invalid.length) notes.push(`${invalid.length} 个地址格式不正确，已保留在输入框中`)
  if (notes.length) ElMessage[invalid.length ? 'warning' : 'info'](`${props.label}：${added ? `已添加 ${added} 个，` : ''}${notes.join('，')}`)
  return invalid.length > 0
}

function onKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  if (e.key === 'Enter' || e.key === ',' || e.key === ';' || e.key === '，' || e.key === '；') {
    e.preventDefault()
    commit()
  } else if (e.key === 'Backspace' && !text.value && list.value.length) {
    list.value = list.value.slice(0, -1)
  }
}

function onPaste(e: ClipboardEvent) {
  const pasted = e.clipboardData?.getData('text') ?? ''
  if (!/[,;，；\n\s]/.test(pasted.trim())) return
  e.preventDefault()
  commit(`${text.value} ${pasted}`)
}

function remove(a: MailAddress) {
  list.value = list.value.filter((x) => mailKey(x.email) !== mailKey(a.email))
}

function clear() {
  list.value = []
  expanded.value = false
}

defineExpose({ commit, pending: () => text.value.trim() !== '' })
</script>

<template>
  <div class="recipient-input" :class="{ disabled }">
    <div class="chips">
      <el-tooltip v-for="a in visible" :key="a.email" :content="formatAddress(a)" placement="top" :show-after="400">
        <el-tag :type="a.userId ? 'primary' : 'info'" :closable="!disabled" disable-transitions class="chip" @close="remove(a)">
          {{ a.name || a.email }}<span v-if="a.name" class="chip-email">{{ a.email }}</span>
        </el-tag>
      </el-tooltip>
      <el-button v-if="list.length > COLLAPSED_COUNT" link type="primary" size="small" @click="expanded = !expanded">
        {{ expanded ? '收起' : `展开全部（还有 ${list.length - COLLAPSED_COUNT} 个）` }}
      </el-button>
      <input
        v-model="text"
        class="chip-input"
        :disabled="disabled"
        :placeholder="list.length ? '' : '输入邮箱后回车，可粘贴以逗号、分号或换行分隔的多个地址'"
        @keydown="onKeydown"
        @paste="onPaste"
        @blur="text.trim() && commit()"
      />
    </div>
    <div class="side">
      <span class="count">{{ list.length }} 人</span>
      <el-button size="small" :icon="User" :disabled="disabled" @click="emit('pick')">选择</el-button>
      <el-button v-if="list.length" size="small" link :disabled="disabled" @click="clear">清空</el-button>
    </div>
  </div>
</template>

<style scoped>
.recipient-input {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
  min-height: 32px;
  padding: 3px 8px;
  border: 1px solid var(--el-border-color);
  border-radius: var(--el-border-radius-base);
  background: var(--el-fill-color-blank);
  transition: border-color 0.2s;
}

.recipient-input:focus-within {
  border-color: var(--el-color-primary);
}

.recipient-input.disabled {
  background: var(--el-disabled-bg-color);
}

.chips {
  flex: 1;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
  min-width: 0;
  max-height: 160px;
  overflow-y: auto;
}

.chip {
  max-width: 280px;
}

.chip :deep(.el-tag__content) {
  overflow: hidden;
  text-overflow: ellipsis;
}

.chip-email {
  margin-left: 4px;
  opacity: 0.7;
}

.chip-input {
  flex: 1;
  min-width: 180px;
  height: 24px;
  border: none;
  outline: none;
  background: transparent;
  font-size: 14px;
  color: var(--el-text-color-regular);
}

.chip-input::placeholder {
  color: var(--el-text-color-placeholder);
}

.side {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  height: 24px;
}

.count {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-right: 4px;
}

.side .el-button + .el-button {
  margin-left: 0;
}
</style>
