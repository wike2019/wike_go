<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormItemRule, type FormRules } from 'element-plus'
import { getAIConfig, saveAIConfig, testAIConfig } from '@/api/setting'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { AI_MAX_DIMENSIONS, type AIConfig, type AITestTarget } from '@/types/setting'

const URL_PATTERN = /^https?:\/\/[^\s/?#]+[^\s?#]*$/

const can = useButtonAuth()
const formRef = useTemplateRef('formRef')
const loading = ref(false)
const saving = ref(false)
const testing = ref<AITestTarget>()
const form = ref<AIConfig>()

/** 某个模型填写了任一项时视为启用，此时接口地址和模型名称必填 */
function enabled(target: AITestTarget) {
  const c = form.value?.[target]
  return !!c && !!(c.baseUrl.trim() || c.model.trim() || c.apiKey.trim())
}

function requiredWhenEnabled(target: AITestTarget, message: string): FormItemRule {
  return {
    trigger: 'blur',
    validator: (_rule, value: string, callback) => {
      if (enabled(target) && !value?.trim()) callback(new Error(message))
      else callback()
    },
  }
}

const urlRule: FormItemRule = { pattern: URL_PATTERN, message: '需为 http:// 或 https:// 开头的地址', trigger: 'blur' }

const rules: FormRules = {
  'chat.baseUrl': [requiredWhenEnabled('chat', '请输入接口地址'), urlRule],
  'chat.model': [requiredWhenEnabled('chat', '请输入模型名称')],
  'embedding.baseUrl': [requiredWhenEnabled('embedding', '请输入接口地址'), urlRule],
  'embedding.model': [requiredWhenEnabled('embedding', '请输入模型名称')],
  'vision.baseUrl': [requiredWhenEnabled('vision', '请输入接口地址'), urlRule],
  'vision.model': [requiredWhenEnabled('vision', '请输入模型名称')],
  'rerank.baseUrl': [requiredWhenEnabled('rerank', '请输入接口地址'), urlRule],
  'rerank.model': [requiredWhenEnabled('rerank', '请输入模型名称')],
}

/** 知识库用到的两个可选模型，表单结构相同 */
const optionalModels = [
  {
    target: 'vision',
    title: '视觉模型（知识库图片识别）',
    urlTip: '兼容 OpenAI 的地址，如 https://dashscope.aliyuncs.com/compatible-mode/v1',
    modelTip: '支持图片输入的模型，如 qwen-vl-max、gpt-4o',
    tip: '把知识库文档中的图片转成文字后参与检索；不配置时图片只保留链接',
  },
  {
    target: 'rerank',
    title: '重排序模型（知识库检索）',
    urlTip: '百炼填 https://dashscope.aliyuncs.com/compatible-mode/v1 即可；其他服务填 /rerank 接口的地址或其上级地址',
    modelTip: '如 qwen3-rerank、gte-rerank-v2、bge-reranker-v2-m3',
    tip: '不配置时按向量相似度过滤，准确性较低；不同模型的分数范围不同，需在知识库中调整阈值',
  },
] as const

async function loadConfig() {
  loading.value = true
  try {
    form.value = await getAIConfig()
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  if (!form.value || !(await formRef.value?.validate().catch(() => false))) return
  saving.value = true
  try {
    await saveAIConfig(form.value)
    ElMessage.success('保存成功')
    await loadConfig()
  } finally {
    saving.value = false
  }
}

async function handleTest(target: AITestTarget) {
  if (!form.value) return
  if (!form.value[target].baseUrl.trim()) {
    ElMessage.warning('请先填写接口地址和模型名称')
    return
  }
  const valid = await formRef.value?.validateField([`${target}.baseUrl`, `${target}.model`]).catch(() => false)
  if (!valid) return
  testing.value = target
  try {
    const { msg } = await testAIConfig(target, form.value[target])
    ElMessage.success({ message: msg, duration: 5000 })
  } finally {
    testing.value = undefined
  }
}

onMounted(loadConfig)
</script>

<template>
  <div v-loading="loading">
    <el-form v-if="form" ref="formRef" :model="form" :rules="rules" :disabled="!can('edit')" label-width="120px" class="config-form">
      <el-divider content-position="left">查询模型</el-divider>
      <el-form-item label="接口地址" prop="chat.baseUrl">
        <el-input v-model="form.chat.baseUrl" maxlength="256" placeholder="兼容 OpenAI 的地址，如 https://api.openai.com/v1" />
      </el-form-item>
      <el-form-item label="API Key" prop="chat.apiKey">
        <el-input
          v-model="form.chat.apiKey"
          type="password"
          show-password
          maxlength="512"
          autocomplete="new-password"
          :placeholder="form.chat.hasApiKey ? '已设置；接口地址不变时可留空' : '本地部署的模型（如 Ollama）可不填'"
        />
      </el-form-item>
      <el-form-item label="模型名称" prop="chat.model">
        <el-input v-model="form.chat.model" maxlength="128" placeholder="如 gpt-4o、qwen-plus、deepseek-chat" />
      </el-form-item>
      <el-form-item v-if="can('edit')">
        <el-button :loading="testing === 'chat'" :disabled="!!testing" @click="handleTest('chat')">测试连接</el-button>
      </el-form-item>

      <el-divider content-position="left">嵌入模型</el-divider>
      <el-form-item label="接口地址" prop="embedding.baseUrl">
        <el-input v-model="form.embedding.baseUrl" maxlength="256" placeholder="兼容 OpenAI 的地址，如 https://api.openai.com/v1" />
      </el-form-item>
      <el-form-item label="API Key" prop="embedding.apiKey">
        <el-input
          v-model="form.embedding.apiKey"
          type="password"
          show-password
          maxlength="512"
          autocomplete="new-password"
          :placeholder="form.embedding.hasApiKey ? '已设置；接口地址不变时可留空' : '本地部署的模型（如 Ollama）可不填'"
        />
      </el-form-item>
      <el-form-item label="模型名称" prop="embedding.model">
        <el-input v-model="form.embedding.model" maxlength="128" placeholder="如 text-embedding-3-small、text-embedding-v3" />
      </el-form-item>
      <el-form-item label="向量维度" prop="embedding.dimensions">
        <el-input-number
          v-model="form.embedding.dimensions"
          :min="0"
          :max="AI_MAX_DIMENSIONS"
          :step="1"
          step-strictly
          controls-position="right"
        />
        <el-text type="info" class="field-tip">0 表示使用模型默认维度，模型不支持指定维度时请填 0</el-text>
      </el-form-item>
      <el-form-item v-if="can('edit')">
        <el-button :loading="testing === 'embedding'" :disabled="!!testing" @click="handleTest('embedding')">测试连接</el-button>
      </el-form-item>

      <template v-for="item in optionalModels" :key="item.target">
        <el-divider content-position="left">{{ item.title }}</el-divider>
        <el-form-item label="接口地址" :prop="`${item.target}.baseUrl`">
          <el-input v-model="form[item.target].baseUrl" maxlength="256" :placeholder="item.urlTip" />
        </el-form-item>
        <el-form-item label="API Key" :prop="`${item.target}.apiKey`">
          <el-input
            v-model="form[item.target].apiKey"
            type="password"
            show-password
            maxlength="512"
            autocomplete="new-password"
            :placeholder="form[item.target].hasApiKey ? '已设置；接口地址不变时可留空' : '百炼可与嵌入模型使用同一个 API Key'"
          />
        </el-form-item>
        <el-form-item label="模型名称" :prop="`${item.target}.model`">
          <el-input v-model="form[item.target].model" maxlength="128" :placeholder="item.modelTip" />
        </el-form-item>
        <el-form-item>
          <el-text type="info">{{ item.tip }}</el-text>
        </el-form-item>
        <el-form-item v-if="can('edit')">
          <el-button :loading="testing === item.target" :disabled="!!testing" @click="handleTest(item.target)">测试连接</el-button>
        </el-form-item>
      </template>

      <el-form-item>
        <el-text type="info">模型各项留空表示不启用；测试连接使用当前表单中的配置，无需先保存</el-text>
      </el-form-item>
      <el-form-item v-if="can('edit')">
        <el-button type="primary" :loading="saving" @click="handleSave">保 存</el-button>
      </el-form-item>
    </el-form>
  </div>
</template>

<style scoped>
.config-form {
  max-width: 560px;
  padding-top: 8px;
}

.field-tip {
  margin-left: 12px;
}
</style>
