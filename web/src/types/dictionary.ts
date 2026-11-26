export interface Dictionary {
  id: number
  name: string
  /** 字典类型编码，业务代码按它获取字典项 */
  type: string
  enabled: boolean
  sort: number
  remark: string
}

export type DictionaryForm = Omit<Dictionary, 'id'> & { id?: number }

export interface DictionaryDetail {
  id: number
  dictionaryId: number
  label: string
  /** 同一字典内唯一 */
  value: string
  /** 冗余扩展字段，含义由使用方约定 */
  extend1: string
  extend2: string
  enabled: boolean
  sort: number
}

export type DictionaryDetailForm = Omit<DictionaryDetail, 'id'> & { id?: number }

export type DictionaryDetailExport = Omit<DictionaryDetail, 'id' | 'dictionaryId'>

/** 导入导出的字典文件格式 */
export interface DictionaryExport extends Omit<Dictionary, 'id'> {
  details: DictionaryDetailExport[]
}

export function createEmptyDictionaryForm(): DictionaryForm {
  return {
    name: '',
    type: '',
    enabled: true,
    sort: 0,
    remark: '',
  }
}

export function createEmptyDetailForm(dictionaryId: number): DictionaryDetailForm {
  return {
    dictionaryId,
    label: '',
    value: '',
    extend1: '',
    extend2: '',
    enabled: true,
    sort: 0,
  }
}
