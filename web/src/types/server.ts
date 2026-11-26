/** 与后端 wike_core/func/os.Server 保持一致 */
export interface ServerState {
  os: {
    goos: string
    /** 逻辑核数 */
    numCpu: number
    compiler: string
    goVersion: string
    numGoroutine: number
  }
  cpu: {
    /** 每个逻辑核的使用率，0-100 */
    cpus: number[]
    /** 物理核数 */
    cores: number
  }
  ram: {
    usedMb: number
    totalMb: number
    usedPercent: number
  }
  disk: {
    mountPoint: string
    usedMb: number
    usedGb: number
    totalMb: number
    totalGb: number
    usedPercent: number
  }
}

export const SERVER_REFRESH_SECONDS = 10

/** 使用率达到 70% 为警告，达到 90% 为危险 */
export function usageColor(percent: number) {
  if (percent >= 90) return 'var(--el-color-danger)'
  if (percent >= 70) return 'var(--el-color-warning)'
  return 'var(--el-color-primary)'
}

export function mbToGb(mb: number) {
  return (mb / 1024).toFixed(1)
}
