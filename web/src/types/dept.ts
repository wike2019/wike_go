export interface Dept {
  id: number
  parentId: number
  name: string
  sort: number
  /** 部门负责人用户ID，0 表示未设置；工作流「部门负责人」审批人据此查找 */
  leaderId: number
  children?: Dept[]
}

export type DeptForm = Omit<Dept, 'id' | 'children'> & { id?: number }

export function createEmptyDeptForm(parentId = 0): DeptForm {
  return {
    parentId,
    name: '',
    sort: 0,
    leaderId: 0,
  }
}
