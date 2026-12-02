<script setup lang="ts">
import { h, reactive, ref, watch } from 'vue'
import {
  NButton,
  NCard,
  NDataTable,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NSelect,
  NSpace,
  NSwitch,
  NTabPane,
  NTabs,
  NTag,
  useDialog,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { Admin, Client, ListResponse, Product, SKU } from '@/types'
import ReauthModal from '@/components/ReauthModal.vue'

const message = useMessage()
const dialog = useDialog()
const catalog = useCatalog()

const products = ref<Product[]>([])
const skus = ref<SKU[]>([])
const clients = ref<Client[]>([])
const admins = ref<Admin[]>([])
const loading = ref(false)

const showProduct = ref(false)
const productForm = reactive({ code: '', name: '', key_prefix: '' })
const showSku = ref(false)
const skuForm = reactive({ code: '', name: '', price_cents: 500 })
const showClient = ref(false)
const clientName = ref('')
const showSecret = ref(false)
const newSecret = ref('')
const showAdmin = ref(false)
const adminForm = reactive({ username: '', password: '', role: 'operator' })

const showReauth = ref(false)
let pendingAction: (() => Promise<void>) | null = null

const settings = reactive({
  default_daily_export_cap: 20,
  default_daily_page_cap: 300,
  default_max_pages_per_job: 100,
  png_watermark: true,
  paid_pdf_watermark: false,
})

const productColumns: DataTableColumns<Product> = [
  { title: '名称', key: 'name' },
  { title: 'code', key: 'code', render: (r) => h('span', { class: 'mono' }, r.code) },
  { title: '前缀', key: 'key_prefix', render: (r) => h('span', { class: 'mono' }, r.key_prefix) },
  {
    title: '状态',
    key: 'status',
    render: (r) => h(NTag, { size: 'small', bordered: false, type: r.status === 'active' ? 'success' : 'default' }, { default: () => r.status }),
  },
]

const skuColumns: DataTableColumns<SKU> = [
  { title: 'code', key: 'code', render: (r) => h('span', { class: 'mono' }, r.code) },
  { title: '名称', key: 'name' },
  { title: '价格', key: 'price_cents', render: (r) => `¥${(r.price_cents / 100).toFixed(2)}` },
  { title: '状态', key: 'status' },
]

const clientColumns: DataTableColumns<Client> = [
  { title: '名称', key: 'name' },
  { title: 'client_id', key: 'client_id', render: (r) => h('span', { class: 'mono' }, r.client_id) },
  { title: '状态', key: 'status' },
  {
    title: '操作',
    key: 'actions',
    render: (r) =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(
            NButton,
            {
              text: true,
              type: 'primary',
              size: 'small',
              onClick: () =>
                requireReauth(async () => {
                  const res = await api<{ secret: string }>(`/clients/${r.id}/rotate`, { method: 'POST' })
                  newSecret.value = res.secret
                  showSecret.value = true
                }),
            },
            { default: () => '轮换密钥' },
          ),
          h(
            NButton,
            {
              text: true,
              size: 'small',
              onClick: async () => {
                await api(`/clients/${r.id}/status`, {
                  method: 'POST',
                  body: JSON.stringify({ status: r.status === 'active' ? 'disabled' : 'active' }),
                })
                await loadClients()
              },
            },
            { default: () => (r.status === 'active' ? '禁用' : '启用') },
          ),
        ],
      }),
  },
]

const adminColumns: DataTableColumns<Admin> = [
  { title: '用户名', key: 'username' },
  { title: '角色', key: 'role' },
  { title: '2FA', key: 'totp_enabled', render: (r) => (r.totp_enabled ? '已启用' : '未启用') },
  { title: '状态', key: 'status' },
  {
    title: '操作',
    key: 'actions',
    render: (r) =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(
            NButton,
            {
              text: true,
              type: 'warning',
              size: 'small',
              disabled: !r.totp_enabled,
              onClick: () => resetTOTP(r),
            },
            { default: () => '重置 2FA' },
          ),
          h(
            NButton,
            {
              text: true,
              type: 'error',
              size: 'small',
              disabled: r.status === 'disabled',
              onClick: () => disableAdmin(r),
            },
            { default: () => '禁用' },
          ),
        ],
      }),
  },
]

function requireReauth(action: () => Promise<void>) {
  pendingAction = action
  showReauth.value = true
}
async function onReauthSuccess() {
  const action = pendingAction
  pendingAction = null
  if (action) await action()
}

