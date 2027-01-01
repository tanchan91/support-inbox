const COALESCE_MS = 150

// Coalesces requests that arrive in a burst into one run, and never runs two at a time.
export function createCoalescer(run: () => Promise<void>) {
  let isRequested = false
  let timer: ReturnType<typeof setTimeout> | undefined
  let isRunning = false
  let isDisposed = false

  function schedule() {
    // Only one batch at a time. If each new event cancelled the running batch, a steady burst
    // of events would stop any request from finishing.
    if (isDisposed || isRunning || timer !== undefined) return
    timer = setTimeout(flush, COALESCE_MS)
  }

  async function flush() {
    timer = undefined
    isRunning = true
    isRequested = false
    await run()
    isRunning = false
    if (isRequested) schedule()
  }

  return {
    request() {
      isRequested = true
      schedule()
    },
    dispose() {
      isDisposed = true
      clearTimeout(timer)
    },
  }
}
