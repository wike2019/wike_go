import { getDictionaryOptions } from '@/api/dictionary'
import type { DictionaryDetail } from '@/types/dictionary'

const cache = new Map<string, Promise<DictionaryDetail[]>>()

/**
 * 按字典类型获取启用的字典项，结果按类型缓存，失败时不缓存。
 * 用法：const genders = await getDictionary('gender')
 */
export function getDictionary(type: string): Promise<DictionaryDetail[]> {
  let items = cache.get(type)
  if (!items) {
    items = getDictionaryOptions(type).catch((err) => {
      cache.delete(type)
      throw err
    })
    cache.set(type, items)
  }
  return items
}

/** 字典或字典项变更后清除缓存，不传 type 时清除全部 */
export function clearDictionaryCache(type?: string) {
  if (type === undefined) {
    cache.clear()
  } else {
    cache.delete(type)
  }
}

/** 按字典值查找字典项 */
export function findDictionaryItem(items: DictionaryDetail[], value: string): DictionaryDetail | undefined {
  return items.find((item) => item.value === value)
}
