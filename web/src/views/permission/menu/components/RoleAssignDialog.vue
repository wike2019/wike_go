<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getMenuRoles, saveMenuRoles } from '@/api/menu'
import { getRoles } from '@/api/role'
import type { Menu } from '@/types/menu'
import type { Role } from '@/types/role'

const emit = defineEmits<{ saved: [] }>()

const visible = ref(false)
const loading = ref(false)
const submitting = ref(false)
const ready = ref(false)
let loadVersion = 0
watch(visible, value => { if (!value) loadVersion++ })
const menu = ref<Menu>()
const roles = ref<Role[]>([])
const roleIds = ref<number[]>([])

async function open(target: Menu) {
  if (submitting.value) return
  const version = ++loadVersion
  ready.value = false
  roles.value = []
  roleIds.value = []
  menu.value = target
  visible.value = true
  loading.value = true
  try {
    const [allRoles, assigned] = await Promise.all([getRoles(), getMenuRoles(target.id)])
    if (version !== loadVersion || !visible.value) return
    roles.value = allRoles
    roleIds.value = assigned
    ready.value = true
  } catch {
    // Request errors are reported centrally; the form stays non-submittable.
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

async function handleSubmit() {
  if (!menu.value || loading.value || !ready.value || submitting.value) return
  submitting.value = true
  try {
    await saveMenuRoles(menu.value.id, roleIds.value)
    ElMessage.success('分配成功')
    visible.value = false
    emit('saved')
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="`分配角色 - ${menu?.meta.title ?? ''}`" width="520px" :show-close="!submitting" :close-on-click-modal="!submitting" :close-on-press-escape="!submitting" destroy-on-close>
    <el-alert
      title="新增的角色会同时获得父级菜单；取消的角色会同时失去子菜单及其按钮权限。按钮权限请在角色管理中设置。"
      type="info"
      show-icon
      :closable="false"
      class="mb-16"
    />
    <div v-loading="loading" class="role-list">
      <el-checkbox-group v-if="roles.length" v-model="roleIds">
        <el-checkbox v-for="role in roles" :key="role.id" :value="role.id">{{ role.name }}</el-checkbox>
      </el-checkbox-group>
      <el-empty v-else-if="!loading" description="暂无角色，请先在角色管理中新增" :image-size="80" />
    </div>
    <template #footer>
      <el-button :disabled="submitting" @click="visible = false">取 消</el-button>
      <el-button v-if="!loading && !ready" @click="menu && open(menu)">重试</el-button>
      <el-button type="primary" :loading="submitting" :disabled="loading || !ready || !roles.length" @click="handleSubmit">
        确 定
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.mb-16 {
  margin-bottom: 16px;
}

.role-list {
  min-height: 60px;
}
</style>
