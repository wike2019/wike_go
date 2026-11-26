import type {
  Dictionary,
  DictionaryDetail,
  DictionaryDetailForm,
  DictionaryExport,
  DictionaryForm,
} from '@/types/dictionary'
import { request } from '@/utils/request'

export function getDictionaries(keyword?: string): Promise<Dictionary[]> {
  return request<Dictionary[]>({ url: '/dictionaries', method: 'get', params: { keyword } })
}

export function createDictionary(data: DictionaryForm): Promise<void> {
  return request({ url: '/dictionaries', method: 'post', data })
}

export function updateDictionary(id: number, data: DictionaryForm): Promise<void> {
  return request({ url: `/dictionaries/${id}`, method: 'put', data })
}

export function deleteDictionary(id: number): Promise<void> {
  return request({ url: `/dictionaries/${id}`, method: 'delete' })
}

export function getDictionaryDetails(id: number): Promise<DictionaryDetail[]> {
  return request<DictionaryDetail[]>({ url: `/dictionaries/${id}/details`, method: 'get' })
}

export function exportDictionary(id: number): Promise<DictionaryExport> {
  return request<DictionaryExport>({ url: `/dictionaries/${id}/export`, method: 'get' })
}

export function importDictionary(data: DictionaryExport): Promise<void> {
  return request({ url: '/dictionaries/import', method: 'post', data })
}

/** 业务页面请使用 utils/dictionary 中带缓存的 getDictionary */
export function getDictionaryOptions(type: string): Promise<DictionaryDetail[]> {
  return request<DictionaryDetail[]>({ url: `/dictionaries/options/${encodeURIComponent(type)}`, method: 'get' })
}

export function createDictionaryDetail(data: DictionaryDetailForm): Promise<void> {
  return request({ url: '/dictionary-details', method: 'post', data })
}

export function updateDictionaryDetail(id: number, data: DictionaryDetailForm): Promise<void> {
  return request({ url: `/dictionary-details/${id}`, method: 'put', data })
}

export function deleteDictionaryDetail(id: number): Promise<void> {
  return request({ url: `/dictionary-details/${id}`, method: 'delete' })
}
