<script setup lang="ts">
import { nextTick, ref, useTemplateRef, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getMenuTree } from '@/api/menu'
import { getRoleApis, getRolePermission, saveRolePermission } from '@/api/role'
import { getAllApis } from '@/api/sysApi'
import { methodMeta, type Api } from '@/types/api'
import type { Menu } from '@/types/menu'
import type { Role } from '@/types/role'

/** 分组节点的 key 带前缀，与数字类型的 API ID 区分 */
interface ApiNode {
  key: string | number
  label: string
  api?: Api
  children?: ApiNode[]
}

const emit = defineEmits<{ saved: [] }>()

const treeRef = useTemplateRef('treeRef')
const apiTreeRef = useTemplateRef('apiTreeRef')
const activeTab = ref<'menu' | 'api'>('menu')
const apiTree = ref<ApiNode[]>([])
const apiKeyword = ref('')
const visible = ref(false)
const loading = ref(false)
const submitting = ref(false)
const ready = ref(false)
let loadVersion = 0
watch(visible, value => { if (!value) loadVersion++ })
const role = ref<Role>()
const menus = ref<Menu[]>([])
const granted = ref(new Set<number>())
const buttons = ref<Record<number, string[]>>({})
const parentOf = new Map<number, number>()

function collect(list: Menu[], fn: (m: Menu) => void) {
  list.forEach((m) => {
    fn(m)
    if (m.children) collect(m.children, fn)
  })
}

function syncGranted() {
  granted.value = new Set((treeRef.value?.getCheckedKeys() ?? []) as number[])
}

function buildApiTree(apis: Api[]): ApiNode[] {
  const byGroup = new Map<string, ApiNode[]>()
  apis.forEach((api) => {
    const list = byGroup.get(api.group) ?? []
    list.push({ key: api.id, label: api.description || api.path, api })
    byGroup.set(api.group, list)
  })
  return [...byGroup].map(([group, children]) => ({ key: `group:${group}`, label: group || '未分组', children }))
}

function filterApi(keyword: string, node: ApiNode) {
  if (!keyword) return true
  const text = node.api ? `${node.api.method} ${node.api.path} ${node.api.description}` : node.label
  return text.toLowerCase().includes(keyword.toLowerCase())
}

watch(apiKeyword, (keyword) => apiTreeRef.value?.filter(keyword))

