import { expect, test } from '@playwright/test'
import { installMock } from './mockApi'
import { login } from './helpers'

test('password login reaches dashboard', async ({ page }) => {
  installMock(page)
  await login(page)
  await expect(page.getByText('队列与 Worker')).toBeVisible()
})

test('totp login requires and accepts code', async ({ page }) => {
  installMock(page, { requireTotp: true })
  await page.goto('/login')
  await page.getByPlaceholder('root').fill('root')
  await page.getByPlaceholder('至少 12 位').fill('correct horse battery staple')
  await page.getByRole('button', { name: '登录' }).click()

  await expect(page.getByRole('heading', { name: '两步验证' })).toBeVisible()
  await page.getByPlaceholder('000000').fill('123456')
  await page.getByRole('button', { name: '验证并进入' }).click()
  await expect(page.getByRole('heading', { name: '总览' })).toBeVisible()
})
