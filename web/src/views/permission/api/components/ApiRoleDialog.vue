<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getRoles } from '@/api/role'
import { getApiRoles, saveApiRoles } from '@/api/sysApi'
import type { Api } from '@/types/api'
import type { Role } from '@/types/role'

const visible = ref(false)
const loading = ref(false)
const submitting = ref(false)
const ready = ref(false)
let loadVersion = 0
watch(visible, value => { if (!value) loadVersion++ })
const api = ref<Api>()
const roles = ref<Role[]>([])
const roleIds = ref<number[]>([])

async function open(target: Api) {
  if (submitting.value) return
  const version = ++loadVersion
  ready.value = false
  roles.value = []
  roleIds.value = []
  api.value = target
  visible.value = true
  loading.value = true
  try {
    const [allRoles, assigned] = await Promise.all([getRoles(), getApiRoles(target.id)])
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
  if (!api.value || loading.value || !ready.value || submitting.value) return
  submitting.value = true
  try {
    await saveApiRoles(api.value.id, roleIds.value)
    ElMessage.success('分配成功')
    visible.value = false
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" title="分配角色" width="520px" :show-close="!submitting" :close-on-click-modal="!submitting" :close-on-press-escape="!submitting" destroy-on-close>
    <el-descriptions v-if="api" :column="1" border size="small" class="mb-16">
      <el-descriptions-item label="API">{{ api.method }} {{ api.path }}</el-descriptions-item>
      <el-descriptions-item label="简介">{{ api.description || '-' }}</el-descriptions-item>
    </el-descriptions>
    <div v-loading="loading" class="role-list">
      <el-checkbox-group v-if="roles.length" v-model="roleIds">
        <el-checkbox v-for="role in roles" :key="role.id" :value="role.id">{{ role.name }}</el-checkbox>
      </el-checkbox-group>
      <el-empty v-else-if="!loading" description="暂无角色，请先在角色管理中新增" :image-size="80" />
    </div>
    <template #footer>
      <el-button :disabled="submitting" @click="visible = false">取 消</el-button>
      <el-button v-if="!loading && !ready" @click="api && open(api)">重试</el-button>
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
