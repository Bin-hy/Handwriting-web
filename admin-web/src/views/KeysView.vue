<script setup lang="ts">
import { h, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  NButton,
  NDataTable,
  NDatePicker,
  NDescriptions,
  NDescriptionsItem,
  NDivider,
  NDrawer,
  NDrawerContent,
  NGrid,
  NGridItem,
  NInput,
  NInputNumber,
  NSelect,
  NSpace,
  NTag,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import dayjs from 'dayjs'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { LicenseKey, ListResponse } from '@/types'
import ReauthModal from '@/components/ReauthModal.vue'

const message = useMessage()
const route = useRoute()
const catalog = useCatalog()

const rows = ref<LicenseKey[]>([])
const loading = ref(false)
const total = ref(0)
const showDetail = ref(false)
const detail = ref<LicenseKey | null>(null)
const showReauth = ref(false)
let pendingAction: (() => Promise<void>) | null = null

const filters = reactive({
  status: '',
  sold: '',
  prefix: '',
  last4: '',
  batch_id: (route.query.batch_id as string) || '',
})

const statusOptions = [
  { label: '全部状态', value: '' },
  { label: '有效', value: 'active' },
  { label: '已用尽', value: 'exhausted' },
  { label: '已过期', value: 'expired' },
  { label: '已撤销', value: 'revoked' },
]

const soldOptions = [
  { label: '售出状态', value: '' },
  { label: '已售出', value: 'true' },
  { label: '未售出', value: 'false' },
]

const statusType: Record<string, 'success' | 'warning' | 'default' | 'error'> = {
  active: 'success',
  exhausted: 'warning',
  expired: 'default',
  revoked: 'error',
}
const statusLabel: Record<string, string> = {
  active: '有效',
  exhausted: '已用尽',
  expired: '已过期',
  revoked: '已撤销',
}

const revokeReason = ref('')
const extendDate = ref<number | null>(Date.now() + 30 * 86400000)
const addUses = ref(10)

function remainingText(k: LicenseKey) {
  return k.remaining_uses === null ? '不限' : `${k.remaining_uses} 次`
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

const columns: DataTableColumns<LicenseKey> = [
  {
    title: '密钥',
    key: 'key',
    width: 230,
    render: (r) => h('span', { class: 'mono' }, `${r.key_prefix}…${r.key_last4}`),
  },
  { title: '批次', key: 'batch_id', width: 130, render: (r) => h('span', { class: 'mono muted' }, r.batch_id.slice(-8)) },
  {
    title: '额度',
    key: 'remaining_uses',
    width: 100,
    render: (r) => remainingText(r),
  },
  {
    title: '到期',
    key: 'expires_at',
    width: 130,
    render: (r) => (r.expires_at ? dayjs(r.expires_at).format('YYYY-MM-DD') : '不过期'),
  },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (r) =>
      h(NTag, { size: 'small', bordered: false, type: statusType[r.status] || 'default' }, {
        default: () => statusLabel[r.status] || r.status,
      }),
  },
  {
    title: '售出',
    key: 'sold_at',
    width: 90,
    render: (r) =>
      r.sold_at
        ? h(NTag, { size: 'small', bordered: false, type: 'warning' }, { default: () => '已售' })
        : h('span', { class: 'muted' }, '未售'),
  },
  {
    title: '操作',
    key: 'actions',
    width: 100,
    render: (r) =>
      h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => openDetail(r) }, { default: () => '详情' }),
  },
]

