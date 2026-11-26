<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getStartInfo, getUserOptions, startInstance } from '@/api/workflow'
import type { StartInfo, UserOption } from '@/types/workflow'
import FlowViewer from './FlowViewer.vue'
import FormRenderer from './FormRenderer.vue'

const emit = defineEmits<{ started: [id: number, title: string] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const loading = ref(false)
const submitting = ref(false)
const info = ref<StartInfo>()
const data = ref<Record<string, unknown>>({})
const assignees = ref<Record<string, number[]>>({})
const deptId = ref<number>()
const users = ref<UserOption[]>([])
const showFlow = ref(false)
let initial = ''

const snapshot = () => JSON.stringify([data.value, assignees.value])
const dirty = computed(() => visible.value && !!info.value && snapshot() !== initial)

async function open(id: number) {
  visible.value = true
  loading.value = true
  info.value = undefined
  showFlow.value = false
  try {
    const res = await getStartInfo(id)
    info.value = res
    data.value = {}
    assignees.value = Object.fromEntries(res.select.map((s) => [s.nodeId, []]))
    deptId.value = res.depts[0]?.id
    initial = snapshot()
    if (res.select.length && !users.value.length) users.value = await getUserOptions().catch(() => [])
  } catch {
    visible.value = false
  } finally {
    loading.value = false
  }
}

async function submit() {
  if (!info.value) return
  if (!(await formRef.value?.validate())) return
  for (const s of info.value.select) {
    if (!assignees.value[s.nodeId]?.length) {
      ElMessage.warning(`请为「${s.name}」选择审批人`)
      return
    }
  }
  submitting.value = true
  try {
    const res = await startInstance({ definitionId: info.value.id, form: data.value, assignees: assignees.value, deptId: deptId.value })
    ElMessage.success('申请已提交')
    initial = snapshot()
    visible.value = false
    emit('started', res.id, res.title)
  } finally {
    submitting.value = false
  }
}

function beforeClose(done: () => void) {
  if (!dirty.value) return done()
  ElMessageBox.confirm('填写的内容还没有提交，确定关闭吗？', '提示', { type: 'warning', confirmButtonText: '关闭', cancelButtonText: '继续填写' })
    .then(done)
    .catch(() => {})
}

const userLabel = (u: UserOption) => (u.nickname ? `${u.nickname}（${u.username}）` : u.username)

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" width="720px" :before-close="beforeClose" destroy-on-close top="6vh" class="wf-start-dialog">
    <template #header>
      <div class="head">
        <span class="icon" :style="{ background: info?.color || '#409eff' }">
          <el-icon v-if="info?.icon"><component :is="info.icon" /></el-icon>
        </span>
        <div>
          <div class="name">{{ info?.name ?? '发起申请' }}</div>
          <div v-if="info" class="sub">{{ info.category }} · v{{ info.version }}<template v-if="info.description"> · {{ info.description }}</template></div>
        </div>
      </div>
    </template>
    <div v-loading="loading" class="body">
      <template v-if="info">
        <FormRenderer ref="formRef" v-model="data" :schema="info.form" />
        <el-form v-if="info.select.length || info.depts.length > 1" label-position="top">
          <el-form-item v-if="info.depts.length > 1" label="发起部门">
            <el-select v-model="deptId" class="full">
              <el-option v-for="d in info.depts" :key="d.id" :value="d.id" :label="d.name" />
            </el-select>
          </el-form-item>
          <el-form-item v-for="s in info.select" :key="s.nodeId" :label="`${s.name}（选择审批人）`" required>
            <el-select v-model="assignees[s.nodeId]" multiple filterable placeholder="选择审批人" class="full">
              <el-option v-for="u in users" :key="u.id" :value="u.id" :label="userLabel(u)" />
            </el-select>
          </el-form-item>
        </el-form>
        <div class="flow-toggle">
          <el-button link type="primary" @click="showFlow = !showFlow">{{ showFlow ? '收起流程图' : '查看审批流程' }}</el-button>
        </div>
        <div v-if="showFlow" class="flow">
          <FlowViewer :graph="info.graph" />
        </div>
      </template>
    </div>
    <template #footer>
      <el-button @click="beforeClose(() => (visible = false))">取 消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="!info" @click="submit">提交申请</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 12px;
}

.icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 8px;
  color: #fff;
  font-size: 18px;
}

.name {
  font-size: 16px;
  font-weight: 600;
}

.sub {
  margin-top: 2px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.body {
  min-height: 160px;
  max-height: 68vh;
  padding-right: 4px;
  overflow-y: auto;
}

.full {
  width: 100%;
}

.flow-toggle {
  margin-top: 4px;
}

.flow {
  height: 320px;
  margin-top: 8px;
}
</style>
