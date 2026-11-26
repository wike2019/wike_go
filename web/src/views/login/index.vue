<script setup lang="ts">
import { onBeforeUnmount, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Grid, Key, Lock, User } from '@element-plus/icons-vue'
import { useUserStore } from '@/stores/user'
import type { LoginForm, LoginVerify } from '@/types/auth'
import { demoAccount } from '@/utils/demo'

const RESEND_SECONDS = 60

const route = useRoute()
const router = useRouter()
const userStore = useUserStore()

const formRef = ref<FormInstance>()
const loading = ref(false)
// demo 构建下预填并展示演示账号，其他构建为 null，表单保持为空
const demo = demoAccount()
const form = reactive<LoginForm>({ username: demo?.username ?? '', password: demo?.password ?? '' })
const rules: FormRules<LoginForm> = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
}

const verify = ref<LoginVerify | null>(null)
const code = ref('')
const resendIn = ref(0)
let resendTimer: ReturnType<typeof setInterval> | undefined

function enterApp() {
  const redirect = route.query.redirect
  router.replace(typeof redirect === 'string' && redirect.startsWith('/') ? redirect : '/')
}

async function submitPassword() {
  const result = await userStore.login(form)
  if (!result) return enterApp()
  verify.value = result
  code.value = ''
  startResendCountdown()
}

async function handleLogin() {
  if (loading.value) return
  if (!(await formRef.value?.validate().catch(() => false))) return
  loading.value = true
  try {
    await submitPassword()
  } finally {
    loading.value = false
  }
}

async function handleVerify() {
  if (loading.value || !verify.value) return
  if (!/^\d{6}$/.test(code.value)) {
    ElMessage.warning('请输入6位数字验证码')
    return
  }
  loading.value = true
  try {
    await userStore.verifyLogin({ ticket: verify.value.ticket, code: code.value })
    enterApp()
  } finally {
    loading.value = false
  }
}

async function handleResend() {
  if (loading.value || resendIn.value > 0) return
  loading.value = true
  try {
    await submitPassword()
  } finally {
    loading.value = false
  }
}

function backToPassword() {
  verify.value = null
  code.value = ''
  stopResendCountdown()
}

function startResendCountdown() {
  stopResendCountdown()
  resendIn.value = RESEND_SECONDS
  resendTimer = setInterval(() => {
    if (--resendIn.value <= 0) stopResendCountdown()
  }, 1000)
}

function stopResendCountdown() {
  clearInterval(resendTimer)
  resendTimer = undefined
  resendIn.value = 0
}

onBeforeUnmount(stopResendCountdown)
</script>

<template>
  <div class="login-page">
    <div class="login-card">
      <div class="login-title">
        <el-icon :size="30"><Grid /></el-icon>
        <span>Wike Admin</span>
      </div>
      <template v-if="verify">
        <p class="login-subtitle">
          检测到新的登录地点，验证码已发送至 <b>{{ verify.email }}</b>，{{ Math.round(verify.expiresIn / 60) }} 分钟内有效
        </p>
        <el-form size="large" @submit.prevent>
          <el-form-item>
            <el-input
              v-model="code"
              placeholder="6位邮箱验证码"
              :prefix-icon="Key"
              maxlength="6"
              inputmode="numeric"
              autocomplete="one-time-code"
              @keyup.enter="handleVerify"
            >
              <template #append>
                <el-button :disabled="resendIn > 0 || loading" @click="handleResend">
                  {{ resendIn > 0 ? `${resendIn}s 后重发` : '重新发送' }}
                </el-button>
              </template>
            </el-input>
          </el-form-item>
          <el-button type="primary" class="login-btn" :loading="loading" @click="handleVerify">验 证</el-button>
          <el-button link class="login-back" @click="backToPassword">返回重新登录</el-button>
        </el-form>
      </template>
      <p v-if="!verify" class="login-subtitle">欢迎回来，请登录您的账号</p>
      <el-form v-if="!verify" ref="formRef" :model="form" :rules="rules" size="large" @keyup.enter="handleLogin">
        <el-form-item prop="username">
          <el-input v-model="form.username" placeholder="用户名" :prefix-icon="User" autocomplete="username" />
        </el-form-item>
        <el-form-item prop="password">
          <el-input
            v-model="form.password"
            type="password"
            placeholder="密码"
            :prefix-icon="Lock"
            show-password
            autocomplete="current-password"
          />
        </el-form-item>
        <el-button type="primary" class="login-btn" :loading="loading" @click="handleLogin">登 录</el-button>
      </el-form>
      <div v-if="demo && !verify" class="demo-tip">
        <div class="demo-tip-title">演示账号（只读，不允许修改数据）</div>
        <div>用户名：<b>{{ demo.username }}</b></div>
        <div>密　码：<b>{{ demo.password }}</b></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.login-page {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  background: linear-gradient(135deg, #e8f0fe 0%, #f5f7fa 50%, #eaf4ff 100%);
}

.login-card {
  width: 380px;
  padding: 40px 36px 32px;
  background: #fff;
  border-radius: 12px;
  box-shadow: 0 12px 40px rgba(64, 158, 255, 0.12);
}

.login-title {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  font-size: 26px;
  font-weight: 600;
  color: var(--el-color-primary);
}

.login-subtitle {
  margin: 12px 0 28px;
  text-align: center;
  color: var(--el-text-color-secondary);
}

.login-btn {
  width: 100%;
  margin-top: 8px;
}

.login-back {
  display: block;
  margin: 12px auto 0;
}

.demo-tip {
  margin-top: 20px;
  padding: 10px 14px;
  font-size: 13px;
  line-height: 1.8;
  color: var(--el-text-color-regular);
  background: var(--el-color-primary-light-9);
  border-radius: 8px;
}

.demo-tip-title {
  font-weight: 600;
  color: var(--el-color-primary);
}
</style>
