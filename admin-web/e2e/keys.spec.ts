import { expect, test } from '@playwright/test'
import { installMock } from './mockApi'
import { login, reauth } from './helpers'

test('open key detail and revoke', async ({ page }) => {
  installMock(page)
  await login(page)
  await page.goto('/keys')
  await expect(page.getByText('HW7K2M…9F3A')).toBeVisible()
  await page.getByRole('button', { name: '详情' }).first().click()
  await expect(page.getByText('密钥详情').first()).toBeVisible()
  await page.getByRole('button', { name: '立即撤销' }).click()

  await reauth(page)
  await expect(page.getByText('已撤销').first()).toBeVisible()
})
