import { expect, test } from '@playwright/test'
import { installMock } from './mockApi'
import { login } from './helpers'

test('system tabs are accessible', async ({ page }) => {
  installMock(page)
  await login(page)
  await page.goto('/system')
  await expect(page.getByRole('heading', { name: '系统' })).toBeVisible()

  await page.getByText('调用方', { exact: true }).click()
  await expect(page.getByRole('button', { name: '新建调用方' })).toBeVisible()

  await page.getByText('管理员', { exact: true }).click()
  await expect(page.getByRole('button', { name: '新建管理员' })).toBeVisible()
})
