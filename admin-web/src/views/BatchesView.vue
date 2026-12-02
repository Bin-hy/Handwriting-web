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
  NTag,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import { useRouter } from 'vue-router'
import { api, download, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { KeyBatch, KeyTemplate, ListResponse, SKU } from '@/types'
import ReauthModal from '@/components/ReauthModal.vue'

const message = useMessage()
const router = useRouter()
const catalog = useCatalog()

const rows = ref<KeyBatch[]>([])
const templates = ref<KeyTemplate[]>([])
const skus = ref<SKU[]>([])
const loading = ref(false)

const showGenerate = ref(false)
const generating = ref(false)
const showResult = ref(false)
const result = ref<{ batch: KeyBatch; sample: string[]; total: number } | null>(null)

const showReauth = ref(false)
let pendingAction: (() => Promise<void>) | null = null

const form = reactive({
  template_id: '',
  sku_id: '',
  quantity: 100,
  note: '',
})

const templateName = (id: string) => templates.value.find((t) => t.id === id)?.name || id.slice(-6)
const skuName = (id: string) => skus.value.find((s) => s.id === id)?.code || id.slice(-6)

const statusType: Record<string, 'success' | 'info' | 'warning' | 'default' | 'error'> = {
  generated: 'info',
  uploaded: 'success',
  partial_sold: 'warning',
  sold_out: 'success',
  void: 'error',
}
const statusLabel: Record<string, string> = {
  generated: '已生成',
  uploaded: '已上传',
  partial_sold: '部分售出',
  sold_out: '已售罄',
  void: '已作废',
}

function requireReauth(action: () => Promise<void>) {
  pendingAction = action
  showReauth.value = true
}

async function onReauthSuccess() {
  const action = pendingAction
  pendingAction = null
  if (action) await action()
}

const columns: DataTableColumns<KeyBatch> = [
  { title: '批次', key: 'id', width: 200, render: (r) => h('span', { class: 'mono' }, r.id.slice(-10)) },
  { title: 'SKU', key: 'sku_id', width: 120, render: (r) => skuName(r.sku_id) },
  { title: '模板', key: 'template_id', width: 140, render: (r) => templateName(r.template_id) },
  { title: '数量', key: 'quantity', width: 80 },
  {
    title: '状态',
    key: 'status',
    width: 110,
    render: (r) =>
      h(NTag, { size: 'small', bordered: false, type: statusType[r.status] || 'default' }, {
        default: () => statusLabel[r.status] || r.status,
      }),
  },
  { title: '备注', key: 'note', ellipsis: { tooltip: true } },
  {
    title: '操作',
    key: 'actions',
    width: 190,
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
                  await download(`/key-batches/${r.id}/export`, `batch-${r.id}.csv`)
                  message.success('已开始下载')
                }),
            },
            { default: () => '导出卡密' },
          ),
          h(
            NButton,
            {
              text: true,
              size: 'small',
              onClick: () => router.push({ path: '/keys', query: { batch_id: r.id } }),
            },
            { default: () => '查看密钥' },
          ),
        ],
      }),
  },
]

async function load() {
  const productId = catalog.currentProduct?.id
  if (!productId) return
  loading.value = true
  try {
    const [batches, tpl, sku] = await Promise.all([
      api<ListResponse<KeyBatch>>(`/key-batches?product_id=${encodeURIComponent(productId)}&limit=100`),
      api<ListResponse<KeyTemplate>>(`/key-templates?product_id=${encodeURIComponent(productId)}`),
      api<ListResponse<SKU>>(`/products/${productId}/skus`),
    ])
    rows.value = batches.items
    templates.value = tpl.items
    skus.value = sku.items
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function openGenerate() {
  form.template_id = templates.value.find((t) => t.status === 'active')?.id || ''
  form.sku_id = skus.value.find((s) => s.status === 'active')?.id || ''
  form.quantity = 100
  form.note = ''
  showGenerate.value = true
}

async function submitGenerate() {
  if (!form.template_id || !form.sku_id) {
    message.warning('请选择模板与 SKU')
    return
  }
  if (form.quantity <= 0 || form.quantity > 10000) {
    message.warning('数量需在 1-10000')
    return
  }
  requireReauth(async () => {
    generating.value = true
    try {
      const res = await api<{ batch: KeyBatch; sample: string[]; total: number }>('/key-batches', {
        method: 'POST',
        body: JSON.stringify({
          product_id: catalog.currentProduct?.id,
          sku_id: form.sku_id,
          template_id: form.template_id,
          quantity: form.quantity,
          note: form.note,
        }),
      })
      showGenerate.value = false
      result.value = res
      showResult.value = true
      await load()
    } catch (err) {
      message.error(errorMessage(err))
    } finally {
      generating.value = false
    }
  })
}

async function downloadResult() {
  if (!result.value) return
  try {
    await download(`/key-batches/${result.value.batch.id}/export`, `batch-${result.value.batch.id}.csv`)
  } catch (err) {
    message.error(errorMessage(err))
  }
}

watch(() => catalog.currentProduct?.id, load, { immediate: true })
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>批次与卡密</h1>
        <p>批量生成密钥，导出 CSV 导入淘宝自动发货工具。</p>
      </div>
      <n-button type="primary" size="small" @click="openGenerate">生成批次</n-button>
    </div>

    <div class="panel">
      <n-data-table :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" :pagination="{ pageSize: 20 }" />
      <div v-if="!loading && rows.length === 0" class="empty">还没有批次，点击右上角生成。</div>
    </div>

    <n-modal v-model:show="showGenerate">
      <n-card title="生成密钥批次" :bordered="false" style="width: 520px">
        <n-form label-placement="left" label-width="82">
          <n-form-item label="模板">
            <n-select
              v-model:value="form.template_id"
              :options="templates.map((t) => ({ label: t.name, value: t.id }))"
              placeholder="选择额度模板"
            />
          </n-form-item>
          <n-form-item label="SKU">
            <n-select
              v-model:value="form.sku_id"
              :options="skus.map((s) => ({ label: `${s.code} · ${s.name}`, value: s.id }))"
              placeholder="选择 SKU"
            />
          </n-form-item>
          <n-form-item label="数量">
            <n-input-number v-model:value="form.quantity" :min="1" :max="10000" style="width: 100%" />
          </n-form-item>
          <n-form-item label="备注">
            <n-input v-model:value="form.note" placeholder="如：双十二 / 渠道 A" />
          </n-form-item>
        </n-form>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showGenerate = false">取消</n-button>
            <n-button type="primary" :loading="generating" @click="submitGenerate">生成</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <n-modal v-model:show="showResult">
      <n-card title="批次已生成" :bordered="false" style="width: 520px">
        <p class="muted" style="margin-top: 0">共生成 {{ result?.total }} 个密钥。明文仅在导出 CSV 时可见，请妥善保管。</p>
        <div class="sample">
          <div v-for="key in result?.sample || []" :key="key" class="mono">{{ key }}</div>
        </div>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showResult = false">稍后</n-button>
            <n-button type="primary" @click="downloadResult">导出 CSV</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <ReauthModal v-model:show="showReauth" @success="onReauthSuccess" />
  </div>
</template>

<style scoped>
.sample {
  display: grid;
  gap: 6px;
  max-height: 220px;
  overflow: auto;
  padding: 12px;
  background: var(--panel-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
}
</style>
