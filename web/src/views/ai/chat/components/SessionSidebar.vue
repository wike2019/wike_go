<script setup lang="ts">
import { ChatDotRound, Delete, EditPen, MoreFilled, Plus } from '@element-plus/icons-vue'
import { groupSessions } from '@/utils/aiChat'
import type { ChatSession } from '@/types/aiChat'

defineProps<{
  sessions: ChatSession[]
  currentId: number | null
  open: boolean
}>()

const emit = defineEmits<{
  select: [id: number]
  create: []
  rename: [session: ChatSession]
  remove: [session: ChatSession]
}>()
</script>

<template>
  <aside class="sidebar" :class="{ open }">
    <button type="button" class="new-chat" @click="emit('create')">
      <el-icon><Plus /></el-icon>
      开启新对话
    </button>
    <el-scrollbar class="list">
      <p v-if="!sessions.length" class="empty">还没有对话</p>
      <section v-for="group in groupSessions(sessions)" :key="group.label" class="group">
        <h3>{{ group.label }}</h3>
        <div
          v-for="session in group.items"
          :key="session.id"
          class="session"
          :class="{ active: session.id === currentId }"
          @click="emit('select', session.id)"
        >
          <el-icon class="dot"><ChatDotRound /></el-icon>
          <span class="title">{{ session.title }}</span>
          <el-dropdown trigger="click" @command="(cmd: string) => (cmd === 'rename' ? emit('rename', session) : emit('remove', session))">
            <button type="button" class="more" aria-label="对话操作" @click.stop>
              <el-icon><MoreFilled /></el-icon>
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="rename" :icon="EditPen">重命名</el-dropdown-item>
                <el-dropdown-item command="remove" :icon="Delete">删除</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </section>
    </el-scrollbar>
  </aside>
</template>

<style scoped>
.sidebar {
  display: flex;
  flex-direction: column;
  width: 272px;
  flex-shrink: 0;
  background: #f7f8fa;
  border-right: 1px solid #eceef2;
}

.sidebar:not(.open) {
  display: none;
}

.new-chat {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 40px;
  margin: 16px 16px 8px;
  border: 1px solid #d9deea;
  border-radius: 12px;
  background: #fff;
  color: #4d6bfe;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
}

.new-chat:hover {
  border-color: #4d6bfe;
}

.list {
  flex: 1;
  min-height: 0;
  padding: 0 10px 12px;
}

.empty {
  margin: 24px 8px;
  color: var(--el-text-color-secondary);
  text-align: center;
}

.group h3 {
  margin: 14px 8px 6px;
  color: #8a8f99;
  font-size: 12px;
  font-weight: 500;
}

.session {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 38px;
  padding: 0 8px 0 10px;
  border-radius: 10px;
  color: #1f2329;
  cursor: pointer;
}

.session:hover,
.session.active {
  background: #fff;
}

.session.active {
  color: #4d6bfe;
  font-weight: 600;
}

.dot {
  flex-shrink: 0;
  color: #a0a6b1;
}

.session.active .dot {
  color: #4d6bfe;
}

.title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.more {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: #8a8f99;
  opacity: 0;
  cursor: pointer;
}

.session:hover .more,
.session.active .more,
.more:focus-visible {
  opacity: 1;
}

.more:hover {
  background: #f2f3f5;
}

@media (max-width: 960px) {
  .sidebar {
    position: absolute;
    z-index: 4;
    top: 0;
    bottom: 0;
    left: 0;
    transform: translateX(-100%);
    transition: transform 0.2s;
    box-shadow: none;
  }

  .sidebar.open {
    transform: none;
    box-shadow: 8px 0 24px rgba(31, 35, 41, 0.08);
  }
}
</style>
