import { expect } from '@playwright/test'

const BASE_URL = 'http://127.0.0.1:18848'

/**
 * Transitions the freshly seeded default password (Admin1984) to the password
 * used by reader.spec.ts before the test suite runs.
 */
export default async function globalSetup(): Promise<void> {
  const loginRes = await fetch(`${BASE_URL}/api/auth/login`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: BASE_URL,
    },
    body: JSON.stringify({ username: 'admin', password: 'Admin1984' }),
  })
  expect(loginRes.ok).toBe(true)
  const loginBody = (await loginRes.json()) as {
    authenticated: boolean
    mustChangePassword: boolean
  }
  expect(loginBody.authenticated).toBe(true)
  expect(loginBody.mustChangePassword).toBe(true)

  const setCookie = loginRes.headers.get('set-cookie')
  expect(setCookie).toBeTruthy()
  const cookie = setCookie?.split(';', 1)[0] ?? ''

  const blockedRes = await fetch(`${BASE_URL}/api/workspace`, {
    headers: { Cookie: cookie },
  })
  expect(blockedRes.status).toBe(403)
  const blockedBody = (await blockedRes.json()) as { code: string }
  expect(blockedBody.code).toBe('password_change_required')

  const changeRes = await fetch(`${BASE_URL}/api/auth/change-password`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: BASE_URL,
      Cookie: cookie,
    },
    body: JSON.stringify({
      currentPassword: 'Admin1984',
      newPassword: 'reader-test',
    }),
  })
  expect(changeRes.ok).toBe(true)
  const changeBody = (await changeRes.json()) as { mustChangePassword: boolean }
  expect(changeBody.mustChangePassword).toBe(false)
}
