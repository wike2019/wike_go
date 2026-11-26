<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createCustomJob, updateCronJob, updateCustomJob } from '@/api/cronJob'
import { usePermissionStore } from '@/stores/permission'
import {
  SCRIPT_INTERPRETERS,
  WEBHOOK_METHODS,
  type CronJob,
  type CustomJobForm,
  type CustomJobType,
} from '@/types/cronJob'

const emit = defineEmits<{ saved: [] }>()

const DEFAULT_TIMEOUT: Record<CustomJobType, number> = { script: 300, webhook: 30 }

const permission = usePermissionStore()
const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
/** 为空表示新增任务 */
const job = ref<CronJob>()
const form = ref<CustomJobForm>(emptyForm('script'))

const isCustom = computed(() => !job.value || job.value.type !== 'func')
const editable = computed(() => isCustom.value && permission.isSuperAdmin)
const title = computed(() => (job.value ? '编辑任务' : '新增任务'))

const rules: FormRules<CustomJobForm> = {
  name: [
    { required: true, whitespace: true, message: '请输入任务名', trigger: 'blur' },
    { max: 50, message: '任务名不能超过50个字符', trigger: 'blur' },
  ],
  cron: [{ required: true, whitespace: true, message: '请输入cron表达式', trigger: 'blur' }],
  remark: [{ max: 200, message: '说明不能超过200个字符', trigger: 'blur' }],
  interpreter: [{ required: true, message: '请选择解释器', trigger: 'change' }],
  script: [{ required: true, whitespace: true, message: '请输入脚本内容', trigger: 'blur' }],
  method: [{ required: true, message: '请选择请求方法', trigger: 'change' }],
  url: [
    { required: true, whitespace: true, message: '请输入请求地址', trigger: 'blur' },
    { pattern: /^\s*https?:\/\/\S+\s*$/i, message: '请求地址需以 http:// 或 https:// 开头', trigger: 'blur' },
  ],
  timeout: [{ required: true, message: '请输入超时时间', trigger: 'blur' }],
}

function emptyForm(type: CustomJobType): CustomJobForm {
  return {
    type,
    name: '',
    remark: '',
    cron: '',
    enabled: false,
    interpreter: 'bash',
    script: '',
    method: 'POST',
    url: '',
    headers: '',
    body: '',
    timeout: DEFAULT_TIMEOUT[type],
  }
}

function open(row?: CronJob) {
  job.value = row
  form.value = row
    ? {
        type: row.type === 'webhook' ? 'webhook' : 'script',
        name: row.name,
        remark: row.remark,
        cron: row.cron,
        enabled: row.enabled,
        interpreter: row.interpreter || 'bash',
        script: row.script,
        method: row.method || 'POST',
        url: row.url,
        headers: row.headers,
        body: row.body,
        timeout: row.timeout || DEFAULT_TIMEOUT[row.type === 'webhook' ? 'webhook' : 'script'],
      }
    : emptyForm('script')
  visible.value = true
  formRef.value?.clearValidate()
}

