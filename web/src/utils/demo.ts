export interface DemoAccount {
  username: string
  password: string
}

/**
 * 仅在 demo 构建（VITE_DEMO=true）时返回演示账号，其他构建返回 null，登录页据此决定是否显示并预填账号密码。
 * 账号密码必须直接写在条件分支里：VITE_DEMO 在构建时被静态替换，非 demo 构建会整段删除该分支，
 * 密码不会进入产物；若提到模块顶层，打包器无法删除，密码会泄露到正式构建中。
 * 密码与后端 demo 模式下超级管理员的固定密码保持一致（server/controller/demo.go）
 */
export function demoAccount(): DemoAccount | null {
  if (import.meta.env.VITE_DEMO === 'true') {
    return { username: 'admin', password: 'admin888' }
  }
  return null
}
