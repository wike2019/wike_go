<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Delete, Plus, Search } from '@element-plus/icons-vue'
import { getKbMetadataOptions, searchKbTest } from '@/api/knowledge'
import { KB_CHUNK_TYPE, type KbFilters, type KbHit, type KbMetadataOptions, type KbSearchResult, type KnowledgeBase } from '@/types/knowledge'

const props = defineProps<{ kb: KnowledgeBase }>()
const emit = defineEmits<{ openDoc: [docId: number] }>()

const query = ref('')
const tags = ref<string[]>([])
const category = ref('')
const appliesTo = ref('')
const dateRange = ref<[string, string] | null>(null)
const custom = ref<{ key: string; value: string }[]>([])
const options = ref<KbMetadataOptions>()
const loading = ref(false)
const result = ref<KbSearchResult>()
const showDropped = ref(false)

watch(
  () => props.kb.id,
  (id) => {
    result.value = undefined
    tags.value = []
    category.value = ''
    appliesTo.value = ''
    dateRange.value = null
    custom.value = []
    getKbMetadataOptions(id)
      .then((o) => (options.value = o))
      .catch(() => undefined)
  },
  { immediate: true },
)

function filters(): KbFilters {
  const f: KbFilters = {}
  if (tags.value.length) f.tags = tags.value
  if (category.value) f.category = category.value
  if (appliesTo.value) f.appliesTo = appliesTo.value
  if (dateRange.value) [f.dateFrom, f.dateTo] = dateRange.value
  const kv = custom.value.filter((r) => r.key.trim() && r.value.trim())
  if (kv.length) f.custom = Object.fromEntries(kv.map((r) => [r.key.trim(), r.value.trim()]))
  return f
}

async function handleSearch() {
  if (!query.value.trim()) {
    ElMessage.warning('请输入问题')
    return
  }
  loading.value = true
  try {
    result.value = await searchKbTest(props.kb.id, query.value.trim(), filters())
  } finally {
    loading.value = false
  }
}

function fmt(v?: number, digits = 3) {
  return v === undefined || v === null ? '—' : v.toFixed(digits)
}

function scoreType(hit: KbHit) {
  if (hit.score >= 0.6) return 'success'
  if (hit.score >= 0.35) return 'warning'
  return 'info'
}
</script>

