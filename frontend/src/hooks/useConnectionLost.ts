import { notifyManager, useQueryClient } from '@tanstack/react-query'
import { useCallback, useSyncExternalStore } from 'react'

// true khi có dữ liệu đang hiển thị mà lần tải lại gần nhất bị lỗi.
export function useConnectionLost(): boolean {
  const cache = useQueryClient().getQueryCache()
  const subscribe = useCallback(
    (onChange: () => void) => cache.subscribe(notifyManager.batchCalls(onChange)),
    [cache],
  )
  return useSyncExternalStore(subscribe, () =>
    cache
      .findAll({ type: 'active' })
      .some((query) => query.state.status === 'error' && query.state.data !== undefined),
  )
}
