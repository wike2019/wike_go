<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createDictionaryDetail, updateDictionaryDetail } from '@/api/dictionary'
import {
  createEmptyDetailForm,
  type DictionaryDetail,
  type DictionaryDetailForm,
} from '@/types/dictionary'

const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const form = ref<DictionaryDetailForm>(createEmptyDetailForm(0))

const isEdit = computed(() => form.value.id !== undefined)

const rules: FormRules<DictionaryDetailForm> = {
  label: [
    { required: true, whitespace: true, message: '请输入展示值', trigger: 'blur' },
    { max: 64, message: '展示值不能超过64个字符', trigger: 'blur' },
  ],
  value: [
    { required: true, whitespace: true, message: '请输入字典值', trigger: 'blur' },
    { max: 64, message: '字典值不能超过64个字符', trigger: 'blur' },
  ],
  extend1: [{ max: 255, message: '扩展值不能超过255个字符', trigger: 'blur' }],
  extend2: [{ max: 255, message: '扩展值不能超过255个字符', trigger: 'blur' }],
}

function open(options: { dictionaryId: number; detail?: DictionaryDetail }) {
  const { dictionaryId, detail } = options
  form.value = detail ? { ...detail } : createEmptyDetailForm(dictionaryId)
  visible.value = true
  formRef.value?.clearValidate()
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  submitting.value = true
  try {
    const { id, ...data } = form.value
    if (id !== undefined) {
      await updateDictionaryDetail(id, data)
    } else {
      await createDictionaryDetail(data)
    }
    ElMessage.success(isEdit.value ? '编辑成功' : '新增成功')
    visible.value = false
    emit('saved')
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="isEdit ? '编辑字典项' : '新增字典项'" width="520px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="展示值" prop="label">
        <el-input v-model="form.label" maxlength="64" placeholder="如：男" />
      </el-form-item>
      <el-form-item label="字典值" prop="value">
        <el-input v-model="form.value" maxlength="64" placeholder="如：1，同一字典内不可重复" />
      </el-form-item>
      <el-form-item label="扩展值1" prop="extend1">
        <el-input v-model="form.extend1" maxlength="255" placeholder="选填，如标签颜色、英文名等" />
      </el-form-item>
      <el-form-item label="扩展值2" prop="extend2">
        <el-input v-model="form.extend2" maxlength="255" placeholder="选填" />
      </el-form-item>
      <el-form-item label="启用状态" prop="enabled">
        <el-switch v-model="form.enabled" />
      </el-form-item>
      <el-form-item label="排序" prop="sort">
        <el-input-number v-model="form.sort" :min="0" controls-position="right" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取 消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">确 定</el-button>
    </template>
  </el-dialog>
</template>
