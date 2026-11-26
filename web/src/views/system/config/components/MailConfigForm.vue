<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox, type FormRules } from 'element-plus'
import { getMailConfig, saveMailConfig, sendTestMail } from '@/api/setting'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { MAIL_ENCRYPTIONS, type MailConfig } from '@/types/setting'

const EMAIL_PATTERN = /^[^\s@<>",;]+@[^\s@<>",;]+\.[^\s@<>",;]+$/

const can = useButtonAuth()
const formRef = useTemplateRef('formRef')
const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const form = ref<MailConfig>()

const rules: FormRules<MailConfig> = {
  host: [{ required: true, whitespace: true, message: '请输入SMTP服务器', trigger: 'blur' }],
  port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
  from: [
    { required: true, whitespace: true, message: '请输入发件邮箱', trigger: 'blur' },
    { pattern: EMAIL_PATTERN, message: '发件邮箱格式错误', trigger: 'blur' },
  ],
}

async function loadConfig() {
  loading.value = true
  try {
    form.value = await getMailConfig()
  } finally {
    loading.value = false
  }
}

/** 端口仍是某种加密方式的默认端口时，切换加密方式同步切换端口 */
function handleEncryptionChange(value: string | number | boolean | undefined) {
  if (!form.value) return
  const port = form.value.port
  if (MAIL_ENCRYPTIONS.some((e) => e.port === port)) {
    form.value.port = MAIL_ENCRYPTIONS.find((e) => e.value === value)!.port
  }
}

async function validate() {
  return (await formRef.value?.validate().catch(() => false)) ?? false
}

async function handleSave() {
  if (!form.value || !(await validate())) return
  saving.value = true
  try {
    await saveMailConfig(form.value)
    ElMessage.success('保存成功')
    await loadConfig()
  } finally {
    saving.value = false
  }
}

async function handleTest() {
  if (!form.value || !(await validate())) return
  const to = await ElMessageBox.prompt('测试邮件将使用当前表单中的配置发送（无需先保存）', '发送测试邮件', {
    inputValue: form.value.from,
    inputPlaceholder: '收件邮箱',
    inputPattern: EMAIL_PATTERN,
    inputErrorMessage: '收件邮箱格式错误',
    confirmButtonText: '发送',
    cancelButtonText: '取消',
  })
    .then(({ value }) => value.trim())
    .catch(() => '')
  if (!to) return

  testing.value = true
  try {
    await sendTestMail(form.value, to)
    ElMessage.success('测试邮件已发送，请查收')
  } finally {
    testing.value = false
  }
}

onMounted(loadConfig)
</script>

<template>
  <div v-loading="loading">
    <el-form
      v-if="form"
      ref="formRef"
      :model="form"
      :rules="rules"
      :disabled="!can('edit')"
      label-width="120px"
      class="config-form"
    >
      <el-form-item label="SMTP服务器" prop="host">
        <el-input v-model="form.host" maxlength="128" placeholder="如 smtp.qq.com" />
      </el-form-item>
      <el-form-item label="加密方式" prop="encryption">
        <el-radio-group v-model="form.encryption" @change="handleEncryptionChange">
          <el-radio-button v-for="e in MAIL_ENCRYPTIONS" :key="e.value" :value="e.value">{{ e.label }}</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item label="端口" prop="port">
        <el-input-number v-model="form.port" :min="1" :max="65535" :step="1" step-strictly controls-position="right" />
      </el-form-item>
      <el-form-item label="发件邮箱" prop="from">
        <el-input v-model="form.from" maxlength="254" placeholder="如 noreply@example.com" />
      </el-form-item>
      <el-form-item label="发件人名称" prop="fromName">
        <el-input v-model="form.fromName" maxlength="64" placeholder="收件人看到的名称，可不填" />
      </el-form-item>
      <el-form-item label="账号" prop="username">
        <el-input v-model="form.username" maxlength="128" placeholder="留空则使用发件邮箱登录" />
      </el-form-item>
      <el-form-item label="密码/授权码" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          maxlength="256"
          autocomplete="new-password"
          :placeholder="form.hasPassword ? '已设置；连接信息不变时可留空' : 'QQ、163 等邮箱请填写授权码'"
        />
      </el-form-item>
      <el-form-item>
        <el-text type="info">
          {{ form.encryption === 'none' ? '不加密时密码会明文传输，仅建议内网使用。' : '' }}保存后系统发送邮件时使用此配置
        </el-text>
      </el-form-item>
      <el-form-item v-if="can('edit')">
        <el-button type="primary" :loading="saving" @click="handleSave">保 存</el-button>
        <el-button :loading="testing" @click="handleTest">发送测试邮件</el-button>
      </el-form-item>
    </el-form>
  </div>
</template>

<style scoped>
.config-form {
  max-width: 560px;
  padding-top: 8px;
}
</style>
