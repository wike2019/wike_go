<script setup lang="ts">
import { computed, ref, toRaw, useTemplateRef, watch } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import * as Icons from '@element-plus/icons-vue'
import { InfoFilled, QuestionFilled } from '@element-plus/icons-vue'
import { createMenu, updateMenu } from '@/api/menu'
import { viewPaths } from '@/router/views'
import { createEmptyMenuForm, type Menu, type MenuForm } from '@/types/menu'

const props = defineProps<{ menus: Menu[] }>()
const emit = defineEmits<{ saved: [] }>()

const ROUTER_HOLDER = 'views/routerHolder.vue'

const iconNames = Object.keys(Icons)

const booleanOptions = [
  { label: '是', value: true },
  { label: '否', value: false },
]

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const form = ref<MenuForm>(createEmptyMenuForm())
const withParams = ref(false)
const manualComponent = ref(false)

const isEdit = computed(() => form.value.id !== undefined)
const title = computed(() => (isEdit.value ? '编辑菜单' : '新增菜单'))

const rules: FormRules<MenuForm> = {
  component: [{ required: true, message: '请选择或输入文件路径', trigger: 'change' }],
  'meta.title': [{ required: true, message: '请输入展示名称', trigger: 'blur' }],
  name: [
    { required: true, message: '请输入路由Name', trigger: 'blur' },
    {
      pattern: /^[a-zA-Z][\w-]*$/,
      message: '以英文字母开头，仅包含字母、数字、下划线和中划线',
      trigger: 'blur',
    },
  ],
  path: [{ required: true, message: '请输入路由Path', trigger: 'blur' }],
}

interface ParentOption {
  value: number
  label: string
  disabled?: boolean
  children?: ParentOption[]
}

// 编辑时不能把自己或自己的子孙节点选为父节点
function toParentOptions(menus: Menu[], disabled = false): ParentOption[] {
  return menus.map((m) => {
    const selfDisabled = disabled || m.id === form.value.id
    return {
      value: m.id,
      label: m.meta.title,
      disabled: selfDisabled,
      children: m.children ? toParentOptions(m.children, selfDisabled) : undefined,
    }
  })
}

const parentOptions = computed<ParentOption[]>(() => [
  { value: 0, label: '根目录', children: toParentOptions(props.menus) },
])

watch(
  () => form.value.name,
  (name) => {
    if (!withParams.value) form.value.path = name
  },
)

watch(withParams, (checked) => {
  if (!checked) form.value.path = form.value.name
})

function open(options: { parentId?: number; menu?: Menu }) {
  if (options.menu) {
    const { children: _children, ...rest } = structuredClone(toRaw(options.menu))
    form.value = rest
    withParams.value = rest.path !== rest.name
    manualComponent.value = !viewPaths.includes(rest.component)
  } else {
    form.value = createEmptyMenuForm(options.parentId ?? 0)
    withParams.value = false
    manualComponent.value = false
  }
  visible.value = true
  formRef.value?.clearValidate()
}

function useRouterHolder() {
  form.value.component = ROUTER_HOLDER
  manualComponent.value = false
}