function handleTypeChange(type: CustomJobType) {
  form.value.timeout = DEFAULT_TIMEOUT[type]
  formRef.value?.clearValidate()
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  submitting.value = true
  try {
    if (!job.value) {
      await createCustomJob(form.value)
      ElMessage.success('新增成功')
    } else if (editable.value) {
      await updateCustomJob(job.value.id, form.value)
      ElMessage.success('编辑成功')
    } else {
      await updateCronJob(job.value.id, { cron: form.value.cron, remark: form.value.remark })
      ElMessage.success('编辑成功')
    }
    visible.value = false
    emit('saved')
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="title" :width="isCustom ? '760px' : '560px'" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="90px">
      <el-form-item v-if="!job" label="类型">
        <el-radio-group v-model="form.type" @change="handleTypeChange(form.type)">
          <el-radio-button value="script">脚本</el-radio-button>
          <el-radio-button value="webhook">Webhook</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item label="任务名" :prop="editable ? 'name' : undefined">
        <el-input v-model="form.name" :disabled="!editable" maxlength="50" />
      </el-form-item>
      <el-form-item v-if="!isCustom" label="执行函数">
        <el-input :model-value="job?.func" disabled />
      </el-form-item>
      <el-form-item label="cron" prop="cron">
        <el-input v-model="form.cron" placeholder="如 0 0 3 * * *" />
        <div class="tip">
          6 段：秒 分 时 日 月 周（周可省略），如 <code>0 0 3 * * *</code> 表示每天 3 点；
          也支持 <code>@hourly</code>、<code>@daily</code>、<code>@every 30m</code>
        </div>
      </el-form-item>
      <el-form-item label="说明" prop="remark">
        <el-input v-model="form.remark" type="textarea" :rows="2" maxlength="200" show-word-limit />
      </el-form-item>
      <template v-if="isCustom && form.type === 'script'">
        <el-form-item label="解释器" prop="interpreter">
          <el-radio-group v-model="form.interpreter" :disabled="!editable">
            <el-radio-button v-for="name in SCRIPT_INTERPRETERS" :key="name" :value="name">{{ name }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="超时时间" prop="timeout">
          <el-input-number v-model="form.timeout" :min="1" :max="86400" :disabled="!editable" controls-position="right" />
          <span class="unit">秒，超时后结束脚本及其启动的子进程</span>
        </el-form-item>
        <el-form-item label="脚本" prop="script">
          <el-input
            v-model="form.script"
            type="textarea"
            :rows="14"
            :readonly="!editable"
            spellcheck="false"
            class="code"
            placeholder="脚本在服务端工作目录下执行，标准输出和标准错误会记录到执行日志"
          />
        </el-form-item>
      </template>
      <template v-if="isCustom && form.type === 'webhook'">
        <el-form-item label="请求地址" prop="url">
          <div class="url">
            <el-select v-model="form.method" :disabled="!editable" class="method">
              <el-option v-for="name in WEBHOOK_METHODS" :key="name" :label="name" :value="name" />
            </el-select>
            <el-input v-model="form.url" :disabled="!editable" placeholder="https://example.com/webhook" />
          </div>
        </el-form-item>
        <el-form-item label="超时时间" prop="timeout">
          <el-input-number v-model="form.timeout" :min="1" :max="86400" :disabled="!editable" controls-position="right" />
          <span class="unit">秒，状态码非 2xx 或超时视为执行失败</span>
        </el-form-item>
        <el-form-item label="请求头" prop="headers">
          <el-input
            v-model="form.headers"
            type="textarea"
            :rows="3"
            :readonly="!editable"
            spellcheck="false"
            class="code"
            placeholder="每行一个，如 Authorization: Bearer xxx"
          />
        </el-form-item>
        <el-form-item label="请求体" prop="body">
          <el-input
            v-model="form.body"
            type="textarea"
            :rows="8"
            :readonly="!editable"
            spellcheck="false"
            class="code"
            placeholder='如 {"msgtype":"text","text":{"content":"hello"}}'
          />
          <div class="tip">未设置 Content-Type 请求头时按 application/json 发送；响应状态和响应体会记录到执行日志</div>
        </el-form-item>
      </template>
      <el-form-item v-if="isCustom && !editable" label=" ">
        <div class="tip">仅超级管理员可修改任务名、执行内容和超时时间</div>
      </el-form-item>
      <el-form-item v-if="!job" label="启用">
        <el-switch v-model="form.enabled" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取 消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">确 定</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.tip {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.tip code {
  padding: 0 4px;
  background: var(--el-fill-color-light);
  border-radius: 3px;
}

.unit {
  margin-left: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.url {
  display: flex;
  gap: 8px;
  width: 100%;
}

.method {
  flex: none;
  width: 110px;
}

.code :deep(textarea) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 13px;
  line-height: 1.5;
  tab-size: 4;
}
</style>