async function loadProducts() {
  const res = await api<ListResponse<Product>>('/products')
  products.value = res.items
  catalog.loaded = false
  await catalog.load()
}
async function loadSkus() {
  const id = catalog.currentProduct?.id
  if (!id) return
  const res = await api<ListResponse<SKU>>(`/products/${id}/skus`)
  skus.value = res.items
}
async function loadClients() {
  const id = catalog.currentProduct?.id
  if (!id) return
  const res = await api<ListResponse<Client>>(`/products/${id}/clients`)
  clients.value = res.items
}
async function loadAdmins() {
  const res = await api<ListResponse<Admin>>('/admins')
  admins.value = res.items
}
async function loadSettings() {
  const id = catalog.currentProduct?.id
  if (!id) return
  const res = await api<{ settings: Record<string, unknown> }>(`/settings?product_id=${id}`)
  const s = res.settings || {}
  settings.default_daily_export_cap = Number(s.default_daily_export_cap ?? settings.default_daily_export_cap)
  settings.default_daily_page_cap = Number(s.default_daily_page_cap ?? settings.default_daily_page_cap)
  settings.default_max_pages_per_job = Number(s.default_max_pages_per_job ?? settings.default_max_pages_per_job)
  settings.png_watermark = Boolean(s.png_watermark ?? settings.png_watermark)
  settings.paid_pdf_watermark = Boolean(s.paid_pdf_watermark ?? settings.paid_pdf_watermark)
}

async function loadAll() {
  loading.value = true
  try {
    await loadProducts()
    await Promise.all([loadSkus(), loadClients(), loadAdmins(), loadSettings()])
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

async function createProduct() {
  if (!productForm.code || !productForm.name || !productForm.key_prefix) {
    message.warning('请填写完整')
    return
  }
  try {
    await api('/products', { method: 'POST', body: JSON.stringify(productForm) })
    showProduct.value = false
    await loadAll()
    message.success('产品已创建')
  } catch (err) {
    message.error(errorMessage(err))
  }
}

async function createSku() {
  const id = catalog.currentProduct?.id
  if (!id) return
  try {
    await api(`/products/${id}/skus`, { method: 'POST', body: JSON.stringify(skuForm) })
    showSku.value = false
    await loadSkus()
    message.success('SKU 已创建')
  } catch (err) {
    message.error(errorMessage(err))
  }
}

function createClient() {
  requireReauth(async () => {
    const id = catalog.currentProduct?.id
    if (!id) return
    try {
      const res = await api<{ secret: string }>(`/products/${id}/clients`, {
        method: 'POST',
        body: JSON.stringify({ name: clientName.value }),
      })
      showClient.value = false
      newSecret.value = res.secret
      showSecret.value = true
      await loadClients()
    } catch (err) {
      message.error(errorMessage(err))
    }
  })
}

async function createAdmin() {
  try {
    await api('/admins', { method: 'POST', body: JSON.stringify(adminForm) })
    showAdmin.value = false
    await loadAdmins()
    message.success('管理员已创建')
  } catch (err) {
    message.error(errorMessage(err))
  }
}

function disableAdmin(a: Admin) {
  dialog.warning({
    title: '禁用管理员',
    content: `确认禁用 ${a.username}？`,
    positiveText: '禁用',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api(`/admins/${a.id}/status`, { method: 'POST', body: JSON.stringify({ status: 'disabled' }) })
        await loadAdmins()
      } catch (err) {
        message.error(errorMessage(err))
      }
    },
  })
}

function resetTOTP(a: Admin) {
  dialog.warning({
    title: '重置 2FA',
    content: `确认重置 ${a.username} 的两步验证？对方下次登录只需密码，需重新绑定。`,
    positiveText: '重置',
    negativeText: '取消',
    onPositiveClick: () => {
      requireReauth(async () => {
        try {
          await api(`/admins/${a.id}/reset-totp`, { method: 'POST' })
          message.success('已重置 2FA')
          await loadAdmins()
        } catch (err) {
          message.error(errorMessage(err))
        }
      })
    },
  })
}

async function saveSettings() {
  const id = catalog.currentProduct?.id
  if (!id) return
  try {
    await api(`/settings?product_id=${id}`, {
      method: 'PUT',
      body: JSON.stringify({
        settings: {
          default_daily_export_cap: settings.default_daily_export_cap,
          default_daily_page_cap: settings.default_daily_page_cap,
          default_max_pages_per_job: settings.default_max_pages_per_job,
          png_watermark: settings.png_watermark,
          paid_pdf_watermark: settings.paid_pdf_watermark,
        },
      }),
    })
    message.success('设置已保存')
  } catch (err) {
    message.error(errorMessage(err))
  }
}

