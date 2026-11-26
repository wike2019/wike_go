<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { createDept, updateDept } from '@/api/dept'
import { getUserPage } from '@/api/user'
import type { User } from '@/types/user'
import { createEmptyDeptForm, type Dept, type DeptForm } from '@/types/dept'

const props = defineProps<{ depts: Dept[] }>()
const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const form = ref<DeptForm>(createEmptyDeptForm())
/** 编辑时自身及子部门不能作为上级部门 */
const blockedIds = ref(new Set<number>())
const leaders = ref<Pick<User, 'id' | 'username' | 'nickname'>[]>([])
const leaderLoading = ref(false)

async function searchLeaders(keyword = '') {
  leaderLoading.value = true
  try {
    const res = await getUserPage({ page: 1, count: 50, username: keyword || undefined })
    leaders.value = res.data ?? []
  } finally {
    leaderLoading.value = false
  }
}

const isEdit = computed(() => form.value.id !== undefined)
const parentOptions = computed<Dept[]>(() => [
  { id: 0, parentId: 0, name: '顶级部门', sort: 0, leaderId: 0, children: props.depts },
])

const rules: FormRules<DeptForm> = {
  name: [
    { required: true, whitespace: true, message: '请输入部门名称', trigger: 'blur' },
    { max: 32, message: '部门名称不能超过32个字符', trigger: 'blur' },
  ],
}

function collectIds(dept: Dept, ids: Set<number>) {
  ids.add(dept.id)
  dept.children?.forEach((child) => collectIds(child, ids))
}

function open(options: { parentId?: number; dept?: Dept }) {
  const { dept, parentId = 0 } = options
  blockedIds.value = new Set()
  if (dept) {
    collectIds(dept, blockedIds.value)
    form.value = { id: dept.id, parentId: dept.parentId, name: dept.name, sort: dept.sort, leaderId: dept.leaderId ?? 0 }
  } else {
    form.value = createEmptyDeptForm(parentId)
  }
  visible.value = true
  formRef.value?.clearValidate()
  searchLeaders()
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  submitting.value = true
  try {
    const { id, ...data } = form.value
    if (id !== undefined) {
      await updateDept(id, data)
    } else {
      await createDept(data)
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
  <el-dialog v-model="visible" :title="isEdit ? '编辑部门' : '新增部门'" width="480px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="上级部门" prop="parentId">
        <el-tree-select
          v-model="form.parentId"
          :data="parentOptions"
          :props="{ label: 'name', disabled: (d: Dept) => blockedIds.has(d.id) }"
          node-key="id"
          check-strictly
          default-expand-all
          :render-after-expand="false"
          class="full"
        />
      </el-form-item>
      <el-form-item label="部门名称" prop="name">
        <el-input v-model="form.name" maxlength="32" placeholder="请输入部门名称" />
      </el-form-item>
      <el-form-item label="负责人" prop="leaderId">
        <el-select
          :model-value="form.leaderId || undefined"
          filterable
          remote
          clearable
          :remote-method="searchLeaders"
          :loading="leaderLoading"
          placeholder="按用户名搜索，工作流按此查找部门负责人"
          class="full"
          @update:model-value="(v?: number) => (form.leaderId = v ?? 0)"
        >
          <el-option
            v-if="form.leaderId && !leaders.some((u) => u.id === form.leaderId)"
            :value="form.leaderId"
            :label="`用户 #${form.leaderId}`"
          />
          <el-option v-for="u in leaders" :key="u.id" :value="u.id" :label="u.nickname ? `${u.nickname}（${u.username}）` : u.username" />
        </el-select>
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

<style scoped>
.full {
  width: 100%;
}
</style>
