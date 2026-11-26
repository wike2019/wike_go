<script setup lang="ts">
import { ref, useTemplateRef } from 'vue'
import { ElMessage, type FormItemRule, type FormRules } from 'element-plus'
import { getPasswordPolicy } from '@/api/setting'
import { resetUserPassword } from '@/api/user'
import { checkPassword, describePasswordPolicy, type PasswordPolicy } from '@/types/setting'
import type { User } from '@/types/user'

interface PasswordForm {
  password: string
  confirm: string
}

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const user = ref<User>()
const form = ref<PasswordForm>({ password: '', confirm: '' })
const policy = ref<PasswordPolicy>()

const validatePassword: FormItemRule['validator'] = (_rule, value, callback) => {
  const msg = policy.value ? checkPassword(policy.value, value ?? '') : ''
  callback(msg ? new Error(msg) : undefined)
}

const validateConfirm: FormItemRule['validator'] = (_rule, value, callback) => {
  callback(value === form.value.password ? undefined : new Error('两次输入的密码不一致'))
}

const rules: FormRules<PasswordForm> = {
  password: [
    { required: true, message: '请输入新密码', trigger: 'blur' },
    { validator: validatePassword, trigger: 'blur' },
  ],
  confirm: [
    { required: true, message: '请再次输入新密码', trigger: 'blur' },
    { validator: validateConfirm, trigger: 'blur' },
  ],
}

function open(target: User) {
  user.value = target
  form.value = { password: '', confirm: '' }
  visible.value = true
  formRef.value?.clearValidate()
  getPasswordPolicy().then((p) => (policy.value = p))
}

async function handleSubmit() {
  if (!user.value) return
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  submitting.value = true
  try {
    await resetUserPassword(user.value.id, form.value.password)
    ElMessage.success('密码已重置')
    visible.value = false
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="`重置密码 - ${user?.username ?? ''}`" width="440px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="新密码" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          maxlength="32"
          :placeholder="policy ? describePasswordPolicy(policy) : '请输入新密码'"
        />
      </el-form-item>
      <el-form-item label="确认密码" prop="confirm">
        <el-input v-model="form.confirm" type="password" show-password maxlength="32" placeholder="请再次输入新密码" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取 消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">确 定</el-button>
    </template>
  </el-dialog>
</template>
