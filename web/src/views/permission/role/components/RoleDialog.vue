<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createRole, updateRole } from '@/api/role'
import type { Role, RoleForm } from '@/types/role'

const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const form = ref<RoleForm>({ name: '', remark: '' })

const isEdit = computed(() => form.value.id !== undefined)

const rules: FormRules<RoleForm> = {
  name: [
    { required: true, whitespace: true, message: '请输入角色名称', trigger: 'blur' },
    { max: 32, message: '角色名称不能超过32个字符', trigger: 'blur' },
  ],
}

function open(role?: Role) {
  form.value = role ? { id: role.id, name: role.name, remark: role.remark } : { name: '', remark: '' }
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
      await updateRole(id, data)
    } else {
      await createRole(data)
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
  <el-dialog v-model="visible" :title="isEdit ? '编辑角色' : '新增角色'" width="480px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="角色名称" prop="name">
        <el-input v-model="form.name" maxlength="32" placeholder="请输入角色名称" />
      </el-form-item>
      <el-form-item label="备注" prop="remark">
        <el-input v-model="form.remark" type="textarea" :rows="3" placeholder="请输入备注" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取 消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">确 定</el-button>
    </template>
  </el-dialog>
</template>
