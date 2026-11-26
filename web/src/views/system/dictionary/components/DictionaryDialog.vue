<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createDictionary, updateDictionary } from '@/api/dictionary'
import { createEmptyDictionaryForm, type Dictionary, type DictionaryForm } from '@/types/dictionary'

const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const form = ref<DictionaryForm>(createEmptyDictionaryForm())

const isEdit = computed(() => form.value.id !== undefined)

const rules: FormRules<DictionaryForm> = {
  name: [
    { required: true, whitespace: true, message: '请输入字典名称', trigger: 'blur' },
    { max: 32, message: '字典名称不能超过32个字符', trigger: 'blur' },
  ],
  type: [
    { required: true, message: '请输入字典类型', trigger: 'blur' },
    {
      pattern: /^[a-zA-Z][a-zA-Z0-9_]{0,63}$/,
      message: '需以英文字母开头，仅包含字母、数字和下划线，且不超过64个字符',
      trigger: 'blur',
    },
  ],
  remark: [{ max: 255, message: '备注不能超过255个字符', trigger: 'blur' }],
}

function open(dict?: Dictionary) {
  form.value = dict ? { ...dict } : createEmptyDictionaryForm()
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
      await updateDictionary(id, data)
    } else {
      await createDictionary(data)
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
  <el-dialog v-model="visible" :title="isEdit ? '编辑字典' : '新增字典'" width="480px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="字典名称" prop="name">
        <el-input v-model="form.name" maxlength="32" placeholder="如：性别" />
      </el-form-item>
      <el-form-item label="字典类型" prop="type">
        <el-input v-model.trim="form.type" maxlength="64" placeholder="如：gender，业务代码按它获取字典" />
        <div v-if="isEdit" class="tip">修改字典类型后，引用旧类型的业务代码需同步修改</div>
      </el-form-item>
      <el-form-item label="启用状态" prop="enabled">
        <el-switch v-model="form.enabled" />
      </el-form-item>
      <el-form-item label="排序" prop="sort">
        <el-input-number v-model="form.sort" :min="0" controls-position="right" />
      </el-form-item>
      <el-form-item label="备注" prop="remark">
        <el-input v-model="form.remark" type="textarea" :rows="3" maxlength="255" show-word-limit />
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
  font-size: 12px;
  line-height: 1.5;
  margin-top: 4px;
  color: var(--el-color-warning);
}
</style>
