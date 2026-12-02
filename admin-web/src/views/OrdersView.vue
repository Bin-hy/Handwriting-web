<script setup lang="ts">
import { h, reactive, ref, watch } from 'vue'
import {
  NButton,
  NCard,
  NDataTable,
  NInput,
  NModal,
  NSpace,
  NTag,
  useDialog,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import dayjs from 'dayjs'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { ListResponse, Order } from '@/types'

const message = useMessage()
const dialog = useDialog()
const catalog = useCatalog()

const rows = ref<Order[]>([])
const loading = ref(false)

const showImport = ref(false)
const file = ref<File | null>(null)
const preview = ref<Record<string, unknown> | null>(null)
const importing = ref(false)

const showBind = ref(false)
const bindOrder = ref<Order | null>(null)
const bindKey = ref('')

const statusType: Record<string, 'success' | 'warning' | 'default' | 'error'> = {
  paid: 'success',
  pending: 'warning',
  refunded: 'error',
  closed: 'default',
}
const statusLabel: Record<string, string> = {
  paid: '已付款',
  pending: '待支付',
  refunded: '已退款',
  closed: '已关闭',
}

const columns: DataTableColumns<Order> = [
  { title: '订单号', key: 'order_no', width: 180, render: (r) => h('span', { class: 'mono' }, r.order_no) },
  { title: '金额', key: 'amount_cents', width: 90, render: (r) => `¥${(r.amount_cents / 100).toFixed(2)}` },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (r) =>
      h(NTag, { size: 'small', bordered: false, type: statusType[r.status] || 'default' }, {
        default: () => statusLabel[r.status] || r.status,
      }),
  },
  { title: '绑定密钥', key: 'key_id', width: 130, render: (r) => (r.key_id ? h('span', { class: 'mono muted' }, r.key_id.slice(-8)) : '—') },
  { title: '买家备注', key: 'buyer_note', ellipsis: { tooltip: true } },
  { title: '时间', key: 'created_at', width: 130, render: (r) => dayjs(r.created_at).format('MM-DD HH:mm') },
  {
    title: '操作',
    key: 'actions',
    width: 160,
    render: (r) =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => openBind(r) }, { default: () => '绑定' }),
          h(
            NButton,
            {
              text: true,
              size: 'small',
              disabled: r.status === 'refunded',
              onClick: () => confirmRefund(r),
            },
            { default: () => '退款' },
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
    const res = await api<ListResponse<Order>>(`/orders?product_id=${encodeURIComponent(productId)}&limit=100`)
    rows.value = res.items
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  file.value = input.files?.[0] || null
  preview.value = null
}

async function doImport(commit: boolean) {
  if (!file.value) {
    message.warning('请选择 CSV 文件')
    return
  }
  const productId = catalog.currentProduct?.id
  if (!productId) return
  importing.value = true
  try {
    const form = new FormData()
    form.append('file', file.value)
    const res = await api<Record<string, unknown>>(
      `/orders/import?product_id=${encodeURIComponent(productId)}&commit=${commit}`,
      { method: 'POST', body: form },
    )
    preview.value = res
    if (commit) {
      message.success('导入完成')
      await load()
    }
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    importing.value = false
  }
}

function confirmRefund(order: Order) {
  dialog.warning({
    title: '确认退款',
    content: `订单 ${order.order_no} 将标记为已退款，未使用的绑定密钥会自动撤销。`,
    positiveText: '确认退款',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        const res = await api<{ auto_revoked: boolean; manual: boolean }>(`/orders/${order.id}/refund`, { method: 'POST' })
        message.success(res.auto_revoked ? '已退款并撤销密钥' : res.manual ? '已退款，密钥需人工处理' : '已退款')
        await load()
      } catch (err) {
        message.error(errorMessage(err))
      }
    },
  })
}

function openBind(order: Order) {
  bindOrder.value = order
  bindKey.value = ''
  showBind.value = true
}

async function submitBind() {
  if (!bindOrder.value || !bindKey.value.trim()) return
  try {
    await api(`/orders/${bindOrder.value.id}/bind`, {
      method: 'POST',
      body: JSON.stringify({ key: bindKey.value.trim() }),
    })
    showBind.value = false
    message.success('已绑定')
    await load()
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
        <h1>订单对账</h1>
        <p>导入淘宝订单 CSV，绑定密钥并在退款时自动撤销。</p>
      </div>
      <n-button type="primary" size="small" @click="showImport = true">导入订单</n-button>
    </div>

    <div class="panel">
      <n-data-table :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" :pagination="{ pageSize: 20 }" />
      <div v-if="!loading && rows.length === 0" class="empty">还没有订单，先导入 CSV。</div>
    </div>

    <n-modal v-model:show="showImport">
      <n-card title="导入订单 CSV" :bordered="false" style="width: 560px">
        <p class="muted" style="margin-top: 0; font-size: 12px">
          支持 UTF-8 / GBK。列：订单号、SKU、金额、支付时间、状态、密钥、买家备注。
        </p>
        <input type="file" accept=".csv,text/csv" @change="onFile" />
        <div v-if="preview" class="preview">
          <pre>{{ JSON.stringify(preview, null, 2) }}</pre>
        </div>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showImport = false">关闭</n-button>
            <n-button :loading="importing" @click="doImport(false)">预览</n-button>
            <n-button type="primary" :loading="importing" @click="doImport(true)">确认导入</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <n-modal v-model:show="showBind">
      <n-card title="绑定密钥" :bordered="false" style="width: 460px">
        <p class="muted" style="margin-top: 0; font-size: 12px">订单 {{ bindOrder?.order_no }}</p>
        <n-input v-model:value="bindKey" placeholder="输入完整密钥，如 HW-XXXX-XXXX-XXXX-XXXX" />
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showBind = false">取消</n-button>
            <n-button type="primary" @click="submitBind">绑定</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>
  </div>
</template>

<style scoped>
.preview {
  margin-top: 12px;
  max-height: 260px;
  overflow: auto;
  background: var(--panel-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 10px;
}

.preview pre {
  margin: 0;
  font-size: 11px;
  font-family: 'SF Mono', ui-monospace, monospace;
}
</style>
