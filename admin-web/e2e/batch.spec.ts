import { expect, test } from '@playwright/test'
import { installMock } from './mockApi'
import { login, reauth } from './helpers'

test('create template', async ({ page }) => {
  installMock(page)
  await login(page)
  await page.goto('/templates')
  await page.getByRole('button', { name: '新建模板' }).click()
  await expect(page.getByRole('heading', { name: '新建模板' }).first()).toBeVisible()
  await page.getByPlaceholder('如：单次导出 / 7 天体验').fill('测试模板')
  await page.getByRole('button', { name: '保存' }).click()
  await expect(page.getByText('测试模板')).toBeVisible()
})

test('generate batch with reauth', async ({ page }) => {
  installMock(page)
  await login(page)
  await page.goto('/batches')
  await page.getByRole('button', { name: '生成批次' }).click()
  await expect(page.getByRole('heading', { name: '生成密钥批次' }).first()).toBeVisible()
  await page.getByRole('button', { name: '生成', exact: true }).click()

  await reauth(page)
  await expect(page.getByText('批次已生成')).toBeVisible()
  await expect(page.getByText('HW-AAAA-BBBB-CCCC-DDDD')).toBeVisible()
})
