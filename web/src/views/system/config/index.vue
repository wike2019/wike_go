<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getPasswordPolicy, savePasswordPolicy } from '@/api/setting'
import { useButtonAuth } from '@/composables/useButtonAuth'
import {
  describePasswordPolicy,
  PASSWORD_MAX_LENGTH,
  PASSWORD_MIN_LENGTH_LIMIT,
  type PasswordPolicy,
} from '@/types/setting'
import AIConfigForm from './components/AIConfigForm.vue'
import MailConfigForm from './components/MailConfigForm.vue'

const can = useButtonAuth()
const activeTab = ref('password')
const loading = ref(false)
const saving = ref(false)
const policy = ref<PasswordPolicy>()

async function loadPolicy() {
  loading.value = true
  try {
    policy.value = await getPasswordPolicy()
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  if (!policy.value) return
  saving.value = true
  try {
    await savePasswordPolicy(policy.value)
    ElMessage.success('保存成功')
  } finally {
    saving.value = false
  }
}

onMounted(loadPolicy)
</script>

<template>
  <el-card v-loading="loading" shadow="never" class="config-page">
    <el-tabs v-model="activeTab">
      <el-tab-pane label="密码复杂度" name="password">
        <el-form v-if="policy" :model="policy" :disabled="!can('edit')" label-width="120px" class="config-form">
          <el-form-item label="最小长度">
            <el-input-number v-model="policy.minLength" :min="PASSWORD_MIN_LENGTH_LIMIT" :max="PASSWORD_MAX_LENGTH" :step="1" step-strictly />
          </el-form-item>
          <el-form-item label="需大写字母">
            <el-switch v-model="policy.requireUpper" />
          </el-form-item>
          <el-form-item label="需小写字母">
            <el-switch v-model="policy.requireLower" />
          </el-form-item>
          <el-form-item label="需数字">
            <el-switch v-model="policy.requireDigit" />
          </el-form-item>
          <el-form-item label="需特殊字符">
            <el-switch v-model="policy.requireSpecial" />
          </el-form-item>
          <el-form-item>
            <el-text type="info">{{ describePasswordPolicy(policy) }}，新增用户和重置密码时生效</el-text>
          </el-form-item>
          <el-form-item v-if="can('edit')">
            <el-button type="primary" :loading="saving" @click="handleSave">保 存</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="邮件配置" name="mail" lazy>
        <MailConfigForm />
      </el-tab-pane>
      <el-tab-pane label="AI配置" name="ai" lazy>
        <AIConfigForm />
      </el-tab-pane>
    </el-tabs>
  </el-card>
</template>

<style scoped>
.config-page {
  border: none;
}

.config-form {
  max-width: 560px;
  padding-top: 8px;
}
</style>