<template>
  <div class="search-test">
    <el-form class="search-form" @submit.prevent="handleSearch">
      <el-input v-model="query" type="textarea" :rows="2" maxlength="2000" placeholder="输入一个用户可能会问的问题，查看会检索到哪些资料" @keydown.enter.exact.prevent="handleSearch" />
      <div class="filter-row">
        <el-select v-model="tags" multiple filterable allow-create collapse-tags collapse-tags-tooltip placeholder="标签（任一）" style="width: 220px">
          <el-option v-for="t in options?.tags ?? []" :key="t" :value="t" :label="t" />
        </el-select>
        <el-select v-model="category" filterable allow-create clearable placeholder="分类" style="width: 150px">
          <el-option v-for="c in options?.categories ?? []" :key="c" :value="c" :label="c" />
        </el-select>
        <el-select v-model="appliesTo" filterable allow-create clearable placeholder="适用版本" style="width: 150px">
          <el-option v-for="v in options?.appliesTo ?? []" :key="v" :value="v" :label="v" />
        </el-select>
        <el-date-picker
          v-model="dateRange"
          type="daterange"
          value-format="YYYY-MM-DD"
          start-placeholder="生效日期起"
          end-placeholder="止"
          style="width: 260px"
        />
        <el-button :icon="Plus" @click="custom.push({ key: '', value: '' })">自定义字段</el-button>
        <el-button type="primary" :icon="Search" :loading="loading" native-type="submit">检索</el-button>
      </div>
      <div v-for="(row, i) in custom" :key="i" class="filter-row">
        <el-select v-model="row.key" filterable allow-create placeholder="字段名" style="width: 180px">
          <el-option v-for="k in options?.customKeys ?? []" :key="k" :value="k" :label="k" />
        </el-select>
        <el-input v-model="row.value" placeholder="等于" style="width: 220px" />
        <el-button link type="danger" :icon="Delete" @click="custom.splice(i, 1)" />
      </div>
    </el-form>

    <div v-loading="loading" class="results">
      <template v-if="result">
        <div class="summary">
          命中 <b>{{ result.hits.length }}</b> 条 · 耗时 {{ result.costMs }}ms ·
          <el-tag size="small" :type="result.reranked ? 'success' : 'info'" disable-transitions>
            {{ result.reranked ? '已重排序' : '未重排序' }}
          </el-tag>
          <el-button v-if="result.dropped?.length" link type="primary" @click="showDropped = !showDropped">
            {{ showDropped ? '隐藏' : '查看' }}被过滤的 {{ result.dropped.length }} 条
          </el-button>
        </div>
        <el-alert v-for="d in result.degraded" :key="d" type="warning" :title="d" :closable="false" show-icon class="degraded" />
        <el-empty v-if="!result.hits.length" description="没有达到分数阈值的资料；问答时严格模式会直接回复未找到" :image-size="80" />
        <div v-for="(hit, i) in result.hits" :key="hit.chunkId" class="hit">
          <div class="hit-head">
            <span class="rank">{{ i + 1 }}</span>
            <el-tag :type="scoreType(hit)" disable-transitions>{{ fmt(hit.score) }}</el-tag>
            <el-link type="primary" underline="never" @click="emit('openDoc', hit.docId)">{{ hit.docTitle || hit.docName }}</el-link>
            <span class="path">{{ hit.titlePath }}</span>
            <el-tag size="small" type="info" disable-transitions>{{ KB_CHUNK_TYPE[hit.chunkType] }}</el-tag>
            <span class="meta">v{{ hit.version }} · 第 {{ hit.lineStart }}-{{ hit.lineEnd }} 行</span>
          </div>
          <div class="scores">
            向量 {{ fmt(hit.vectorScore) }}<template v-if="hit.vectorRank">（第{{ hit.vectorRank }}）</template> · 全文
            {{ fmt(hit.textScore, 2) }}<template v-if="hit.textRank">（第{{ hit.textRank }}）</template> · RRF {{ fmt(hit.rrfScore, 4) }} ·
            重排序 {{ fmt(hit.rerankScore) }}
            <template v-if="hit.appliesTo"> · 适用 {{ hit.appliesTo }}</template>
            <template v-if="hit.effectiveDate"> · 生效 {{ hit.effectiveDate }}</template>
            <template v-if="hit.tags?.length"> · {{ hit.tags.join('、') }}</template>
          </div>
          <div class="hit-body">
            <el-image v-if="hit.imageUrl" :src="hit.imageUrl" :preview-src-list="[hit.imageUrl]" fit="contain" class="hit-img" preview-teleported />
            <div class="content">{{ hit.content }}</div>
          </div>
        </div>
        <template v-if="showDropped && result.dropped?.length">
          <el-divider content-position="left">被过滤的候选</el-divider>
          <div v-for="hit in result.dropped" :key="`d-${hit.chunkId}`" class="hit dropped">
            <div class="hit-head">
              <el-tag type="info" disable-transitions>{{ fmt(hit.score) }}</el-tag>
              <span class="doc">{{ hit.docTitle || hit.docName }}</span>
              <span class="path">{{ hit.titlePath }}</span>
              <span class="reason">{{ hit.dropReason }}</span>
            </div>
            <div class="scores">
              向量 {{ fmt(hit.vectorScore) }} · 全文 {{ fmt(hit.textScore, 2) }} · RRF {{ fmt(hit.rrfScore, 4) }} · 重排序 {{ fmt(hit.rerankScore) }}
            </div>
            <div class="content clamp">{{ hit.content }}</div>
          </div>
        </template>
      </template>
      <el-empty v-else description="输入问题后点击检索" :image-size="80" />
    </div>
  </div>
</template>

<style scoped>
.search-test {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.filter-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
  margin-top: 8px;
}

.summary {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  margin-bottom: 8px;
}

.degraded {
  margin-bottom: 8px;
}

.hit {
  padding: 10px 12px;
  margin-bottom: 10px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
}

.hit.dropped {
  opacity: 0.75;
}

.hit-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.rank {
  font-weight: 600;
  color: var(--el-text-color-secondary);
}

.path {
  color: var(--el-text-color-regular);
  font-size: 13px;
}

.doc {
  font-weight: 500;
}

.meta,
.scores {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.scores {
  margin: 4px 0 6px;
}

.reason {
  color: var(--el-color-danger);
  font-size: 12px;
}

.hit-body {
  display: flex;
  gap: 10px;
}

.hit-img {
  width: 96px;
  height: 96px;
  flex-shrink: 0;
  background: var(--el-fill-color-light);
  border-radius: 4px;
}

.content {
  flex: 1;
  font-size: 13px;
  line-height: 1.7;
  white-space: pre-wrap;
  word-break: break-word;
}

.content.clamp {
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
</style>