function addButton() {
  form.value.buttons.push({ name: '', desc: '' })
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return

  const payload = structuredClone(toRaw(form.value))
  submitting.value = true
  try {
    if (payload.id !== undefined) {
      await updateMenu(payload.id, payload)
    } else {
      await createMenu(payload)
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
  <el-drawer v-model="visible" size="880px" :show-close="false" destroy-on-close>
    <template #header>
      <div class="drawer-header">
        <span class="drawer-title">{{ title }}</span>
        <div>
          <el-button @click="visible = false">取 消</el-button>
          <el-button type="primary" :loading="submitting" @click="handleSubmit">确 定</el-button>
        </div>
      </div>
    </template>

    <el-alert
      v-if="!isEdit"
      title="新增菜单，需要在角色管理内配置权限才可使用"
      type="warning"
      show-icon
      :closable="false"
      class="mb-16"
    />

    <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
      <div class="section-title">基础信息</div>
      <el-form-item label="文件路径" prop="component">
        <div class="component-field">
          <el-input
            v-if="manualComponent"
            v-model="form.component"
            placeholder="如 views/permission/menu/index.vue"
          />
          <el-select
            v-else
            v-model="form.component"
            filterable
            allow-create
            placeholder="请选择文件路径"
          >
            <el-option v-for="path in viewPaths" :key="path" :label="path" :value="path" />
          </el-select>
          <el-button @click="manualComponent = !manualComponent">
            {{ manualComponent ? '选择文件' : '手动输入' }}
          </el-button>
        </div>
        <div class="field-tip">
          <el-icon><InfoFilled /></el-icon>
          如果菜单包含子菜单，请创建 router-view 二级路由页面或者
          <el-link type="primary" underline="never" @click="useRouterHolder">点我设置</el-link>
        </div>
      </el-form-item>
      <el-row :gutter="16">
        <el-col :span="12">
          <el-form-item label="展示名称" prop="meta.title">
            <el-input v-model="form.meta.title" placeholder="请输入菜单展示名称" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item label="路由Name" prop="name">
            <el-input v-model="form.name" placeholder="唯一英文字符串" />
          </el-form-item>
        </el-col>
      </el-row>

      <el-divider />
      <div class="section-title">路由配置</div>
      <el-row :gutter="16">
        <el-col :span="12">
          <el-form-item label="父节点ID">
            <el-tree-select
              v-model="form.parentId"
              :data="parentOptions"
              :disabled="!isEdit"
              check-strictly
              default-expand-all
              :render-after-expand="false"
              class="full-width"
            />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item prop="path">
            <template #label>
              <span>路由Path</span>
              <el-checkbox v-model="withParams" class="label-checkbox">添加参数</el-checkbox>
            </template>
            <el-input
              v-model="form.path"
              :disabled="!withParams"
              placeholder="建议只在后方拼接参数"
            />
          </el-form-item>
        </el-col>
      </el-row>

      <el-divider />
      <div class="section-title">显示设置</div>
      <el-row :gutter="16">
        <el-col :span="8">
          <el-form-item label="图标">
            <el-select v-model="form.meta.icon" filterable clearable placeholder="请选择">
              <template #prefix>
                <el-icon v-if="form.meta.icon"><component :is="form.meta.icon" /></el-icon>
              </template>
              <el-option v-for="name in iconNames" :key="name" :label="name" :value="name">
                <span class="icon-option">
                  <el-icon><component :is="name" /></el-icon>
                  {{ name }}
                </span>
              </el-option>
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item label="排序标记">
            <el-input-number
              v-model="form.sort"
              :min="0"
              controls-position="right"
              placeholder="请输入排序数字"
              class="full-width"
            />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item label="是否隐藏">
            <el-select v-model="form.hidden">
              <el-option v-for="o in booleanOptions" :key="o.label" v-bind="o" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>

      <el-divider />
      <div class="section-header">
        <span class="section-title">
          可控按钮配置
          <el-tooltip content="在页面中使用按钮名称控制按钮的权限显隐" placement="top">
            <el-icon class="label-help"><QuestionFilled /></el-icon>
          </el-tooltip>
        </span>
        <el-button type="primary" size="small" @click="addButton">新增可控按钮</el-button>
      </div>
      <el-table :data="form.buttons" border>
        <el-table-column label="按钮名称" width="240" align="center">
          <template #default="{ row }">
            <el-input v-model="row.name" />
          </template>
        </el-table-column>
        <el-table-column label="备注" align="center">
          <template #default="{ row }">
            <el-input v-model="row.desc" />
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90" align="center">
          <template #default="{ $index }">
            <el-button type="danger" link @click="form.buttons.splice($index, 1)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-form>
  </el-drawer>
</template>

<style scoped>
.drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.drawer-title {
  font-size: 18px;
  font-weight: 500;
  color: var(--el-text-color-primary);
}

.section-title {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-bottom: 12px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.section-header .section-title {
  margin-bottom: 0;
}

.component-field {
  display: flex;
  gap: 12px;
  width: 100%;
}

.component-field > :first-child {
  flex: 1;
}

.field-tip {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.field-tip .el-icon {
  color: var(--el-color-primary);
}

.label-checkbox {
  height: auto;
  margin-left: 8px;
  vertical-align: middle;
}

.label-help {
  margin-left: 4px;
  vertical-align: middle;
  color: var(--el-text-color-secondary);
  cursor: help;
}

.icon-option {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.full-width {
  width: 100%;
}

.mb-16 {
  margin-bottom: 16px;
}

.el-divider {
  margin: 8px 0 16px;
}
</style>
