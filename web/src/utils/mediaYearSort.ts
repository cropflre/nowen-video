// 年份未知的条目，无论选择最早还是最新，都留在分页结果末尾。
export function compareMediaYears(left: number, right: number, order: 'asc' | 'desc') {
  if (left <= 0) return right <= 0 ? 0 : 1
  if (right <= 0) return -1
  return order === 'asc' ? left - right : right - left
}

export function parseMixedMediaSort(value: string) {
  const [field, direction] = value.split('_')
  const sort = field === 'title' || field === 'year' || field === 'rating' ? field : 'added'
  const order = direction === 'asc' ? 'asc' : 'desc'
  return { sort, order } as const
}
