import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import ElementPlus from 'element-plus'
import PermissionDrawer from '@/views/permission/role/components/PermissionDrawer.vue'
import { getMenuTree } from '@/api/menu'
import { getAllApis } from '@/api/sysApi'
import { getRoleApis, getRolePermission, saveRolePermission } from '@/api/role'
import { createEmptyMenuForm } from '@/types/menu'

vi.mock('@/api/menu', () => ({ getMenuTree: vi.fn() }))
vi.mock('@/api/sysApi', () => ({ getAllApis: vi.fn() }))
vi.mock('@/api/role', () => ({ getRoleApis: vi.fn(), getRolePermission: vi.fn(), saveRolePermission: vi.fn() }))

const wrappers: ReturnType<typeof mount>[] = []
function render() {
  const wrapper = mount(PermissionDrawer, {
    global: {
      plugins: [ElementPlus],
      stubs: {
        ElDrawer: defineComponent({ setup: (_, { slots }) => () => h('div', [slots.header?.(), slots.default?.()]) }),
      },
    },
  })
  wrappers.push(wrapper)
  return wrapper
}
const role = { id: 1, name: 'role', remark: '', dataScope: 4 as const }
const menu = { ...createEmptyMenuForm(), id: 1, name: 'menu', meta: {title:'菜单',icon:''}, buttons: [] }
beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(getMenuTree).mockResolvedValue([menu])
  vi.mocked(getAllApis).mockResolvedValue([{ id: 7, group: 'users', method: 'GET', path: '/users', description: 'list' }])
  vi.mocked(getRolePermission).mockResolvedValue({ menuIds: [1], buttons: {} })
  vi.mocked(getRoleApis).mockResolvedValue([7])
  vi.mocked(saveRolePermission).mockResolvedValue()
})
afterEach(() => wrappers.splice(0).forEach(wrapper => wrapper.unmount()))
function confirm(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button').find(button => button.text() === '确 定')!
}

it('disables submitting during loading and sends one combined save after loading', async () => {
  let resolve!: (value: { menuIds: number[]; buttons: {} }) => void
  vi.mocked(getRolePermission).mockReturnValue(new Promise(r => { resolve = r }))
  const wrapper = render()
  const opening = (wrapper.vm as unknown as {open: (value: typeof role) => Promise<void>}).open(role)
  await flushPromises()
  expect(confirm(wrapper).attributes('disabled')).toBeDefined()
  await confirm(wrapper).trigger('click')
  expect(saveRolePermission).not.toHaveBeenCalled()
  resolve({menuIds:[1],buttons:{}})
  await opening
  await flushPromises()
  await confirm(wrapper).trigger('click')
  await flushPromises()
  expect(saveRolePermission).toHaveBeenCalledExactlyOnceWith(1,{menuIds:[1],buttons:{},apiIds:[7]})
})

it('does not allow saving after any loading request fails', async () => {
  vi.mocked(getRoleApis).mockRejectedValue(new Error('offline'))
  const wrapper = render()
  await (wrapper.vm as unknown as {open: (value: typeof role) => Promise<void>}).open(role)
  await flushPromises()
  expect(confirm(wrapper).attributes('disabled')).toBeDefined()
  expect(wrapper.text()).toContain('重试')
  expect(saveRolePermission).not.toHaveBeenCalled()
})

it('ignores a previous role response when a different role has been opened', async () => {
  let resolve!: (value: {menuIds:number[];buttons:{}}) => void
  vi.mocked(getRolePermission).mockReturnValueOnce(new Promise(r => {resolve=r})).mockResolvedValueOnce({menuIds:[],buttons:{}})
  vi.mocked(getRoleApis).mockResolvedValueOnce([7]).mockResolvedValueOnce([])
  const wrapper = render()
  const instance = wrapper.vm as unknown as {open: (value: typeof role) => Promise<void>}
  const old = instance.open(role)
  await instance.open({...role,id:2,name:'second'})
  resolve({menuIds:[1],buttons:{}})
  await old
  await flushPromises()
  await confirm(wrapper).trigger('click')
  await flushPromises()
  expect(saveRolePermission).toHaveBeenCalledExactlyOnceWith(2,{menuIds:[],buttons:{},apiIds:[]})
})
