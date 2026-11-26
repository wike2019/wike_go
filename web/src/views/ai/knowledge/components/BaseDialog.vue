<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createKnowledgeBase, updateKnowledgeBase } from '@/api/knowledge'
import { defaultKbSettings, type KnowledgeBase, type KnowledgeBaseForm, type KbSettings } from '@/types/knowledge'

const emit = defineEmits<{ saved: [kb: KnowledgeBase] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const editId = ref<number>()
const form = ref<KnowledgeBaseForm & { settings: KbSettings }>({ name: '', description: '', visibility: 'private', settings: defaultKbSettings() })
const advanced = ref<string[]>([])

const isEdit = computed(() => editId.value !== undefined)

const rules: FormRules = {
  name: [
    { required: true, whitespace: true, message: '请输入知识库名称', trigger: 'blur' },
    { max: 64, message: '知识库名称不能超过64个字符', trigger: 'blur' },
  ],
  description: [{ max: 500, message: '描述不能超过500个字符', trigger: 'blur' }],
}

function open(kb?: KnowledgeBase) {
  editId.value = kb?.id
  form.value = kb
    ? { name: kb.name, description: kb.description, visibility: kb.visibility, settings: { ...defaultKbSettings(), ...kb.settings } }
    : { name: '', description: '', visibility: 'private', settings: defaultKbSettings() }
  advanced.value = []
  visible.value = true
  formRef.value?.clearValidate()
}

function resetSettings() {
  form.value.settings = defaultKbSettings()
}

async function handleSubmit() {
  if (!(await formRef.value?.validate().catch(() => false))) return
  const s = form.value.settings
  if (s.chunkOverlap >= s.chunkMaxChars / 2) {
    advanced.value = ['chunk']
    ElMessage.warning('重叠长度需小于切片长度的一半')
    return
  }
  submitting.value = true
  try {
    const kb = editId.value ? await updateKnowledgeBase(editId.value, form.value) : await createKnowledgeBase(form.value)
    ElMessage.success(isEdit.value ? '保存成功' : '创建成功')
    visible.value = false
    emit('saved', kb)
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="isEdit ? '编辑知识库' : '新建知识库'" width="640px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="130px">
      <el-form-item label="名称" prop="name">
        <el-input v-model="form.name" maxlength="64" show-word-limit />
      </el-form-item>
      <el-form-item label="描述" prop="description">
        <el-input v-model="form.description" type="textarea" :rows="2" maxlength="500" show-word-limit />
      </el-form-item>
      <el-form-item label="可见范围">
        <el-radio-group v-model="form.visibility">
          <el-radio value="private">仅自己</el-radio>
          <el-radio value="public">所有用户可问答</el-radio>
        </el-radio-group>
        <div class="tip">管理（上传、修改、删除）始终仅限创建人和超级管理员</div>
      </el-form-item>

      <el-collapse v-model="advanced" class="advanced">
        <el-collapse-item title="切片参数（修改后对新上传的文档生效）" name="chunk">
          <el-form-item label="切片长度">
            <el-input-number v-model="form.settings.chunkMaxChars" :min="200" :max="4000" :step="100" />
            <span class="unit">字符</span>
          </el-form-item>
          <el-form-item label="重叠长度">
            <el-input-number v-model="form.settings.chunkOverlap" :min="0" :max="1999" :step="50" />
            <span class="unit">字符，同一章节内相邻切片重复的部分</span>
          </el-form-item>
          <el-form-item label="按标题切分">
            <el-select v-model="form.settings.splitLevel" style="width: 200px">
              <el-option v-for="n in 6" :key="n" :value="n" :label="`${n} 级及以上标题`" />
            </el-select>
          </el-form-item>
          <el-form-item label="图片识别">
            <el-switch v-model="form.settings.imageEnabled" />
            <span class="unit">用视觉模型把文档中的图片转成文字参与检索</span>
          </el-form-item>
        </el-collapse-item>
        <el-collapse-item title="检索参数" name="search">
          <el-form-item label="向量召回数量">
            <el-input-number v-model="form.settings.vectorTopK" :min="1" :max="200" />
            <span class="unit">权重</span>
            <el-input-number v-model="form.settings.vectorWeight" :min="0" :max="10" :step="0.1" :precision="1" />
          </el-form-item>
          <el-form-item label="全文召回数量">
            <el-input-number v-model="form.settings.textTopK" :min="0" :max="200" />
            <span class="unit">权重</span>
            <el-input-number v-model="form.settings.textWeight" :min="0" :max="10" :step="0.1" :precision="1" />
          </el-form-item>
          <el-form-item label="全文最少命中">
            <el-input-number v-model="form.settings.textMinMatch" :min="0" :max="100" :step="10" />
            <span class="unit">% 的查询词</span>
          </el-form-item>
          <el-form-item label="向量最低相似度">
            <el-input-number v-model="form.settings.vectorMinScore" :min="0" :max="1" :step="0.05" :precision="2" />
          </el-form-item>
          <el-form-item label="使用重排序">
            <el-switch v-model="form.settings.rerankEnabled" />
            <span class="unit">需在系统配置中配置重排序模型</span>
          </el-form-item>
          <el-form-item label="重排序最低分">
            <el-input-number v-model="form.settings.rerankMinScore" :min="0" :max="1" :step="0.05" :precision="2" />
            <span class="unit">qwen3-rerank 约 0.35，gte-rerank-v2 约 0.1</span>
          </el-form-item>
          <el-form-item label="相对最高分比例">
            <el-input-number v-model="form.settings.relativeRatio" :min="0" :max="1" :step="0.05" :precision="2" />
            <span class="unit">低于最高分乘此比例的丢弃，0 不启用</span>
          </el-form-item>
          <el-form-item label="无重排序时最低分">
            <el-input-number v-model="form.settings.fallbackMinScore" :min="0" :max="1" :step="0.05" :precision="2" />
            <span class="unit">按向量相似度过滤</span>
          </el-form-item>
          <el-form-item label="交给模型的切片">
            <el-input-number v-model="form.settings.topN" :min="1" :max="20" />
            <span class="unit">条，总长度不超过</span>
            <el-input-number v-model="form.settings.maxContextChars" :min="500" :max="50000" :step="500" />
          </el-form-item>
          <el-form-item label="严格模式">
            <el-switch v-model="form.settings.strictMode" />
            <span class="unit">没有命中资料时直接回复未找到，不调用模型</span>
          </el-form-item>
          <el-form-item>
            <el-button link type="primary" @click="resetSettings">恢复默认参数</el-button>
          </el-form-item>
        </el-collapse-item>
      </el-collapse>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">保存</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.tip {
  width: 100%;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.6;
}

.unit {
  margin: 0 8px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.advanced {
  border-top: none;
}
</style>
