import { expect, test } from '@playwright/test'
import { installMock } from './mockApi'
import { login } from './helpers'

test('import orders preview and commit', async ({ page }) => {
  installMock(page)
  await login(page)
  await page.goto('/orders')
  await page.getByRole('button', { name: '导入订单' }).click()
  await expect(page.getByRole('heading', { name: '导入订单 CSV' }).first()).toBeVisible()

  await page.locator('input[type="file"]').setInputFiles({
    name: 'orders.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('订单号,SKU\nTA-2001,pdf_1\n', 'utf-8'),
  })
  await page.getByRole('button', { name: '预览' }).click()
  await expect(page.locator('pre')).toContainText('"total": 2')

  await page.getByRole('button', { name: '确认导入' }).click()
  await expect(page.getByText('导入完成')).toBeVisible()
})
