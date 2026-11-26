<script setup lang="ts">
import { nextTick, ref, useTemplateRef, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getDeptTree } from '@/api/dept'
import { getRoleDataScope, saveRoleDataScope } from '@/api/role'
import type { Dept } from '@/types/dept'
import { DataScope, type Role } from '@/types/role'

const emit = defineEmits<{ saved: [] }>()

const treeRef = useTemplateRef('treeRef')
const visible = ref(false)
const loading = ref(false)
const submitting = ref(false)
const ready = ref(false)
let loadVersion = 0
watch(visible, value => { if (!value) loadVersion++ })
const role = ref<Role>()
const depts = ref<Dept[]>([])

function collect(list: Dept[], fn: (d: Dept) => void) {
  list.forEach((d) => {
    fn(d)
    if (d.children) collect(d.children, fn)
  })
}

async function open(target: Role) {
  if (submitting.value) return
  const version = ++loadVersion
  ready.value = false
  depts.value = []
  role.value = target
  visible.value = true
  loading.value = true
  try {
    const [tree, scope] = await Promise.all([getDeptTree(), getRoleDataScope(target.id)])
    if (version !== loadVersion || !visible.value) return
    depts.value = tree
    await nextTick()
    if (version !== loadVersion || !visible.value) return
    treeRef.value?.setCheckedKeys(scope.dataScope === DataScope.Custom ? scope.deptIds : [])
    ready.value = true
  } catch {
    // Request errors are reported centrally; the form stays non-submittable.
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

// 树为 check-strictly 模式以便原样回显已保存的部门，勾选或取消时手动连带子孙部门
function handleCheck(data: Dept) {
  const tree = treeRef.value
  if (!tree) return
  const checked = tree.getCheckedKeys().includes(data.id)
  collect([data], (d) => tree.setChecked(d.id, checked, false))
}

async function handleSubmit() {
  if (!role.value || loading.value || !ready.value || submitting.value) return
  const deptIds = (treeRef.value?.getCheckedKeys() ?? []) as number[]
  if (!deptIds.length) {
    ElMessage.warning('请至少选择一个部门')
    return
  }
  submitting.value = true
  try {
    await saveRoleDataScope(role.value.id, { dataScope: DataScope.Custom, deptIds })
    ElMessage.success('数据权限已保存')
    visible.value = false
    emit('saved')
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="`自定义部门 - ${role?.name ?? ''}`" width="480px" :show-close="!submitting" :close-on-click-modal="!submitting" :close-on-press-escape="!submitting" destroy-on-close>
    <el-alert
      title="该角色只能查看所选部门及本人的数据；勾选部门会连带勾选其子部门"
      type="info"
      show-icon
      :closable="false"
      class="mb-16"
    />
    <el-scrollbar v-loading="loading" max-height="50vh">
      <el-tree
        v-if="depts.length"
        ref="treeRef"
        :data="depts"
        node-key="id"
        :props="{ label: 'name' }"
        show-checkbox
        check-strictly
        default-expand-all
        :expand-on-click-node="false"
        @check="handleCheck"
      />
      <el-empty v-else-if="!loading" description="暂无部门，请先在部门管理中新增" />
    </el-scrollbar>
    <template #footer>
      <el-button :disabled="submitting" @click="visible = false">取 消</el-button>
      <el-button v-if="!loading && !ready" @click="role && open(role)">重试</el-button>
      <el-button type="primary" :loading="submitting" :disabled="loading || !ready || !depts.length" @click="handleSubmit">
        确 定
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.mb-16 {
  margin-bottom: 16px;
}
</style>