async function open(target: Role) {
  if (submitting.value) return
  const version = ++loadVersion
  ready.value = false
  menus.value = []
  apiTree.value = []
  granted.value = new Set()
  buttons.value = {}
  parentOf.clear()
  role.value = target
  visible.value = true
  activeTab.value = 'menu'
  apiKeyword.value = ''
  loading.value = true
  try {
    const [tree, perm, apis, apiIds] = await Promise.all([
      getMenuTree(),
      getRolePermission(target.id),
      getAllApis(),
      getRoleApis(target.id),
    ])
    if (version !== loadVersion || !visible.value) return
    apiTree.value = buildApiTree(apis)
    parentOf.clear()
    const nextButtons: Record<number, string[]> = {}
    collect(tree, (m) => {
      parentOf.set(m.id, m.parentId)
      nextButtons[m.id] = [...(perm.buttons[m.id] ?? [])]
    })
    menus.value = tree
    buttons.value = nextButtons
    await nextTick()
    if (version !== loadVersion || !visible.value) return
    treeRef.value?.setCheckedKeys(perm.menuIds)
    apiTreeRef.value?.setCheckedKeys(apiIds)
    syncGranted()
    ready.value = true
  } catch {
    // The request layer reports the error; saving remains disabled until retry succeeds.
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

// 树为 check-strictly 模式以便原样回显"只授予父菜单"的情况，级联逻辑手动实现：
// 勾选时连带勾选子孙和祖先，取消时连带取消子孙
function handleCheck(data: Menu) {
  const tree = treeRef.value
  if (!tree) return
  const checked = tree.getCheckedKeys().includes(data.id)
  collect([data], (m) => tree.setChecked(m.id, checked, false))
  if (checked) {
    for (let pid = data.parentId; pid; pid = parentOf.get(pid) ?? 0) {
      tree.setChecked(pid, true, false)
    }
  }
  syncGranted()
}

async function handleSubmit() {
  if (!role.value || loading.value || !ready.value || submitting.value) return
  const menuIds = [...granted.value]
  const grantedButtons = Object.fromEntries(
    Object.entries(buttons.value).filter(([id, names]) => granted.value.has(Number(id)) && names.length),
  )
  const apiIds = ((apiTreeRef.value?.getCheckedKeys(true) ?? []) as Array<string | number>).filter(
    (key): key is number => typeof key === 'number',
  )
  submitting.value = true
  try {
    await saveRolePermission(role.value.id, { menuIds, buttons: grantedButtons, apiIds })
    ElMessage.success('权限已保存')
    visible.value = false
    emit('saved')
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-drawer v-model="visible" size="640px" :show-close="false" :close-on-click-modal="!submitting" :close-on-press-escape="!submitting" destroy-on-close>
    <template #header>
      <div class="drawer-header">
        <span class="drawer-title">设置权限 - {{ role?.name }}</span>
        <div>
          <el-button :disabled="submitting" @click="visible = false; loadVersion++">取 消</el-button>
          <el-button v-if="!loading && !ready" @click="role && open(role)">重试</el-button>
          <el-button type="primary" :disabled="loading || !ready" :loading="submitting" @click="handleSubmit">确 定</el-button>
        </div>
      </div>
    </template>

    <el-tabs v-model="activeTab" v-loading="loading">
      <el-tab-pane label="菜单权限" name="menu">
        <el-alert
          title="勾选菜单后才能分配它的可控按钮；勾选子菜单会自动勾选其父菜单"
          type="info"
          show-icon
          :closable="false"
          class="mb-16"
        />
        <el-tree
          ref="treeRef"
          :data="menus"
          node-key="id"
          show-checkbox
          check-strictly
          default-expand-all
          :expand-on-click-node="false"
          @check="handleCheck"
        >
          <template #default="{ data }">
            <div class="tree-node">
              <span class="node-title">
                <el-icon v-if="data.meta.icon"><component :is="data.meta.icon" /></el-icon>
                {{ data.meta.title }}
              </span>
              <el-checkbox-group
                v-if="data.buttons.length"
                v-model="buttons[data.id]"
                :disabled="!granted.has(data.id)"
                size="small"
                @click.stop
              >
                <el-checkbox v-for="b in data.buttons" :key="b.name" :value="b.name">
                  {{ b.desc || b.name }}
                </el-checkbox>
              </el-checkbox-group>
            </div>
          </template>
        </el-tree>
        <el-empty v-if="!loading && !menus.length" description="暂无菜单" />
      </el-tab-pane>

      <el-tab-pane label="API权限" name="api">
        <el-input v-model="apiKeyword" placeholder="按路径、方法或简介筛选" clearable class="mb-16" />
        <el-tree
          ref="apiTreeRef"
          :data="apiTree"
          node-key="key"
          show-checkbox
          default-expand-all
          :filter-node-method="filterApi"
          :expand-on-click-node="false"
        >
          <template #default="{ data }">
            <div v-if="data.api" class="api-node">
              <el-tag :type="methodMeta(data.api.method).tag" size="small" disable-transitions class="api-method">
                {{ data.api.method }}
              </el-tag>
              <span class="api-path">{{ data.api.path }}</span>
              <span class="api-desc">{{ data.api.description }}</span>
            </div>
            <span v-else class="node-title">{{ data.label }}（{{ data.children?.length ?? 0 }}）</span>
          </template>
        </el-tree>
        <el-empty v-if="!loading && !apiTree.length" description="暂无API" />
      </el-tab-pane>
    </el-tabs>
  </el-drawer>
</template>

<style scoped>
.drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.drawer-title {
  font-size: 18px;
  font-weight: 500;
  color: var(--el-text-color-primary);
}

.mb-16 {
  margin-bottom: 16px;
}

.tree-node {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 16px;
  min-width: 0;
}

.node-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.api-node {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.api-method {
  width: 60px;
  flex-shrink: 0;
}

.api-path {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.api-desc {
  flex-shrink: 0;
  margin-left: auto;
  padding-right: 8px;
  color: var(--el-text-color-secondary);
}

:deep(.el-tree-node__content) {
  height: auto;
  min-height: 32px;
  padding: 2px 0;
}
</style>
