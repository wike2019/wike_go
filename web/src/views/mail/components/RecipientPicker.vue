<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef } from 'vue'
import { ElMessage } from 'element-plus'
import { Search } from '@element-plus/icons-vue'
import { expandMailGroups, getMailGroups, searchMailUsers } from '@/api/mail'
import type { MailAddress, MailGroup, MailUser } from '@/types/mail'
import { userToAddress } from '@/utils/mail'

const emit = defineEmits<{ confirm: [addresses: MailAddress[]] }>()

const visible = ref(false)
const title = ref('')
const tab = ref<'users' | 'depts' | 'roles'>('users')
const tableRef = useTemplateRef('tableRef')
const treeRef = useTemplateRef('treeRef')

const keyword = ref('')
const users = ref<MailUser[]>([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
/** 跨页、跨搜索保留已勾选的用户 */
const picked = ref(new Map<number, MailUser>())

const groupsLoaded = ref(false)
const depts = ref<MailGroup[]>([])
const roles = ref<MailGroup[]>([])
const deptIds = ref<number[]>([])
const roleIds = ref<number[]>([])
const withChildren = ref(true)
const confirming = ref(false)

const summary = computed(() => {
  const parts = []
  if (picked.value.size) parts.push(`${picked.value.size} 个用户`)
  if (deptIds.value.length) parts.push(`${deptIds.value.length} 个部门`)
  if (roleIds.value.length) parts.push(`${roleIds.value.length} 个角色`)
  return parts.length ? `已选 ${parts.join('、')}` : '未选择'
})

let searchTimer: ReturnType<typeof setTimeout> | undefined
let searchSeq = 0

async function loadUsers() {
  const seq = ++searchSeq
  loading.value = true
  try {
    const res = await searchMailUsers({ keyword: keyword.value.trim(), page: page.value, count: 20 })
    if (seq !== searchSeq) return
    users.value = res.data ?? []
    total.value = res.page?.sumCount ?? 0
    await nextTick()
    users.value.forEach((u) => tableRef.value?.toggleRowSelection(u, picked.value.has(u.id), false))
  } finally {
    if (seq === searchSeq) loading.value = false
  }
}

function onKeyword() {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    page.value = 1
    loadUsers()
  }, 300)
}

function onSelect(rows: MailUser[], row: MailUser) {
  const next = new Map(picked.value)
  if (rows.some((r) => r.id === row.id)) next.set(row.id, row)
  else next.delete(row.id)
  picked.value = next
}

function onSelectAll(rows: MailUser[]) {
  const next = new Map(picked.value)
  const ids = new Set(rows.map((r) => r.id))
  users.value.filter((u) => u.hasEmail).forEach((u) => (ids.has(u.id) ? next.set(u.id, u) : next.delete(u.id)))
  picked.value = next
}

async function loadGroups() {
  if (groupsLoaded.value) return
  const res = await getMailGroups()
  depts.value = res.depts
  roles.value = res.roles
  groupsLoaded.value = true
}

function open(label: string) {
  title.value = `选择${label}`
  visible.value = true
  tab.value = 'users'
  keyword.value = ''
  page.value = 1
  picked.value = new Map()
  deptIds.value = []
  roleIds.value = []
  treeRef.value?.setCheckedKeys([])
  loadUsers()
  loadGroups().catch(() => undefined)
}

function onDeptCheck() {
  deptIds.value = (treeRef.value?.getCheckedKeys(false) ?? []) as number[]
}

async function confirm() {
  confirming.value = true
  try {
    const out = [...picked.value.values()].map(userToAddress)
    if (deptIds.value.length || roleIds.value.length) {
      const expanded = await expandMailGroups(deptIds.value, roleIds.value, withChildren.value)
      if (!expanded.length) ElMessage.info('所选部门或角色中没有可发送的成员（需启用且有邮箱，并在您的数据范围内）')
      out.push(...expanded.map(userToAddress))
    }
    emit('confirm', out)
    visible.value = false
  } finally {
    confirming.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="title" width="720px" append-to-body destroy-on-close>
    <el-tabs v-model="tab">
      <el-tab-pane label="按用户" name="users">
        <el-input v-model="keyword" :prefix-icon="Search" placeholder="搜索昵称、用户名或邮箱" clearable @input="onKeyword" />
        <el-table
          ref="tableRef"
          v-loading="loading"
          :data="users"
          row-key="id"
          height="320"
          class="user-table"
          @select="onSelect"
          @select-all="onSelectAll"
        >
          <el-table-column type="selection" width="44" :selectable="(row: MailUser) => row.hasEmail" />
          <el-table-column label="昵称" min-width="120">
            <template #default="{ row }">{{ row.nickname || '—' }}</template>
          </el-table-column>
          <el-table-column prop="username" label="用户名" min-width="120" />
          <el-table-column label="邮箱" min-width="200">
            <template #default="{ row }">
              <span v-if="row.hasEmail">{{ row.email }}</span>
              <el-tooltip v-else content="该用户未填写有效邮箱，可在「用户管理」中补充" placement="top">
                <el-tag type="info" size="small" disable-transitions>未填写邮箱</el-tag>
              </el-tooltip>
            </template>
          </el-table-column>
        </el-table>
        <el-pagination
          v-model:current-page="page"
          class="pagination"
          small
          layout="total, prev, pager, next"
          :page-size="20"
          :total="total"
          @current-change="loadUsers"
        />
      </el-tab-pane>
      <el-tab-pane label="按部门" name="depts">
        <div class="group-bar">
          <el-checkbox v-model="withChildren">包含下级部门</el-checkbox>
          <span class="hint">括号内为可发送的成员数（不含下级）</span>
        </div>
        <el-scrollbar height="340px">
          <el-tree
            ref="treeRef"
            :data="depts"
            node-key="id"
            show-checkbox
            check-strictly
            default-expand-all
            :props="{ label: 'name', children: 'children' }"
            @check="onDeptCheck"
          >
            <template #default="{ data }">
              <span>{{ data.name }}</span><span class="count">（{{ data.count }}）</span>
            </template>
          </el-tree>
          <el-empty v-if="groupsLoaded && !depts.length" description="暂无部门" :image-size="60" />
        </el-scrollbar>
      </el-tab-pane>
      <el-tab-pane label="按角色" name="roles">
        <el-scrollbar height="370px">
          <el-checkbox-group v-model="roleIds" class="role-list">
            <el-checkbox v-for="r in roles" :key="r.id" :value="r.id" border>
              {{ r.name }}<span class="count">（{{ r.count }}）</span>
            </el-checkbox>
          </el-checkbox-group>
          <el-empty v-if="groupsLoaded && !roles.length" description="暂无角色" :image-size="60" />
        </el-scrollbar>
      </el-tab-pane>
    </el-tabs>
    <div class="scope-hint">可选用户受您的角色数据范围限制；部门和角色会展开为其中有邮箱的启用成员，重复地址自动去除。</div>
    <template #footer>
      <div class="footer">
        <span class="summary">{{ summary }}</span>
        <div>
          <el-button @click="visible = false">取消</el-button>
          <el-button type="primary" :loading="confirming" :disabled="summary === '未选择'" @click="confirm">添加</el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<style scoped>
.user-table {
  margin-top: 8px;
}

.pagination {
  margin-top: 8px;
  justify-content: flex-end;
}

.group-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 8px;
}

.hint,
.count,
.scope-hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.scope-hint {
  margin-top: 8px;
}

.role-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.role-list .el-checkbox {
  margin-right: 0;
}

.footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.summary {
  font-size: 13px;
  color: var(--el-text-color-regular);
}
</style>
