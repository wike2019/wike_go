export interface MenuMeta {
  title: string
  icon: string
}

export interface MenuButton {
  name: string
  desc: string
}

export interface Menu {
  id: number
  parentId: number
  name: string
  path: string
  component: string
  hidden: boolean
  sort: number
  meta: MenuMeta
  buttons: MenuButton[]
  children?: Menu[]
}

export type MenuForm = Omit<Menu, 'id' | 'children'> & { id?: number }

export function createEmptyMenuForm(parentId = 0): MenuForm {
  return {
    parentId,
    name: '',
    path: '',
    component: '',
    hidden: false,
    sort: 0,
    meta: {
      title: '',
      icon: '',
    },
    buttons: [],
  }
}
