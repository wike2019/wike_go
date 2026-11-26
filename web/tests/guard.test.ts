import { beforeEach, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { flushPromises } from '@vue/test-utils'
import { setupRouterGuard } from '@/router/guard'

const state = vi.hoisted(() => ({
  user: { token:'token', clear:vi.fn() },
  menu: { loaded:false, homePath:'/target' },
  permission: { ready:false, refresh:vi.fn(), canAccess:vi.fn() },
}))
vi.mock('@/stores/user', () => ({useUserStore:()=>state.user}))
vi.mock('@/stores/menu', () => ({useMenuStore:()=>state.menu}))
vi.mock('@/stores/permission', () => ({usePermissionStore:()=>state.permission}))
vi.mock('@/utils/request', () => ({setUnauthorizedHandler:vi.fn()}))
vi.mock('@/router/index', () => ({LOGIN_ROUTE_NAME:'login'}))
vi.mock('element-plus', () => ({ElMessage:{warning:vi.fn()}}))

beforeEach(() => {
  vi.resetAllMocks()
  state.user.token='token'
  state.menu.loaded=false
  state.permission.ready=false
  state.permission.canAccess.mockReturnValue(true)
})
function router() {
  const result = createRouter({history:createMemoryHistory(),routes:
    ['login','target','sessionError','forbidden'].map(name=>({path:`/${name}`,name,component:{template:'<div />'}})),
  })
  setupRouterGuard(result)
  return result
}
it('waits for permissions before entering a business route', async () => {
  let finish!: () => void
  state.permission.refresh.mockReturnValue(new Promise<void>(resolve=>{finish=()=>{
    state.menu.loaded=true
    state.permission.ready=true
    resolve()
  }}))
  const appRouter=router()
  const navigation=appRouter.push('/target')
  await flushPromises()
  expect(appRouter.currentRoute.value.name).not.toBe('target')
  finish()
  await navigation
  expect(appRouter.currentRoute.value.name).toBe('target')
})
it('routes load failures to a retry page instead of entering the business route', async () => {
  state.permission.refresh.mockRejectedValue(new Error('offline'))
  const appRouter=router()
  await appRouter.push('/target')
  expect(appRouter.currentRoute.value.name).toBe('sessionError')
  expect(appRouter.currentRoute.value.query.redirect).toBe('/target')
})
it('denies a route absent from the loaded permission set', async () => {
  state.menu.loaded=true
  state.permission.ready=true
  state.permission.canAccess.mockReturnValue(false)
  const appRouter=router()
  await appRouter.push('/target')
  expect(appRouter.currentRoute.value.name).toBe('forbidden')
})
