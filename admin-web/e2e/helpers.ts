import { expect, type Page } from '@playwright/test'

export async function login(page: Page) {
  await page.goto('/login')
  await page.getByPlaceholder('root').fill('root')
  await page.getByPlaceholder('至少 12 位').fill('correct horse battery staple')
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page.getByRole('heading', { name: '总览' })).toBeVisible()
}

export async function reauth(page: Page) {
  await expect(page.getByRole('heading', { name: '重新验证身份' }).first()).toBeVisible()
  await page.locator('input[type="password"]').last().fill('correct horse battery staple')
  await page.getByRole('button', { name: '验证' }).click()
}
