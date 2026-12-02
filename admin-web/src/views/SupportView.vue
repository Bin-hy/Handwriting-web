<script setup lang="ts">
import { ref } from 'vue'
import { NButton, NInput, NTag, useMessage } from 'naive-ui'
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { LicenseKey } from '@/types'

const message = useMessage()
const catalog = useCatalog()
const query = ref('')
const loading = ref(false)
const keys = ref<LicenseKey[]>([])
const searched = ref(false)

const statusType: Record<string, 'success' | 'warning' | 'default' | 'error'> = {
  active: 'success',
  exhausted: 'warning',
  expired: 'default',
  revoked: 'error',
}

async function search() {
  const productId = catalog.currentProduct?.id
  if (!productId) return
  if (!query.value.trim()) {
    message.warning('请输入密钥片段或订单号')
    return
  }
  loading.value = true
  searched.value = true
  try {
    const res = await api<{ keys: LicenseKey[] }>(
      `/support?product_id=${encodeURIComponent(productId)}&q=${encodeURIComponent(query.value.trim())}`,
    )
    keys.value = res.keys
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>客服查询</h1>
        <p>输入密钥前缀/后四位或订单号，快速定位问题。</p>
      </div>
    </div>

    <div class="panel">
      <div style="display: flex; gap: 8px">
        <n-input
          v-model:value="query"
          placeholder="如 HW-7K2M、1F3A、TA202612345"
          @keyup.enter="search"
        />
        <n-button type="primary" :loading="loading" @click="search">查询</n-button>
      </div>

      <div v-if="searched && keys.length === 0" class="empty">没有找到匹配的密钥。</div>
      <div v-for="k in keys" :key="k.id" class="result">
        <div>
          <div class="mono">{{ k.key_prefix }}…{{ k.key_last4 }}</div>
          <div class="muted" style="font-size: 11px; margin-top: 4px">
            批次 {{ k.batch_id.slice(-8) }} · 剩余 {{ k.remaining_uses === null ? '不限' : k.remaining_uses + ' 次' }}
          </div>
        </div>
        <n-tag size="small" :bordered="false" :type="statusType[k.status] || 'default'">{{ k.status }}</n-tag>
      </div>
    </div>
  </div>
</template>

<style scoped>
.result {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 4px;
  border-bottom: 1px dashed var(--border);
}
.result:last-child {
  border-bottom: none;
}
</style>