watch(() => catalog.currentProduct?.id, loadClients, { immediate: false })
loadAll()
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>系统</h1>
        <p>产品、SKU、调用方、管理员与默认设置。</p>
      </div>
    </div>

    <n-tabs type="line" animated>
      <n-tab-pane name="products" tab="产品与 SKU">
        <div class="panel">
          <div class="toolbar">
            <n-button size="small" @click="showProduct = true">新建产品</n-button>
            <n-button size="small" @click="showSku = true">新建 SKU</n-button>
            <div class="spacer" />
            <span class="muted" style="font-size: 12px">当前：{{ catalog.currentProduct?.name }}</span>
          </div>
          <n-data-table :columns="productColumns" :data="products" :loading="loading" :bordered="false" size="small" />
          <h4 style="margin: 18px 0 8px; font-size: 12px">当前产品的 SKU</h4>
          <n-data-table :columns="skuColumns" :data="skus" :bordered="false" size="small" />
        </div>
      </n-tab-pane>

      <n-tab-pane name="clients" tab="调用方">
        <div class="panel">
          <div class="toolbar">
            <n-button size="small" @click="showClient = true">新建调用方</n-button>
          </div>
          <n-data-table :columns="clientColumns" :data="clients" :bordered="false" size="small" />
          <p class="muted" style="font-size: 11px; margin-top: 10px">
            secret 只在创建/轮换时显示一次；手写业务后端使用 client_id + secret 调用授权 gRPC。
          </p>
        </div>
      </n-tab-pane>

      <n-tab-pane name="admins" tab="管理员">
        <div class="panel">
          <div class="toolbar">
            <n-button size="small" @click="showAdmin = true">新建管理员</n-button>
          </div>
          <n-data-table :columns="adminColumns" :data="admins" :bordered="false" size="small" />
        </div>
      </n-tab-pane>

      <n-tab-pane name="settings" tab="设置">
        <div class="panel" style="max-width: 560px">
          <n-form label-placement="left" label-width="150">
            <n-form-item label="默认每日导出">
              <n-input-number v-model:value="settings.default_daily_export_cap" :min="1" style="width: 100%" />
            </n-form-item>
            <n-form-item label="默认每日页数">
              <n-input-number v-model:value="settings.default_daily_page_cap" :min="1" style="width: 100%" />
            </n-form-item>
            <n-form-item label="默认单任务页数">
              <n-input-number v-model:value="settings.default_max_pages_per_job" :min="1" style="width: 100%" />
            </n-form-item>
            <n-form-item label="免费 PNG 水印">
              <n-switch v-model:value="settings.png_watermark" />
            </n-form-item>
            <n-form-item label="付费 PDF 水印">
              <n-switch v-model:value="settings.paid_pdf_watermark" />
            </n-form-item>
          </n-form>
          <n-button type="primary" size="small" @click="saveSettings">保存设置</n-button>
        </div>
      </n-tab-pane>
    </n-tabs>

    <n-modal v-model:show="showProduct">
      <n-card title="新建产品" :bordered="false" style="width: 460px">
        <n-form label-placement="left" label-width="90">
          <n-form-item label="code"><n-input v-model:value="productForm.code" placeholder="handwriting" /></n-form-item>
          <n-form-item label="名称"><n-input v-model:value="productForm.name" placeholder="手写模拟器" /></n-form-item>
          <n-form-item label="密钥前缀"><n-input v-model:value="productForm.key_prefix" placeholder="HW" maxlength="4" /></n-form-item>
        </n-form>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showProduct = false">取消</n-button>
            <n-button type="primary" @click="createProduct">创建</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <n-modal v-model:show="showSku">
      <n-card title="新建 SKU" :bordered="false" style="width: 460px">
        <n-form label-placement="left" label-width="90">
          <n-form-item label="code"><n-input v-model:value="skuForm.code" placeholder="pdf_1" /></n-form-item>
          <n-form-item label="名称"><n-input v-model:value="skuForm.name" placeholder="单次 PDF" /></n-form-item>
          <n-form-item label="价格（分）"><n-input-number v-model:value="skuForm.price_cents" :min="0" style="width: 100%" /></n-form-item>
        </n-form>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showSku = false">取消</n-button>
            <n-button type="primary" @click="createSku">创建</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <n-modal v-model:show="showClient">
      <n-card title="新建调用方" :bordered="false" style="width: 460px">
        <n-input v-model:value="clientName" placeholder="如 handwriting-api" />
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showClient = false">取消</n-button>
            <n-button type="primary" @click="createClient">创建</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <n-modal v-model:show="showSecret">
      <n-card title="Secret 仅显示一次" :bordered="false" style="width: 560px">
        <p class="muted" style="margin-top: 0; font-size: 12px">请立即保存到部署配置，关闭后无法再次查看。</p>
        <n-input :value="newSecret" readonly type="textarea" :rows="3" class="mono" />
        <template #footer>
          <div style="display: flex; justify-content: flex-end">
            <n-button type="primary" @click="showSecret = false">我已保存</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <n-modal v-model:show="showAdmin">
      <n-card title="新建管理员" :bordered="false" style="width: 460px">
        <n-form label-placement="left" label-width="90">
          <n-form-item label="用户名"><n-input v-model:value="adminForm.username" /></n-form-item>
          <n-form-item label="密码"><n-input v-model:value="adminForm.password" type="password" show-password-on="click" placeholder="至少 12 位" /></n-form-item>
          <n-form-item label="角色">
            <n-select
              v-model:value="adminForm.role"
              :options="[
                { label: '运营', value: 'operator' },
                { label: '客服', value: 'support' },
                { label: '审计员', value: 'auditor' },
                { label: '超级管理员', value: 'super_admin' },
              ]"
            />
          </n-form-item>
        </n-form>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showAdmin = false">取消</n-button>
            <n-button type="primary" @click="createAdmin">创建</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <ReauthModal v-model:show="showReauth" @success="onReauthSuccess" />
  </div>
</template>
