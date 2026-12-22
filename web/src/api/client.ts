import type { FileListResponse, FileMetaResponse, SessionResponse, TextResponse } from './types'
import type { SettingsResponse, UpdateCheckResponse, UpdateApplyResponse } from './types'
import type { BrowseResponse } from './types'

export const AUTH_EXPIRED_EVENT = 'web-reader:auth-expired'
export const PASSWORD_CHANGE_REQUIRED_EVENT = 'web-reader:password-change-required'

export class ApiError extends Error {
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

function apiUrl(endpoint: string, params?: Record<string, string>): string {
  const query = new URLSearchParams(params)
  const suffix = query.size > 0 ? `?${query.toString()}` : ''
  return `/api${endpoint}${suffix}`
}

async function request<T>(endpoint: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  let response: Response
  try {
    response = await fetch(endpoint, {
      ...init,
      headers,
      credentials: 'same-origin',
    })
  } catch (error) {
    if (
      typeof error === 'object' &&
      error !== null &&
      'name' in error &&
      error.name === 'AbortError'
    ) {
      throw error
    }
    throw new ApiError(error instanceof Error ? error.message : '网络连接失败', 0)
  }

  if (!response.ok) {
    let message = `请求失败（${response.status}）`
    let code = ''
    const textBody = await response
      .clone()
      .text()
      .catch(() => '')
    try {
      const payload = (await response.json()) as {
        code?: string
        error?: string
        message?: string
      }
      code = payload.code || ''
      message = payload.message || payload.error || message
    } catch {
      if (textBody.trim()) message = textBody.trim()
    }

    if (
      response.status === 401 &&
      !endpoint.startsWith('/api/auth/login') &&
      !endpoint.startsWith('/api/auth/session') &&
      !endpoint.startsWith('/api/auth/change-password') &&
      typeof window !== 'undefined'
    ) {
      window.dispatchEvent(new CustomEvent(AUTH_EXPIRED_EVENT))
    }
    if (
      response.status === 403 &&
      code === 'password_change_required' &&
      typeof window !== 'undefined'
    ) {
      window.dispatchEvent(new CustomEvent(PASSWORD_CHANGE_REQUIRED_EVENT))
    }
    throw new ApiError(message, response.status)
  }

  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

export async function getSession(): Promise<SessionResponse> {
  return request<SessionResponse>(apiUrl('/auth/session'))
}

export async function login(username: string, password: string): Promise<SessionResponse> {
  return request<SessionResponse>(apiUrl('/auth/login'), {
    method: 'POST',
    body: JSON.stringify({ username, password }),
  })
}

export async function changePassword(
  currentPassword: string,
  newPassword: string,
): Promise<SessionResponse> {
  return request<SessionResponse>(apiUrl('/auth/change-password'), {
    method: 'POST',
    body: JSON.stringify({ currentPassword, newPassword }),
  })
}

export async function logout(): Promise<void> {
  await request<void>(apiUrl('/auth/logout'), {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function getWorkspace(): Promise<{ workspace: string }> {
  return request<{ workspace: string }>(apiUrl('/workspace'))
}

export async function setWorkspace(workspace: string): Promise<{ workspace: string }> {
  return request<{ workspace: string }>(apiUrl('/workspace'), {
    method: 'POST',
    body: JSON.stringify({ workspace }),
  })
}

export async function listDirectory(path: string, signal?: AbortSignal): Promise<FileListResponse> {
  return request<FileListResponse>(apiUrl('/fs/list', { path }), { signal })
}

export async function browseDirectories(path: string): Promise<BrowseResponse> {
  return request<BrowseResponse>(apiUrl('/fs/browse', { path }))
}

export async function getSettings(): Promise<SettingsResponse> {
  return request<SettingsResponse>(apiUrl('/settings'))
}

export async function setSettings(enableTerminal: boolean): Promise<SettingsResponse> {
  return request<SettingsResponse>(apiUrl('/settings'), {
    method: 'POST',
    body: JSON.stringify({ enableTerminal }),
  })
}

export async function getFileMeta(path: string, signal?: AbortSignal): Promise<FileMetaResponse> {
  return request<FileMetaResponse>(apiUrl('/fs/meta', { path }), { signal })
}

export async function getTextFile(path: string, signal?: AbortSignal): Promise<TextResponse> {
  return request<TextResponse>(apiUrl('/fs/text', { path }), { signal })
}

export function rawFileUrl(
  path: string,
  download = false,
  extraParams?: Record<string, string>,
): string {
  const params: Record<string, string> = { path, ...(extraParams || {}) }
  if (download) {
    params.download = '1'
  }
  return apiUrl('/fs/raw', params)
}

export function zipUrl(path: string): string {
  return apiUrl('/fs/zip', { path })
}

async function createEntry(endpoint: string, path: string): Promise<FileMetaResponse> {
  return request<FileMetaResponse>(apiUrl(endpoint), {
    method: 'POST',
    body: JSON.stringify({ path }),
  })
}

export const createFile = (path: string) => createEntry('/fs/file', path)
export const createDir = (path: string) => createEntry('/fs/dir', path)

export async function uploadFile(path: string, body: ArrayBuffer): Promise<FileMetaResponse> {
  const headers = new Headers()
  headers.set('Accept', 'application/json')
  headers.set('Content-Type', 'application/octet-stream')
  return request<FileMetaResponse>(apiUrl('/fs/upload', { path }), {
    method: 'POST',
    headers,
    body,
    credentials: 'same-origin',
  })
}

export async function renameFile(path: string, newName: string): Promise<FileMetaResponse> {
  return request<FileMetaResponse>(apiUrl('/fs/rename'), {
    method: 'POST',
    body: JSON.stringify({ path, newName }),
  })
}

export async function deleteFile(path: string): Promise<{ deleted: string }> {
  return request<{ deleted: string }>(apiUrl('/fs/delete', { path }), {
    method: 'DELETE',
  })
}

export async function moveFile(path: string, targetDir: string): Promise<FileMetaResponse> {
  return request<FileMetaResponse>(apiUrl('/fs/move'), {
    method: 'POST',
    body: JSON.stringify({ path, targetDir }),
  })
}

export async function saveTextFile(path: string, content: string): Promise<FileMetaResponse> {
  const buffer = new TextEncoder().encode(content).buffer
  return uploadFile(path, buffer)
}

export async function checkUpdate(): Promise<UpdateCheckResponse> {
  return request<UpdateCheckResponse>(apiUrl('/update/check'))
}

export async function applyUpdate(): Promise<UpdateApplyResponse> {
  return request<UpdateApplyResponse>(apiUrl('/update/apply'), {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function checkHealth(): Promise<boolean> {
  try {
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), 3000)
    const resp = await fetch('/healthz', {
      signal: controller.signal,
      cache: 'no-store',
    })
    clearTimeout(timer)
    return resp.ok
  } catch {
    return false
  }
}
