import { ref } from 'vue'
import type { DictionaryDetail } from '@/types/dictionary'
import { findDictionaryItem, getDictionary } from '@/utils/dictionary'

/**
 * 在组件中使用字典：
 * const { items, labelOf } = useDictionary('gender')
 * 模板中 <el-option v-for="o in items" :label="o.label" :value="o.value" />，表格中 {{ labelOf(row.gender) }}
 */
export function useDictionary(type: string) {
  const items = ref<DictionaryDetail[]>([])
  const loading = ref(true)

  getDictionary(type)
    .then((list) => (items.value = list))
    .catch(() => {})
    .finally(() => (loading.value = false))

  /** 找不到对应字典项时原样返回字典值 */
  function labelOf(value: string | number | null | undefined) {
    if (value === null || value === undefined) return ''
    return findDictionaryItem(items.value, String(value))?.label ?? String(value)
  }

  return { items, loading, labelOf }
}
