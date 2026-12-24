const API = '/api/v1'

export class ApiError extends Error {
  readonly status: number
  readonly sessionExpired: boolean

  constructor(status: number, message: string, sessionExpired = false) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.sessionExpired = sessionExpired
  }
}

export async function request<T = unknown>(path: string, token?: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body) headers.set('Content-Type', 'application/json')
  if (token) headers.set('Authorization', `Bearer ${token}`)
  let response: Response
  try {
    response = await fetch(`${API}${path}`, { ...init, headers })
  } catch (error) {
    if (init.signal?.aborted) throw error
    throw new Error('Нет связи с сервером. Попробуйте ещё раз.')
  }
  const data = await response.json().catch(() => null)
  init.signal?.throwIfAborted()
  if (response.ok) {
    if (data === null && response.status !== 204) throw new Error('Сервер вернул некорректный ответ.')
    return data as T
  }

  const message = typeof data?.error === 'string' && data.error.trim() ? data.error : `Ошибка ${response.status}`
  const sessionExpired = response.status === 401 && !!token
  if (sessionExpired) {
    window.dispatchEvent(new CustomEvent('messenger:unauthorized', { detail: { token, message } }))
  }
  throw new ApiError(response.status, message, sessionExpired)
}
