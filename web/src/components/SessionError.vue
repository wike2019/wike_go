<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useUserStore } from '@/stores/user'

const route = useRoute()
const router = useRouter()
const retrying = ref(false)
async function retry() {
  if (retrying.value) return
  retrying.value = true
  try {
    const target = route.query.redirect
    await router.replace(typeof target === 'string' && target.startsWith('/') && !target.startsWith('/session-error') ? target : '/')
  } finally { retrying.value = false }
}
function logout() {
  useUserStore().clear()
  router.replace('/login')
}
</script>

<template>
  <el-result icon="error" title="加载失败" sub-title="无法加载账号权限或菜单，请重试">
    <template #extra>
      <el-button type="primary" :loading="retrying" @click="retry">重试</el-button>
      <el-button @click="logout">返回登录</el-button>
    </template>
  </el-result>
</template>
