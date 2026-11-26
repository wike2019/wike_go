import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { getMenuTree } from '@/api/menu'
import { getProfile, login, logout, verifyLogin } from '@/api/auth'
import { syncMenuRoutes } from '@/router/menuRoutes'
import { useMenuStore } from '@/stores/menu'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import { invalidateSession } from '@/utils/session'
import { createEmptyMenuForm, type Menu } from '@/types/menu'
import type { Profile } from '@/types/auth'

vi.mock('@/api/menu', () => ({ getMenuTree: vi.fn() }))
vi.mock('@/api/auth', () => ({ getProfile: vi.fn(), login: vi.fn(), logout: vi.fn(), verifyLogin: vi.fn() }))
vi.mock('@/utils/dictionary', () => ({ clearDictionaryCache: vi.fn() }))
vi.mock('@/router/menuRoutes', () => ({
  syncMenuRoutes: vi.fn(), findHomePath: (menus: Menu[]) => menus[0]?.path,
}))

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(r => { resolve = r })
  return { promise, resolve }
}
const menu: Menu = { ...createEmptyMenuForm(), id: 1, name: 'users', path: '/users', component: 'views/org/user/index.vue' }
const profile = (admin = false): Profile => ({
  user: { id: 1, username: 'test', isAdmin: admin } as Profile['user'],
  permission: { menuIds: [1], buttons: { 1: ['edit'] } },
})

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  invalidateSession()
  setActivePinia(createPinia())
})

describe('session and permission lifecycle', () => {
  it('keeps failed menu loading retryable', async () => {
    vi.mocked(getMenuTree).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([menu])
    const store = useMenuStore()
    useUserStore().profile = profile()
    await expect(store.load()).rejects.toThrow('offline')
    expect(store.loaded).toBe(false)
    expect(syncMenuRoutes).not.toHaveBeenCalled()
    await store.load()
    expect(store.loaded).toBe(true)
    expect(store.menus).toEqual([menu])
  })

  it('does not add the admin fallback or select an ungranted home for ordinary users', async () => {
    const user = useUserStore()
    user.profile = profile()
    vi.mocked(getMenuTree).mockResolvedValue([{ ...menu, id: 2, name: 'other', path: '/other' }, menu])
    const store = useMenuStore()
    await store.load()
    expect(store.routeMenus).toEqual([menu])
    expect(store.homePath).toBe('/users')
  })

  it('rejects a late menu response after logout and removes old routes', async () => {
    const request = deferred<Menu[]>()
    vi.mocked(getMenuTree).mockReturnValue(request.promise)
    const store = useMenuStore()
    const pending = store.load()
    const assertion = expect(pending).rejects.toThrow('会话已切换')
    useUserStore().clear()
    request.resolve([menu])
    await assertion
    expect(store.loaded).toBe(false)
    expect(store.menus).toEqual([])
    expect(syncMenuRoutes).toHaveBeenLastCalledWith([])
  })

  it('does not restore administrator permissions from an old profile request', async () => {
    const request = deferred<Profile>()
    vi.mocked(getProfile).mockReturnValue(request.promise)
    const permission = usePermissionStore()
    const pending = permission.refresh()
    const assertion = expect(pending).rejects.toThrow('会话已切换')
    expect(permission.canAccess('users')).toBe(false)
    useUserStore().clear()
    request.resolve(profile(true))
    await assertion
    expect(permission.isSuperAdmin).toBe(false)
    expect(permission.ready).toBe(false)
    expect(useUserStore().profile).toBe(null)
  })

  it('deduplicates bootstrap requests and permits access only after both loads succeed', async () => {
    const request = deferred<Menu[]>()
    vi.mocked(getProfile).mockResolvedValue(profile())
    vi.mocked(getMenuTree).mockReturnValue(request.promise)
    const permission = usePermissionStore()
    const first = permission.refresh()
    const second = permission.refresh()
    expect(permission.canUse('users', 'edit')).toBe(false)
    request.resolve([menu])
    await Promise.all([first, second])
    expect(getProfile).toHaveBeenCalledTimes(1)
    expect(getMenuTree).toHaveBeenCalledTimes(1)
    expect(permission.canUse('users', 'edit')).toBe(true)
  })

  it('keeps permissions denied after profile load failure and can retry', async () => {
    vi.mocked(getProfile).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(profile())
    vi.mocked(getMenuTree).mockResolvedValue([menu])
    const permission = usePermissionStore()
    await expect(permission.refresh()).rejects.toThrow('offline')
    expect(permission.error).toBe(true)
    expect(permission.canAccess('users')).toBe(false)
    await permission.refresh()
    expect(permission.error).toBe(false)
    expect(permission.canAccess('users')).toBe(true)
  })

  it('does not let completion of old logout clear a new session', async () => {
    const request = deferred<void>()
    vi.mocked(logout).mockReturnValue(request.promise)
    const user = useUserStore()
    const pending = user.logout()
    invalidateSession()
    user.token = 'new-session'
    request.resolve()
    await pending
    expect(user.token).toBe('new-session')
  })

  it('stays logged out until the new-location mail code is verified', async () => {
    const challenge = { ticket: 't1', email: 'a***@example.com', expiresIn: 600 }
    vi.mocked(login).mockResolvedValue({ verify: challenge })
    vi.mocked(verifyLogin).mockResolvedValue({ token: 'verified' })
    const user = useUserStore()
    await expect(user.login({ username: 'admin', password: 'x' })).resolves.toEqual(challenge)
    expect(user.token).toBe('')
    expect(localStorage.getItem('wike:token')).toBe(null)

    await user.verifyLogin({ ticket: 't1', code: '123456' })
    expect(verifyLogin).toHaveBeenCalledWith({ ticket: 't1', code: '123456' })
    expect(user.token).toBe('verified')
    expect(localStorage.getItem('wike:token')).toBe('verified')
  })

  it('stores the token directly when logging in from a known location', async () => {
    vi.mocked(login).mockResolvedValue({ token: 'direct' })
    const user = useUserStore()
    await expect(user.login({ username: 'admin', password: 'x' })).resolves.toBeUndefined()
    expect(user.token).toBe('direct')
  })
})