async function load() {
  const productId = catalog.currentProduct?.id
  if (!productId) return
  loading.value = true
  try {
    const params = new URLSearchParams({ product_id: productId, limit: '100' })
    if (filters.status) params.set('status', filters.status)
    if (filters.sold) params.set('sold', filters.sold)
    if (filters.prefix.trim()) params.set('prefix', filters.prefix.trim())
    if (filters.last4.trim()) params.set('last4', filters.last4.trim())
    if (filters.batch_id) params.set('batch_id', filters.batch_id)
    const res = await api<ListResponse<LicenseKey>>(`/keys?${params.toString()}`)
    rows.value = res.items
    total.value = res.total || res.items.length
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

async function openDetail(k: LicenseKey) {
  try {
    detail.value = await api<LicenseKey>(`/keys/${k.id}`)
    revokeReason.value = ''
    extendDate.value = Date.now() + 30 * 86400000
    addUses.value = 10
    showDetail.value = true
  } catch (err) {
    message.error(errorMessage(err))
  }
}

async function refreshDetail() {
  if (!detail.value) return
  detail.value = await api<LicenseKey>(`/keys/${detail.value.id}`)
  await load()
}

function revoke() {
  if (!detail.value) return
  requireReauth(async () => {
    await api(`/keys/${detail.value!.id}/revoke`, {
      method: 'POST',
      body: JSON.stringify({ reason: revokeReason.value }),
    })
    message.success('已撤销')
    await refreshDetail()
  })
}

function extend() {
  if (!detail.value || !extendDate.value) return
  requireReauth(async () => {
    await api(`/keys/${detail.value!.id}/extend`, {
      method: 'POST',
      body: JSON.stringify({ expires_at: new Date(extendDate.value!).toISOString() }),
    })
    message.success('已延期')
    await refreshDetail()
  })
}

function add() {
  if (!detail.value || addUses.value <= 0) return
  requireReauth(async () => {
    await api(`/keys/${detail.value!.id}/add-uses`, {
      method: 'POST',
      body: JSON.stringify({ delta: addUses.value }),
    })
    message.success('已增加次数')
    await refreshDetail()
  })
}

watch(() => catalog.currentProduct?.id, load, { immediate: true })
watch(() => filters.status, load)
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>密钥</h1>
        <p>按前缀、后四位与状态检索；详情内可撤销、延期、加次。</p>
      </div>
      <div class="muted" style="font-size: 12px">共 {{ total }} 条</div>
    </div>

    <div class="toolbar">
      <n-select v-model:value="filters.status" :options="statusOptions" size="small" style="width: 130px" @update:value="load" />
      <n-select v-model:value="filters.sold" :options="soldOptions" size="small" style="width: 130px" @update:value="load" />
      <n-input v-model:value="filters.prefix" size="small" placeholder="密钥前缀" style="width: 160px" @keyup.enter="load" />
      <n-input v-model:value="filters.last4" size="small" placeholder="后四位" style="width: 120px" @keyup.enter="load" />
      <n-input v-model:value="filters.batch_id" size="small" placeholder="批次 ID" style="width: 220px" @keyup.enter="load" />
      <n-button size="small" @click="load">查询</n-button>
    </div>

    <div class="panel">
      <n-data-table
        :columns="columns"
        :data="rows"
        :loading="loading"
        :bordered="false"
        size="small"
        :pagination="{ pageSize: 20 }"
      />
      <div v-if="!loading && rows.length === 0" class="empty">没有匹配的密钥。</div>
    </div>

    <n-drawer v-model:show="showDetail" :width="480" placement="right">
      <n-drawer-content title="密钥详情" closable>
        <template v-if="detail">
          <div class="tag-row" style="margin-bottom: 12px">
            <n-tag :bordered="false" :type="statusType[detail.status] || 'default'">
              {{ statusLabel[detail.status] || detail.status }}
            </n-tag>
            <span class="mono">{{ detail.key_prefix }}…{{ detail.key_last4 }}</span>
          </div>

          <n-descriptions :column="2" size="small" label-placement="top">
            <n-descriptions-item label="剩余次数">{{ remainingText(detail) }}</n-descriptions-item>
            <n-descriptions-item label="到期">
              {{ detail.expires_at ? dayjs(detail.expires_at).format('YYYY-MM-DD HH:mm') : '不过期' }}
            </n-descriptions-item>
            <n-descriptions-item label="每日导出">{{ detail.daily_export_cap }} 次</n-descriptions-item>
            <n-descriptions-item label="每日页数">{{ detail.daily_page_cap }} 页</n-descriptions-item>
            <n-descriptions-item label="单任务页数">{{ detail.max_pages_per_job }} 页</n-descriptions-item>
            <n-descriptions-item label="批次">
              <span class="mono">{{ detail.batch_id.slice(-8) }}</span>
            </n-descriptions-item>
            <n-descriptions-item label="售出">
              <template v-if="detail.sold_at">
                {{ dayjs(detail.sold_at).format('YYYY-MM-DD HH:mm') }} ·
                {{ detail.sold_source === 'order' ? '订单' : '手工' }}
              </template>
              <span v-else class="muted">未售出</span>
            </n-descriptions-item>
          </n-descriptions>

          <n-divider>调整额度</n-divider>
          <n-grid :cols="2" :x-gap="8">
            <n-grid-item>
              <div class="muted" style="font-size: 11px; margin-bottom: 4px">延期到</div>
              <n-date-picker v-model:value="extendDate" type="date" size="small" style="width: 100%" />
              <n-button size="small" style="margin-top: 6px" @click="extend">延期</n-button>
            </n-grid-item>
            <n-grid-item>
              <div class="muted" style="font-size: 11px; margin-bottom: 4px">增加次数</div>
              <n-input-number v-model:value="addUses" :min="1" :max="10000" size="small" style="width: 100%" />
              <n-button size="small" style="margin-top: 6px" @click="add">加次</n-button>
            </n-grid-item>
          </n-grid>

          <n-divider>撤销</n-divider>
          <n-input v-model:value="revokeReason" size="small" placeholder="撤销原因（可选）" />
          <n-button size="small" type="error" style="margin-top: 6px" @click="revoke">立即撤销</n-button>
          <p class="muted" style="font-size: 11px; margin-top: 8px">
            撤销会立即阻止新的导出；已成功的 PDF 与任务记录保留。
          </p>
        </template>
      </n-drawer-content>
    </n-drawer>

    <ReauthModal v-model:show="showReauth" @success="onReauthSuccess" />
  </div>
</template>
