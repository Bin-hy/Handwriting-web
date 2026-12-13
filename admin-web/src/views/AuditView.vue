<script setup lang="ts">
import { h, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NInput,
  NTag,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import dayjs from 'dayjs'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { AuditLog, ListResponse } from '@/types'

const message = useMessage()
const catalog = useCatalog()
const route = useRoute()
const rows = ref<AuditLog[]>([])
const loading = ref(false)
const showDetail = ref(false)
const detail = ref<AuditLog | null>(null)
const targetId = ref(typeof route.query.target_id === 'string' ? route.query.target_id : '')

const columns: DataTableColumns<AuditLog> = [
  { title: '动作', key: 'action', width: 190, render: (r) => h('span', { class: 'mono' }, r.action) },
  { title: '对象', key: 'target', width: 160, render: (r) => `${r.target_type} · ${r.target_id.slice(-8)}` },
  {
    title: '操作人',
    key: 'actor',
    width: 130,
    render: (r) => h(NTag, { size: 'small', bordered: false }, { default: () => `${r.actor_type}:${r.actor_id.slice(-6)}` }),
  },
  { title: 'IP', key: 'ip', width: 130 },
  { title: '时间', key: 'created_at', width: 150, render: (r) => dayjs(r.created_at).format('MM-DD HH:mm:ss') },
  {
    title: '操作',
    key: 'actions',
    width: 80,
    render: (r) =>
      h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => openDetail(r) }, { default: () => '详情' }),
  },
]

async function load() {
  const target = targetId.value.trim()
  const productId = catalog.currentProduct?.id ?? ''
  if (!target && !productId) return
  const params = new URLSearchParams({ limit: '100' })
  if (target) params.set('target_id', target)
  else params.set('product_id', productId)
  loading.value = true
  try {
    const res = await api<ListResponse<AuditLog>>(`/audit?${params.toString()}`)
    rows.value = res.items
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function openDetail(row: AuditLog) {
  detail.value = row
  showDetail.value = true
}

watch(() => catalog.currentProduct?.id, load, { immediate: true })
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>核销与审计</h1>
        <p>管理员操作与敏感变更的完整记录；也可按对象 ID（如字体 ID）直接检索。</p>
      </div>
    </div>
    <div class="toolbar">
      <n-input
        v-model:value="targetId"
        size="small"
        clearable
        placeholder="按对象 ID 查（如字体 ID）"
        style="width: 260px"
        @keyup.enter="load"
      />
      <n-button size="small" @click="load">查询</n-button>
      <div class="spacer" />
      <span class="muted" style="font-size: 12px">
        {{ targetId.trim() ? `对象：${targetId.trim()}` : '按当前产品筛选' }}
      </span>
    </div>
    <div class="panel">
      <n-data-table :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" :pagination="{ pageSize: 20 }" />
      <div v-if="!loading && rows.length === 0" class="empty">暂无审计记录。</div>
    </div>

    <n-drawer v-model:show="showDetail" :width="520" placement="right">
      <n-drawer-content title="审计详情" closable>
        <template v-if="detail">
          <p class="mono" style="margin-top: 0">{{ detail.action }}</p>
          <div class="muted" style="font-size: 12px; margin-bottom: 12px">
            {{ detail.actor_type }} · {{ detail.actor_id }} · {{ dayjs(detail.created_at).format('YYYY-MM-DD HH:mm:ss') }}
          </div>
          <h4>变更前</h4>
          <pre>{{ JSON.stringify(detail.before ?? null, null, 2) }}</pre>
          <h4>变更后</h4>
          <pre>{{ JSON.stringify(detail.after ?? null, null, 2) }}</pre>
        </template>
      </n-drawer-content>
    </n-drawer>
  </div>
</template>

<style scoped>
pre {
  background: var(--panel-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 10px;
  font-size: 11px;
  max-height: 220px;
  overflow: auto;
}
h4 {
  margin: 14px 0 6px;
  font-size: 12px;
}
</style>
