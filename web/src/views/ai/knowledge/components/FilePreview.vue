<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { Edit, Refresh } from '@element-plus/icons-vue'
import { KB_CHUNK_TYPE, KB_IMAGE_STATUS, type KbChunk, type KbFileView, type KbImageView } from '@/types/knowledge'
import { lineInRange, renderKbMarkdown } from '@/utils/kbMarkdown'

const props = defineProps<{
  chunks: KbChunk[]
  file?: KbFileView
  loading?: boolean
  /** 可修改图片描述（仅上传预览中） */
  editableImages?: boolean
}>()

const emit = defineEmits<{ editImage: [image: KbImageView]; redescribeImage: [image: KbImageView] }>()

const tab = ref<'chunks' | 'images'>('chunks')
const selected = ref<number>()
const bodyRef = useTemplateRef<HTMLElement>('bodyRef')

const html = computed(() => (props.file ? renderKbMarkdown(props.file.body, props.file.images) : ''))

/** 同一张图片可能被引用多次，列表中只显示一次 */
const images = computed(() => {
  const seen = new Set<string>()
  return (props.file?.images ?? []).filter((img) => {
    const key = img.imageId ? `id:${img.imageId}` : `dest:${img.dest}:${img.line}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
})

const imageCount = computed(() => images.value.filter((i) => i.imageId).length)

watch(
  () => props.chunks,
  () => {
    selected.value = undefined
  },
)

async function selectChunk(chunk: KbChunk) {
  selected.value = chunk.seq
  await nextTick()
  const root = bodyRef.value
  if (!root) return
  let first: Element | undefined
  root.querySelectorAll('[data-line]').forEach((el) => {
    const hit = lineInRange(el.getAttribute('data-line'), chunk.lineStart, chunk.lineEnd)
    el.classList.toggle('kb-hl', hit)
    if (hit && !first) first = el
  })
  first?.scrollIntoView({ block: 'center', behavior: 'smooth' })
}

function imageLabel(img: KbImageView) {
  return img.alt || img.dest.split('/').pop() || '图片'
}
</script>

<template>
  <div v-loading="loading" class="file-preview">
    <div class="pane left">
      <el-tabs v-model="tab" class="pane-tabs">
        <el-tab-pane :label="`切片（${chunks.length}）`" name="chunks" />
        <el-tab-pane :label="`图片（${imageCount}）`" name="images" />
      </el-tabs>
      <el-scrollbar class="pane-scroll">
        <template v-if="tab === 'chunks'">
          <el-empty v-if="!chunks.length" description="没有切片" :image-size="60" />
          <div
            v-for="c in chunks"
            :key="c.seq"
            class="chunk"
            :class="{ active: selected === c.seq, disabled: c.enabled === false }"
            @click="selectChunk(c)"
          >
            <div class="chunk-head">
              <span class="seq">#{{ c.seq + 1 }}</span>
              <el-tag size="small" :type="c.chunkType === 'text' ? 'info' : c.chunkType === 'image' ? 'warning' : 'success'" disable-transitions>
                {{ KB_CHUNK_TYPE[c.chunkType] }}
              </el-tag>
              <span class="path" :title="c.titlePath">{{ c.titlePath || (c.chunkType === 'summary' ? '' : '（无标题）') }}</span>
              <span class="meta">{{ c.charCount }} 字<template v-if="c.lineStart > 0"> · 第 {{ c.lineStart }}-{{ c.lineEnd }} 行</template></span>
            </div>
            <el-alert v-if="c.oversize" type="warning" :closable="false" show-icon title="单个段落或代码块超过切片长度，未再拆分" class="oversize" />
            <div class="chunk-body">
              <img v-if="c.imageUrl" :src="c.imageUrl" class="chunk-img" alt="" loading="lazy" />
              <div class="chunk-text">{{ c.content }}</div>
            </div>
          </div>
        </template>
        <template v-else>
          <el-empty v-if="!images.length" description="文档中没有图片" :image-size="60" />
          <div v-for="img in images" :key="`${img.imageId}-${img.dest}-${img.line}`" class="image-item">
            <div class="image-thumb">
              <el-image v-if="img.url" :src="img.url" :preview-src-list="[img.url]" fit="contain" preview-teleported />
              <div v-else class="image-missing">无图片</div>
            </div>
            <div class="image-info">
              <div class="image-head">
                <span class="image-name" :title="img.dest">{{ imageLabel(img) }}</span>
                <span class="meta">第 {{ img.line }} 行</span>
                <el-tag v-if="img.status" size="small" :type="KB_IMAGE_STATUS[img.status].type" disable-transitions>
                  {{ KB_IMAGE_STATUS[img.status].label }}
                </el-tag>
                <el-tag v-if="img.manual" size="small" type="primary" disable-transitions>人工修改</el-tag>
              </div>
              <div v-if="!img.imageId" class="image-reason">{{ img.reason || '图片不可用' }}</div>
              <template v-else>
                <div v-if="img.summary" class="image-summary">{{ img.summary }}</div>
                <div v-if="img.description" class="image-desc">{{ img.description }}</div>
                <div v-if="img.error" class="image-reason">{{ img.error }}</div>
                <div v-if="editableImages" class="image-actions">
                  <el-button link type="primary" :icon="Edit" @click="emit('editImage', img)">修改描述</el-button>
                  <el-button link type="primary" :icon="Refresh" @click="emit('redescribeImage', img)">重新识别</el-button>
                </div>
              </template>
            </div>
          </div>
        </template>
      </el-scrollbar>
    </div>
    <div class="pane right">
      <div class="pane-title">原文{{ file?.name ? `：${file.name}` : '' }}</div>
      <el-scrollbar class="pane-scroll">
        <!-- eslint-disable-next-line vue/no-v-html -->
        <div ref="bodyRef" class="kb-markdown" v-html="html" />
      </el-scrollbar>
    </div>
  </div>
</template>

<style scoped>
.file-preview {
  display: flex;
  gap: 12px;
  height: 100%;
  min-height: 360px;
}

.pane {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  padding: 0 12px 12px;
}

.pane-tabs :deep(.el-tabs__header) {
  margin-bottom: 8px;
}

.pane-title {
  padding: 10px 0;
  font-weight: 600;
  border-bottom: 1px solid var(--el-border-color-lighter);
  margin-bottom: 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pane-scroll {
  flex: 1;
  min-height: 0;
}

.chunk {
  padding: 8px 10px;
  margin-bottom: 8px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  cursor: pointer;
}

.chunk:hover {
  border-color: var(--el-color-primary-light-5);
}

.chunk.active {
  border-color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}

.chunk.disabled {
  opacity: 0.5;
}

.chunk-head,
.image-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  margin-bottom: 4px;
}

.seq {
  color: var(--el-text-color-secondary);
}

.path {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.meta {
  color: var(--el-text-color-secondary);
  white-space: nowrap;
}

.oversize {
  margin: 4px 0;
  padding: 2px 8px;
}

.chunk-body {
  display: flex;
  gap: 8px;
}

.chunk-img {
  width: 72px;
  height: 72px;
  object-fit: contain;
  flex-shrink: 0;
  background: var(--el-fill-color-light);
  border-radius: 4px;
}

.chunk-text {
  flex: 1;
  font-size: 13px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
  display: -webkit-box;
  -webkit-line-clamp: 8;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.chunk.active .chunk-text {
  display: block;
}

.image-item {
  display: flex;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.image-thumb {
  width: 96px;
  height: 96px;
  flex-shrink: 0;
  background: var(--el-fill-color-light);
  border-radius: 4px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.image-thumb .el-image {
  width: 100%;
  height: 100%;
}

.image-missing {
  color: var(--el-text-color-placeholder);
  font-size: 12px;
}

.image-info {
  flex: 1;
  min-width: 0;
  font-size: 13px;
}

.image-name {
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.image-summary {
  font-weight: 500;
  margin-bottom: 2px;
}

.image-desc {
  color: var(--el-text-color-regular);
  line-height: 1.6;
  white-space: pre-wrap;
}

.image-reason {
  color: var(--el-color-danger);
  font-size: 12px;
}

.kb-markdown {
  font-size: 14px;
  line-height: 1.7;
  word-break: break-word;
}

.kb-markdown :deep(img) {
  max-width: 100%;
  border-radius: 4px;
}

.kb-markdown :deep(pre) {
  background: var(--el-fill-color-light);
  padding: 8px 12px;
  border-radius: 4px;
  overflow-x: auto;
}

.kb-markdown :deep(table) {
  border-collapse: collapse;
}

.kb-markdown :deep(th),
.kb-markdown :deep(td) {
  border: 1px solid var(--el-border-color);
  padding: 4px 8px;
}

.kb-markdown :deep(.kb-hl) {
  background: var(--el-color-warning-light-9);
  outline: 2px solid var(--el-color-warning-light-5);
  border-radius: 2px;
}

.kb-markdown :deep(.kb-img-missing) {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>
