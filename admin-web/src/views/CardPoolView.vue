<script setup lang="ts">
import { h, ref, watch } from 'vue'
import {
  NButton,
  NCard,
  NDataTable,
  NInputNumber,
  NModal,
  NSpace,
  NTag,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { CardPoolRow } from '@/types'
import ReauthModal from '@/components/ReauthModal.vue'

const message = useMessage()
const catalog = useCatalog()
const rows = ref<CardPoolRow[]>([])
const loading = ref(false)

const showAdjust = ref(false)
const adjustMode = ref<'sold' | 'unsold'>('sold')
const adjustBatch = ref<CardPoolRow | null>(null)
const adjustCount = ref(1)
const showReauth = ref(false)
let pendingAction: (() => Promise<void>) | null = null

const inventoryLabel: Record<string, string> = {
  generated: '已生成',
  uploaded: '已上传',
  partial_sold: '部分售出',
  sold_out: '已售罄',
  void: '已作废',
}
const inventoryType: Record<string, 'success' | 'info' | 'warning' | 'default' | 'error'> = {
  generated: 'info',
  uploaded: 'success',
  partial_sold: 'warning',
  sold_out: 'success',
  void: 'error',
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

function openAdjust(row: CardPoolRow, mode: 'sold' | 'unsold') {
  adjustBatch.value = row
  adjustMode.value = mode
  adjustCount.value = 1
  showAdjust.value = true
}

async function submitAdjust() {
  if (!adjustBatch.value || adjustCount.value <= 0) {
    message.warning('请输入正整数')
    return
  }
  requireReauth(async () => {
    try {
      const res = await api<{ marked: number }>(`/card-pool/${adjustBatch.value!.batch.id}/${adjustMode.value}`, {
        method: 'POST',
        body: JSON.stringify({ count: adjustCount.value }),
      })
      showAdjust.value = false
      message.success(adjustMode.value === 'sold' ? `已标记 ${res.marked} 个售出` : `已撤销 ${res.marked} 个售出标记`)
      await load()
    } catch (err) {
      message.error(errorMessage(err))
    }
  })
}

async function markUploaded(row: CardPoolRow) {
  try {
    await api(`/card-pool/${row.batch.id}/mark-uploaded`, { method: 'POST' })
    message.success('已标记为已上传')
    await load()
  } catch (err) {
    message.error(errorMessage(err))
  }
}

const columns: DataTableColumns<CardPoolRow> = [
  { title: '批次', key: 'batch', width: 130, render: (r) => h('span', { class: 'mono' }, r.batch.id.slice(-8)) },
  {
    title: '状态',
    key: 'inventory_status',
    width: 100,
    render: (r) =>
      h(NTag, { size: 'small', bordered: false, type: inventoryType[r.inventory_status] || 'default' }, {
        default: () => inventoryLabel[r.inventory_status] || r.inventory_status,
      }),
  },
  { title: '总量', key: 'total', width: 70 },
  { title: '可售', key: 'available', width: 70 },
  { title: '已售', key: 'sold', width: 70 },
  { title: '手工售', key: 'manual_sold', width: 80 },
  { title: '用尽', key: 'exhausted', width: 70 },
  { title: '撤销', key: 'revoked', width: 70 },
  { title: '过期', key: 'expired', width: 70 },
  {
    title: '库存',
    key: 'bar',
    render: (r) => {
      const pct = r.total > 0 ? Math.round((r.available / r.total) * 100) : 0
      return h('div', { class: 'bar', style: 'width: 110px' }, [h('span', { style: `width:${pct}%` })])
    },
  },
  {
    title: '操作',
    key: 'actions',
    width: 250,
    render: (r) =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => openAdjust(r, 'sold') }, { default: () => '回填售出' }),
          h(NButton, { text: true, size: 'small', onClick: () => openAdjust(r, 'unsold') }, { default: () => '撤销售出' }),
          h(
            NButton,
            {
              text: true,
              size: 'small',
              disabled: r.batch.status === 'uploaded' || r.batch.status === 'sold_out',
              onClick: () => markUploaded(r),
            },
            { default: () => '标记已上传' },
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
    const res = await api<{ items: CardPoolRow[] }>(`/card-pool?product_id=${encodeURIComponent(productId)}`)
    rows.value = res.items
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

watch(() => catalog.currentProduct?.id, load, { immediate: true })
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>卡密池</h1>
        <p>按批次查看库存；售出只影响库存，不影响买家导出。</p>
      </div>
    </div>
    <div class="panel">
      <n-data-table :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" :scroll-x="1100" />
      <div v-if="!loading && rows.length === 0" class="empty">还没有卡密批次。</div>
    </div>

    <n-modal v-model:show="showAdjust">
      <n-card :title="adjustMode === 'sold' ? '回填售出数量' : '撤销售出标记'" :bordered="false" style="width: 440px">
        <p class="muted" style="margin-top: 0; font-size: 12px">
          批次 {{ adjustBatch?.batch.id.slice(-8) }} · 当前可售 {{ adjustBatch?.available }} · 手工售出 {{ adjustBatch?.manual_sold }}
        </p>
        <n-input-number v-model:value="adjustCount" :min="1" :max="100000" style="width: 100%" />
        <p class="muted" style="font-size: 11px; margin-top: 8px">
          {{ adjustMode === 'sold'
            ? '按创建时间最早优先标记；数量超过可售会整体拒绝。'
            : '只撤销手工售出且未绑定订单的密钥；订单绑定的售出不可撤销。' }}
        </p>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showAdjust = false">取消</n-button>
            <n-button type="primary" @click="submitAdjust">确认</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>

    <ReauthModal v-model:show="showReauth" @success="onReauthSuccess" />
  </div>
</template>
