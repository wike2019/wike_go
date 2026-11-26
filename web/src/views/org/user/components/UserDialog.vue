<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormItemRule, type FormRules } from 'element-plus'
import { getPasswordPolicy } from '@/api/setting'
import { usePermissionStore } from '@/stores/permission'
import { createUser, updateUser } from '@/api/user'
import type { Dept } from '@/types/dept'
import type { Role } from '@/types/role'
import { checkPassword, describePasswordPolicy, type PasswordPolicy } from '@/types/setting'
import { createEmptyUserForm, type User, type UserForm } from '@/types/user'

defineProps<{ roles: Role[]; depts: Dept[] }>()
const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const permission = usePermissionStore()
const form = ref<UserForm>(createEmptyUserForm())
const policy = ref<PasswordPolicy>()

const isEdit = computed(() => form.value.id !== undefined)

const validatePassword: FormItemRule['validator'] = (_rule, value, callback) => {
  const msg = policy.value ? checkPassword(policy.value, value ?? '') : ''
  callback(msg ? new Error(msg) : undefined)
}

const rules: FormRules<UserForm> = {
  username: [
    { required: true, message: '请输入用户名', trigger: 'blur' },
    { pattern: /^[a-zA-Z0-9_]{3,32}$/, message: '用户名需为3-32位字母、数字或下划线', trigger: 'blur' },
  ],
  password: [
    { required: true, message: '请输入密码', trigger: 'blur' },
    { validator: validatePassword, trigger: 'blur' },
  ],
  nickname: [{ max: 32, message: '昵称不能超过32个字符', trigger: 'blur' }],
  phone: [{ pattern: /^1\d{10}$/, message: '手机号格式错误', trigger: 'blur' }],
  email: [{ type: 'email', message: '邮箱格式错误', trigger: 'blur' }],
}

function open(user?: User) {
  form.value = user
    ? { ...user, roleIds: [...user.roleIds], deptIds: [...user.deptIds] }
    : createEmptyUserForm()
  visible.value = true
  formRef.value?.clearValidate()
  if (!user) getPasswordPolicy().then((p) => (policy.value = p))
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  submitting.value = true
  try {
    const { id, ...data } = form.value
    if (id !== undefined) {
      await updateUser(id, data)
    } else {
      await createUser(data)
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
  <el-dialog v-model="visible" :title="isEdit ? '编辑用户' : '新增用户'" width="560px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="用户名" prop="username">
        <el-input v-model="form.username" maxlength="32" placeholder="请输入用户名" />
      </el-form-item>
      <el-form-item v-if="!isEdit" label="密码" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          maxlength="32"
          :placeholder="policy ? describePasswordPolicy(policy) : '请输入密码'"
        />
      </el-form-item>
      <el-form-item label="昵称" prop="nickname">
        <el-input v-model="form.nickname" maxlength="32" placeholder="请输入昵称" />
      </el-form-item>
      <el-form-item label="手机号" prop="phone">
        <el-input v-model="form.phone" maxlength="11" placeholder="请输入手机号" />
      </el-form-item>
      <el-form-item label="邮箱" prop="email">
        <el-input v-model="form.email" placeholder="请输入邮箱" />
      </el-form-item>
      <el-form-item label="头像" prop="avatar">
        <el-input v-model="form.avatar" placeholder="请输入头像图片地址" />
      </el-form-item>
      <el-form-item label="用户角色" prop="roleIds">
        <el-select v-model="form.roleIds" :disabled="!permission.isSuperAdmin" multiple placeholder="请选择角色" class="full">
          <el-option v-for="role in roles" :key="role.id" :label="role.name" :value="role.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="所属部门" prop="deptIds">
        <el-tree-select
          v-model="form.deptIds"
          :disabled="!permission.isSuperAdmin"
          :data="depts"
          :props="{ label: 'name' }"
          node-key="id"
          multiple
          check-strictly
          default-expand-all
          :render-after-expand="false"
          placeholder="请选择部门"
          class="full"
        />
      </el-form-item>
      <el-form-item label="启用" prop="enabled">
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
.full {
  width: 100%;
}
</style>
