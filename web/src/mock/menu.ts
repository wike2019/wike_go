import { ElMessage } from 'element-plus'
import { createEmptyMenuForm, type Menu, type MenuForm } from '@/types/menu'

function seed(
  id: number,
  parentId: number,
  title: string,
  name: string,
  icon: string,
  sort: number,
  component: string,
): Menu {
  const base = createEmptyMenuForm(parentId)
  return {
    ...base,
    id,
    name,
    path: name,
    component,
    sort,
    meta: { ...base.meta, title, icon },
  }
}

const HOLDER = 'views/routerHolder.vue'

const db: Menu[] = [
  seed(1, 0, '仪表盘', 'dashboard', 'Odometer', 1, 'views/dashboard/index.vue'),
  seed(2, 0, '权限管理', 'permission', 'Lock', 2, HOLDER),
  seed(3, 0, '组织管理', 'org', 'Share', 3, HOLDER),
  seed(4, 0, '系统设置', 'systemConfig', 'Setting', 4, HOLDER),
  seed(5, 0, '运维监控', 'monitor', 'Monitor', 5, HOLDER),
  seed(6, 0, '媒体管理', 'media', 'FolderOpened', 6, HOLDER),
  seed(10, 2, '菜单管理', 'menu', 'Menu', 1, 'views/permission/menu/index.vue'),
  seed(11, 2, '角色管理', 'role', 'User', 2, 'views/permission/role/index.vue'),
  seed(12, 2, 'api管理', 'api', 'Connection', 3, 'views/permission/api/index.vue'),
  seed(13, 3, '用户管理', 'user', 'User', 1, 'views/org/user/index.vue'),
  seed(14, 3, '部门管理', 'department', 'OfficeBuilding', 2, 'views/org/department/index.vue'),
  seed(20, 4, '字典管理', 'dictionary', 'Notebook', 2, 'views/system/dictionary/index.vue'),
  seed(21, 4, '参数管理', 'sysParams', 'SetUp', 3, 'views/system/params/index.vue'),
  seed(22, 4, '安全配置', 'security', 'Lock', 4, 'views/system/security/index.vue'),
  seed(30, 5, '服务器状态', 'serverState', 'Cpu', 1, 'views/monitor/server/index.vue'),
  seed(40, 6, '文件上传', 'upload', 'Upload', 1, 'views/media/upload/index.vue'),
]

let nextId = 100

function delay(ms = 200) {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function fail(msg: string): never {
  ElMessage.error(msg)
  throw new Error(msg)
}

function assertNameUnique(name: string, excludeId?: number) {
  if (db.some((m) => m.name === name && m.id !== excludeId)) {
    fail(`路由Name「${name}」已存在`)
  }
}

function buildTree(parentId: number): Menu[] {
  return db
    .filter((m) => m.parentId === parentId)
    .sort((a, b) => a.sort - b.sort || a.id - b.id)
    .map((m) => {
      const children = buildTree(m.id)
      const node = structuredClone(m)
      return children.length ? { ...node, children } : node
    })
}

export async function getMenuTree(): Promise<Menu[]> {
  await delay()
  return buildTree(0)
}

export async function createMenu(data: MenuForm): Promise<void> {
  await delay()
  assertNameUnique(data.name)
  db.push({ ...structuredClone(data), id: nextId++ })
}

export async function updateMenu(id: number, data: MenuForm): Promise<void> {
  await delay()
  const index = db.findIndex((m) => m.id === id)
  if (index === -1) fail('菜单不存在')
  assertNameUnique(data.name, id)
  db[index] = { ...structuredClone(data), id }
}

export async function deleteMenu(id: number): Promise<void> {
  await delay()
  if (db.some((m) => m.parentId === id)) fail('请先删除子菜单')
  const index = db.findIndex((m) => m.id === id)
  if (index !== -1) db.splice(index, 1)
}
