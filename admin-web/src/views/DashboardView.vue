<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NButton, NTag, useMessage } from 'naive-ui'
import dayjs from 'dayjs'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { AuditLog, ListResponse } from '@/types'

const router = useRouter()
const catalog = useCatalog()
const message = useMessage()

const loading = ref(false)
const data = ref<{
  keys: Record<string, number>
  total_keys: number
  today: { success: number; failed: number; success_rate: number }
  card_pool: { available: number }
} | null>(null)
const logs = ref<AuditLog[]>([])
const stats = ref<{
  queue: { jobs: number; results: number; pending_jobs: number }
  workers: Array<{ name: string; last_seen: string; age_seconds: number; ttl_seconds: number }>
} | null>(null)

const statusMeta: Record<string, { label: string; type: 'success' | 'warning' | 'error' | 'default' | 'info' }> = {
  active: { label: '有效', type: 'success' },
  exhausted: { label: '已用尽', type: 'warning' },
  expired: { label: '已过期', type: 'default' },
  revoked: { label: '已撤销', type: 'error' },
}

const statusRows = computed(() => {
  const counts = data.value?.keys || {}
  const total = Math.max(1, data.value?.total_keys || 1)
  return Object.entries(statusMeta).map(([key, meta]) => ({
    key,
    ...meta,
    count: counts[key] || 0,
    percent: Math.round(((counts[key] || 0) / total) * 100),
  }))
})

async function load() {
  const productId = catalog.currentProduct?.id
  if (!productId) return
  loading.value = true
  try {
    const [dash, audit, st] = await Promise.all([
      api(`/dashboard?product_id=${encodeURIComponent(productId)}`),
      api<ListResponse<AuditLog>>(`/audit?product_id=${encodeURIComponent(productId)}&limit=6`),
      api(`/stats?product_id=${encodeURIComponent(productId)}`),
    ])
    data.value = dash as typeof data.value
    logs.value = audit.items
    stats.value = st as typeof stats.value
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
        <h1>总览</h1>
        <p>今日签发、核销与卡密库存，一眼看清。</p>
      </div>
      <div class="toolbar" style="margin: 0">
        <n-button size="small" @click="router.push('/batches')">生成密钥</n-button>
        <n-button size="small" type="primary" @click="router.push('/card-pool')">导出卡密</n-button>
      </div>
    </div>

    <div class="kpi-grid">
      <div class="kpi">
        <div class="label">密钥总量</div>
        <div class="value">{{ data?.total_keys ?? '—' }}</div>
        <div class="hint">当前产品全部批次</div>
      </div>
      <div class="kpi">
        <div class="label">可用密钥</div>
        <div class="value">{{ data?.card_pool?.available ?? '—' }}</div>
        <div class="hint">状态为有效</div>
      </div>
      <div class="kpi">
        <div class="label">今日成功导出</div>
        <div class="value">{{ data?.today?.success ?? '—' }}</div>
        <div class="hint">失败 {{ data?.today?.failed ?? 0 }} 次</div>
      </div>
      <div class="kpi">
        <div class="label">PDF 成功率</div>
        <div class="value">{{ data ? Math.round(data.today.success_rate * 1000) / 10 : '—' }}%</div>
        <div class="hint">按今日核销任务统计</div>
      </div>
    </div>

    <div class="split" style="margin-top: 12px">
      <div class="panel">
        <h3 class="section-title">密钥状态分布</h3>
        <div v-for="row in statusRows" :key="row.key" class="stat-line">
          <div class="tag-row">
            <n-tag size="small" :bordered="false" :type="row.type">{{ row.label }}</n-tag>
            <span class="muted mono">{{ row.count }}</span>
          </div>
          <div style="width: 45%">
            <div class="bar"><span :style="{ width: row.percent + '%' }" /></div>
          </div>
        </div>
      </div>

      <div class="panel">
        <h3 class="section-title">快捷入口</h3>
        <div class="quick">
          <button @click="router.push('/templates')">
            <strong>模板</strong>
            <span>配置一次性 / 限次 / 限时额度</span>
          </button>
          <button @click="router.push('/batches')">
            <strong>批次</strong>
            <span>批量生成密钥并导出卡密</span>
          </button>
          <button @click="router.push('/orders')">
            <strong>订单</strong>
            <span>导入淘宝订单并对账退款</span>
          </button>
          <button @click="router.push('/support')">
            <strong>客服查询</strong>
            <span>按密钥片段快速定位</span>
          </button>
        </div>
      </div>
    </div>

    <div class="panel" style="margin-top: 12px">
      <div style="display: flex; align-items: center; justify-content: space-between">
        <h3 class="section-title" style="margin: 0">队列与 Worker</h3>
        <n-tag size="small" :bordered="false" :type="(stats?.queue.pending_jobs || 0) > 50 ? 'warning' : 'success'">
          {{ (stats?.queue.pending_jobs || 0) > 50 ? '积压' : '正常' }}
        </n-tag>
      </div>
      <div class="stat-line"><span>渲染队列</span><span class="mono">{{ stats?.queue.jobs ?? 0 }}</span></div>
      <div class="stat-line"><span>结果流</span><span class="mono">{{ stats?.queue.results ?? 0 }}</span></div>
      <div class="stat-line"><span>待处理消息</span><span class="mono">{{ stats?.queue.pending_jobs ?? 0 }}</span></div>
      <div v-for="worker in stats?.workers || []" :key="worker.name" class="stat-line">
        <span class="mono">{{ worker.name }}</span>
        <span class="muted">{{ worker.age_seconds }} 秒前</span>
      </div>
      <div v-if="(stats?.workers || []).length === 0" class="empty" style="padding: 12px 0">
        暂无 Worker 心跳
      </div>
    </div>

    <div class="panel" style="margin-top: 12px">
      <div style="display: flex; align-items: center; justify-content: space-between">
        <h3 class="section-title" style="margin: 0">最近操作</h3>
        <n-button text size="small" @click="router.push('/audit')">查看全部</n-button>
      </div>
      <div v-if="logs.length === 0" class="empty">暂无操作记录</div>
      <div v-for="log in logs" :key="log.id" class="stat-line">
        <div class="tag-row">
          <span class="mono">{{ log.action }}</span>
          <span class="muted">{{ log.target_type }}</span>
        </div>
        <span class="muted">{{ dayjs(log.created_at).format('MM-DD HH:mm') }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.quick {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

.quick button {
  text-align: left;
  border: 1px solid var(--border);
  background: var(--panel-soft);
  border-radius: 10px;
  padding: 12px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
  color: var(--text);
}

.quick button:hover {
  border-color: var(--accent);
}

.quick strong {
  font-size: 12px;
}

.quick span {
  font-size: 11px;
  color: var(--muted);
}
</style>
