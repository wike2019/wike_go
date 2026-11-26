<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createAlertRule, updateAlertRule } from '@/api/monitor'
import {
  ALERT_OPERATORS,
  ALERT_SEVERITIES,
  METRIC_GROUPS,
  formatMetricValue,
  type AlertRule,
  type AlertRuleForm,
  type MetricDef,
  type MonitorOverview,
} from '@/types/monitor'

const props = defineProps<{
  metrics: MetricDef[]
  overview?: MonitorOverview
}>()
const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
/** 为空表示新增规则 */
const rule = ref<AlertRule>()
const form = ref<AlertRuleForm>(emptyForm())

const title = computed(() => (rule.value ? '编辑告警规则' : '新增告警规则'))
const metric = computed(() => props.metrics.find((m) => m.key === form.value.metric))
const groupedMetrics = computed(() =>
  METRIC_GROUPS.map((g) => ({ ...g, options: props.metrics.filter((m) => m.group === g.value) })).filter(
    (g) => g.options.length > 0,
  ),
)
/** 当前采集到的序列，如各磁盘挂载点，供选择 */
const seriesOptions = computed(() => (props.overview?.metrics[form.value.metric] ?? []).map((v) => v.series))
const thresholdHint = computed(() => {
  const unit = metric.value?.unit
  if (!unit || unit === 'count') return ''
  return `即 ${formatMetricValue(form.value.threshold, unit)}`
})

const rules: FormRules<AlertRuleForm> = {
  name: [
    { required: true, whitespace: true, message: '请输入规则名称', trigger: 'blur' },
    { max: 64, message: '规则名称不能超过64个字符', trigger: 'blur' },
  ],
  metric: [{ required: true, message: '请选择指标', trigger: 'change' }],
  operator: [{ required: true, message: '请选择比较方式', trigger: 'change' }],
  threshold: [{ required: true, message: '请输入阈值', trigger: 'blur' }],
}

function emptyForm(): AlertRuleForm {
  return {
    name: '',
    metric: '',
    series: '',
    operator: '>',
    threshold: 0,
    forSeconds: 300,
    severity: 'warning',
    repeatMinutes: 60,
    receivers: '',
    enabled: true,
  }
}

function open(row?: AlertRule) {
  rule.value = row
  form.value = row
    ? {
        name: row.name,
        metric: row.metric,
        series: row.series,
        operator: row.operator,
        threshold: row.threshold,
        forSeconds: row.forSeconds,
        severity: row.severity,
        repeatMinutes: row.repeatMinutes,
        receivers: row.receivers,
        enabled: row.enabled,
      }
    : emptyForm()
  visible.value = true
  formRef.value?.clearValidate()
}

function handleMetricChange() {
  form.value.series = ''
  if (!form.value.name && metric.value) form.value.name = `${metric.value.name}异常`
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  submitting.value = true
  try {
    if (rule.value) {
      await updateAlertRule(rule.value.id, form.value)
      ElMessage.success('编辑成功')
    } else {
      await createAlertRule(form.value)
      ElMessage.success('新增成功')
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
  <el-dialog v-model="visible" :title="title" width="620px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
      <el-form-item label="规则名称" prop="name">
        <el-input v-model="form.name" maxlength="64" />
      </el-form-item>
      <el-form-item label="指标" prop="metric">
        <el-select v-model="form.metric" filterable placeholder="请选择指标" @change="handleMetricChange">
          <el-option-group v-for="g in groupedMetrics" :key="g.value" :label="g.label">
            <el-option v-for="m in g.options" :key="m.key" :label="m.name" :value="m.key">
              <span>{{ m.name }}</span>
              <span class="option-key">{{ m.key }}</span>
            </el-option>
          </el-option-group>
        </el-select>
      </el-form-item>
      <el-form-item v-if="metric?.seriesTag" label="序列">
        <el-select
          v-model="form.series"
          filterable
          allow-create
          clearable
          :placeholder="`全部（每个 ${metric.seriesTag} 分别判断）`"
        >
          <el-option v-for="s in seriesOptions" :key="s" :label="s" :value="s" />
        </el-select>
      </el-form-item>
      <el-form-item label="告警条件" required>
        <div class="condition">
          <el-select v-model="form.operator" class="operator">
            <el-option v-for="op in ALERT_OPERATORS" :key="op" :label="op" :value="op" />
          </el-select>
          <el-form-item prop="threshold" class="inline-item">
            <el-input-number v-model="form.threshold" :precision="2" controls-position="right" />
          </el-form-item>
          <span class="unit">{{ thresholdHint }}</span>
        </div>
      </el-form-item>
      <el-form-item label="持续时长">
        <el-input-number v-model="form.forSeconds" :min="0" :max="86400" :step="60" controls-position="right" />
        <span class="unit">秒，持续满足条件这么久才触发告警，0 表示立即触发</span>
      </el-form-item>
      <el-form-item label="级别">
        <el-radio-group v-model="form.severity">
          <el-radio-button v-for="s in ALERT_SEVERITIES" :key="s.value" :value="s.value">{{ s.label }}</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item label="重复通知">
        <el-input-number v-model="form.repeatMinutes" :min="0" :max="10080" :step="30" controls-position="right" />
        <span class="unit">分钟，告警持续期间按此间隔重复提醒，0 表示只通知一次</span>
      </el-form-item>
      <el-form-item label="收件邮箱">
        <el-input
          v-model="form.receivers"
          type="textarea"
          :rows="2"
          placeholder="多个邮箱用逗号分隔；留空则发给填写了邮箱的超级管理员"
        />
        <div class="tip">使用「系统配置」中的发件邮箱发送，触发和恢复时各发一封</div>
      </el-form-item>
      <el-form-item label="启用">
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
.option-key {
  float: right;
  margin-left: 16px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.condition {
  display: flex;
  gap: 8px;
  align-items: center;
}

.operator {
  width: 80px;
}

.inline-item {
  margin-bottom: 0;
}

.unit {
  margin-left: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.tip {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}
</style>
