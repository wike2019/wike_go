<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { joinPath } from '@/router/menuRoutes'
import { useWorkflowStore } from '@/stores/workflow'
import type { Menu } from '@/types/menu'

const props = defineProps<{
  menu: Menu
  basePath: string
}>()

const fullPath = computed(() => joinPath(props.basePath, props.menu.path))
const visibleChildren = computed(() => (props.menu.children ?? []).filter((c) => !c.hidden))

/** 工作流「待我审批」菜单显示待办数量 */
const isTodo = props.menu.name === 'wfTodo'
const workflow = useWorkflowStore()
onMounted(() => isTodo && workflow.subscribe())
onBeforeUnmount(() => isTodo && workflow.unsubscribe())
</script>

<template>
  <el-sub-menu v-if="visibleChildren.length" :index="fullPath">
    <template #title>
      <el-icon v-if="menu.meta.icon"><component :is="menu.meta.icon" /></el-icon>
      <span>{{ menu.meta.title }}</span>
    </template>
    <SidebarItem
      v-for="child in visibleChildren"
      :key="child.id"
      :menu="child"
      :base-path="fullPath"
    />
  </el-sub-menu>
  <el-menu-item v-else :index="fullPath">
    <el-icon v-if="menu.meta.icon"><component :is="menu.meta.icon" /></el-icon>
    <template #title>
      <span>{{ menu.meta.title }}</span>
      <span v-if="isTodo && workflow.todoCount" class="todo-badge">{{ workflow.todoCount > 99 ? '99+' : workflow.todoCount }}</span>
    </template>
  </el-menu-item>
</template>

<style scoped>
.todo-badge {
  display: inline-block;
  min-width: 18px;
  height: 18px;
  margin-left: 8px;
  padding: 0 5px;
  border-radius: 9px;
  background: var(--el-color-danger);
  color: #fff;
  font-size: 11px;
  line-height: 18px;
  text-align: center;
}
</style>
