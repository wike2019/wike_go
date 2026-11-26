import { defineStore } from 'pinia'
import { ref } from 'vue'
import { getTodoCount } from '@/api/workflow'

const POLL_INTERVAL = 60_000

/** 侧边栏「待我审批」角标；有组件订阅时定时刷新 */
export const useWorkflowStore = defineStore('workflow', () => {
  const todoCount = ref(0)
  let subscribers = 0
  let timer: ReturnType<typeof setInterval> | undefined
  let pending: Promise<void> | undefined

  function startTimer() {
    timer ??= setInterval(() => document.visibilityState === 'visible' && refreshTodo(), POLL_INTERVAL)
  }

  /** 请求失败（如未授权该接口）时暂停轮询，避免每分钟弹一次错误；之后手动刷新成功再恢复 */
  function refreshTodo(): Promise<void> {
    pending ??= getTodoCount()
      .then((res) => {
        todoCount.value = res.count
        if (subscribers) startTimer()
      })
      .catch(() => {
        clearInterval(timer)
        timer = undefined
      })
      .finally(() => {
        pending = undefined
      })
    return pending
  }

  function onVisible() {
    if (document.visibilityState === 'visible' && timer) refreshTodo()
  }

  function subscribe() {
    subscribers++
    if (subscribers > 1) return
    refreshTodo()
    document.addEventListener('visibilitychange', onVisible)
  }

  function unsubscribe() {
    subscribers = Math.max(0, subscribers - 1)
    if (subscribers) return
    clearInterval(timer)
    timer = undefined
    todoCount.value = 0
    document.removeEventListener('visibilitychange', onVisible)
  }

  return { todoCount, refreshTodo, subscribe, unsubscribe }
})
