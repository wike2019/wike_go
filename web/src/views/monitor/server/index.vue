<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { getServerState } from '@/api/server'
import { mbToGb, SERVER_REFRESH_SECONDS, usageColor, type ServerState } from '@/types/server'

const state = ref<ServerState>()
const loading = ref(false)
const updatedAt = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
let active = true

const cpuAverage = computed(() => {
  const cpus = state.value?.cpu.cpus ?? []
  return cpus.length ? Math.round(cpus.reduce((sum, v) => sum + v, 0) / cpus.length) : 0
})

async function loadState() {
  loading.value = true
  try {
    state.value = await getServerState()
    updatedAt.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
  } finally {
    loading.value = false
    // 上一次请求结束后再计时，避免采样慢时请求堆积
    if (active) timer = setTimeout(loadState, SERVER_REFRESH_SECONDS * 1000)
  }
}

onMounted(loadState)
onUnmounted(() => {
  active = false
  clearTimeout(timer)
})
</script>

<template>
  <div v-loading="!state && loading" class="server-page">
    <template v-if="state">
      <div class="stat-row">
        <el-card shadow="never" class="stat-card">
          <div class="stat-label">CPU 平均</div>
          <div class="stat-value" :style="{ color: usageColor(cpuAverage) }">
            {{ cpuAverage }}<span class="unit">%</span>
          </div>
        </el-card>
        <el-card shadow="never" class="stat-card">
          <div class="stat-label">内存</div>
          <div class="stat-value" :style="{ color: usageColor(state.ram.usedPercent) }">
            {{ state.ram.usedPercent }}<span class="unit">%</span>
            <span class="sub">{{ mbToGb(state.ram.usedMb) }} / {{ mbToGb(state.ram.totalMb) }} GB</span>
          </div>
        </el-card>
        <el-card shadow="never" class="stat-card">
          <div class="stat-label">磁盘 · {{ state.disk.mountPoint }}</div>
          <div class="stat-value" :style="{ color: usageColor(state.disk.usedPercent) }">
            {{ state.disk.usedPercent }}<span class="unit">%</span>
          </div>
        </el-card>
        <el-card shadow="never" class="stat-card">
          <div class="stat-label">Goroutines</div>
          <div class="stat-value">{{ state.os.numGoroutine }}</div>
        </el-card>
      </div>

      <div class="detail-row">
        <el-card shadow="never" class="cpu-card">
          <template #header>
            <div class="card-header">
              <span>CPU 每核负载</span>
              <span class="hint">{{ state.os.numCpu }} 逻辑核 · {{ state.cpu.cores }} 物理核</span>
            </div>
          </template>
          <div class="core-grid">
            <div v-for="(usage, i) in state.cpu.cpus" :key="i" class="core-item">
              <span class="core-name">core {{ i }}</span>
              <el-progress
                class="core-bar"
                :percentage="Math.round(usage)"
                :color="usageColor(usage)"
                :show-text="false"
                :stroke-width="6"
              />
              <span class="core-value">{{ Math.round(usage) }}%</span>
            </div>
          </div>
        </el-card>

        <el-card shadow="never" class="disk-card">
          <template #header>
            <div class="card-header"><span>磁盘</span></div>
          </template>
          <div class="disk-line">
            <span>{{ state.disk.mountPoint }}</span>
            <span class="hint">
              {{ mbToGb(state.disk.usedMb) }} / {{ mbToGb(state.disk.totalMb) }} GB · {{ state.disk.usedPercent }}%
            </span>
          </div>
          <el-progress
            :percentage="state.disk.usedPercent"
            :color="usageColor(state.disk.usedPercent)"
            :show-text="false"
            :stroke-width="8"
          />
        </el-card>
      </div>

      <div class="env-row">
        <el-tag type="info" disable-transitions>OS <b>{{ state.os.goos }}</b></el-tag>
        <el-tag type="info" disable-transitions>Go <b>{{ state.os.goVersion }}</b></el-tag>
        <el-tag type="info" disable-transitions>编译器 <b>{{ state.os.compiler }}</b></el-tag>
        <el-tag type="info" disable-transitions>逻辑核 <b>{{ state.os.numCpu }}</b></el-tag>
      </div>
    </template>

    <div class="footer hint">{{ SERVER_REFRESH_SECONDS }} 秒自动刷新 · 最近更新 {{ updatedAt || '-' }}</div>
  </div>
</template>

<style scoped>
.server-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 200px;
}

.el-card {
  border: none;
}

.stat-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.stat-label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.stat-value {
  margin-top: 8px;
  font-size: 28px;
  font-weight: 600;
  line-height: 1;
  color: var(--el-text-color-primary);
}

.unit {
  margin-left: 2px;
  font-size: 14px;
  font-weight: normal;
}

.sub {
  margin-left: 6px;
  font-size: 13px;
  font-weight: normal;
  color: var(--el-text-color-secondary);
}

.detail-row {
  display: grid;
  grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
  gap: 12px;
  align-items: start;
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-weight: 600;
}

.hint {
  font-size: 12px;
  font-weight: normal;
  color: var(--el-text-color-secondary);
}

.core-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 32px;
}

.core-item {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
}

.core-name {
  width: 48px;
  color: var(--el-text-color-regular);
}

.core-bar {
  flex: 1;
}

.core-value {
  width: 36px;
  text-align: right;
  color: var(--el-text-color-secondary);
}

.disk-line {
  display: flex;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 13px;
}

.env-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.env-row b {
  margin-left: 4px;
}

.footer {
  text-align: right;
}

@media (max-width: 992px) {
  .stat-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .detail-row {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
