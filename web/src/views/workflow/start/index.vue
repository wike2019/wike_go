<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import { Search } from '@element-plus/icons-vue'
import { getCatalog } from '@/api/workflow'
import type { CatalogItem } from '@/types/workflow'
import InstanceDrawer from '../components/InstanceDrawer.vue'
import StartDialog from '../components/StartDialog.vue'

const startRef = useTemplateRef('startRef')
const drawerRef = useTemplateRef('drawerRef')
const list = ref<CatalogItem[]>([])
const loading = ref(false)
const keyword = ref('')

const groups = computed(() => {
  const k = keyword.value.trim()
  const map = new Map<string, CatalogItem[]>()
  for (const item of list.value) {
    if (k && !item.name.includes(k) && !item.description.includes(k)) continue
    const c = item.category || '其他'
    map.set(c, [...(map.get(c) ?? []), item])
  }
  return [...map.entries()]
})

async function load() {
  loading.value = true
  try {
    list.value = await getCatalog()
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <el-card v-loading="loading" shadow="never" class="page">
    <div class="top">
      <div>
        <div class="title">发起申请</div>
        <div class="sub">选择要发起的流程，填写表单后提交，可在「我的申请」中查看进度</div>
      </div>
      <el-input v-model="keyword" :prefix-icon="Search" placeholder="搜索流程" clearable style="width: 240px" />
    </div>
    <section v-for="[cat, items] in groups" :key="cat" class="group">
      <div class="group-title">{{ cat }}<span>{{ items.length }}</span></div>
      <div class="grid">
        <div v-for="item in items" :key="item.id" class="card" tabindex="0" @click="startRef?.open(item.id)" @keydown.enter="startRef?.open(item.id)">
          <span class="icon" :style="{ background: item.color || '#409eff' }"><el-icon><component :is="item.icon || 'Document'" /></el-icon></span>
          <div class="info">
            <div class="name">{{ item.name }}</div>
            <div class="desc">{{ item.description || '暂无说明' }}</div>
          </div>
        </div>
      </div>
    </section>
    <el-empty v-if="!loading && !groups.length" :description="keyword ? '没有匹配的流程' : '暂无可发起的流程，请联系管理员在「流程设计」中发布'" />
    <StartDialog ref="startRef" @started="(id: number) => drawerRef?.open(id)" />
    <InstanceDrawer ref="drawerRef" />
  </el-card>
</template>

<style scoped>
.page {
  border: none;
  min-height: 400px;
}

.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.title {
  font-size: 16px;
  font-weight: 600;
}

.sub {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.group {
  margin-bottom: 20px;
}

.group-title {
  margin-bottom: 10px;
  font-size: 14px;
  font-weight: 600;
}

.group-title span {
  margin-left: 6px;
  font-weight: normal;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: 12px;
}

.card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 8px;
  cursor: pointer;
  outline: none;
  transition: border-color 0.15s, box-shadow 0.15s, transform 0.15s;
}

.card:hover,
.card:focus-visible {
  border-color: var(--el-color-primary-light-5);
  box-shadow: var(--el-box-shadow-lighter);
  transform: translateY(-1px);
}

.icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  color: #fff;
  font-size: 20px;
  flex-shrink: 0;
}

.info {
  min-width: 0;
}

.name {
  font-weight: 600;
}

.desc {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
