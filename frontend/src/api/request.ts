export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields?: Record<string, string>

  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

type ErrorEnvelope = {
  error?: { code?: string; message?: string; fields?: Record<string, string> }
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network_error', 'Không kết nối được tới máy chủ.')
  }

  if (response.status === 204) return undefined as T

  // The proxy (nginx) can return HTML on errors, so do not assume the body is always JSON.
  const data: unknown = await response.json().catch(() => null)

  if (!response.ok) {
    const error = (data as ErrorEnvelope | null)?.error
    throw new ApiError(
      response.status,
      error?.code ?? 'unknown',
      error?.message ?? `Máy chủ trả về lỗi (HTTP ${response.status}).`,
      error?.fields,
    )
  }
  if (data === null) {
    throw new ApiError(response.status, 'invalid_response', 'Phản hồi của máy chủ không hợp lệ.')
  }
  return data as T
}

// Retrying a 4xx error is pointless: the same request gets the same answer.
export function shouldRetry(failureCount: number, error: Error): boolean {
  const isClientError = error instanceof ApiError && error.status >= 400 && error.status < 500
  return !isClientError && failureCount < 2
}
