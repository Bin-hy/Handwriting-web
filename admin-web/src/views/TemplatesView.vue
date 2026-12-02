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
import { api, errorMessage } from '@/api/http'
import { useCatalog } from '@/stores/catalog'
import type { KeyTemplate, ListResponse } from '@/types'

const message = useMessage()
const catalog = useCatalog()

const rows = ref<KeyTemplate[]>([])
const loading = ref(false)
const showModal = ref(false)
const editing = ref(false)

const quotaOptions = [
  { label: '一次性', value: 'one_time' },
  { label: '限次', value: 'limited_uses' },
  { label: '限时', value: 'limited_time' },
  { label: '组合（限时 + 限次）', value: 'combo' },
]

const form = reactive({
  id: '',
  name: '',
  quota_kind: 'one_time',
  validity_days: 7,
  max_uses: 10,
  daily_export_cap: 20,
  daily_page_cap: 300,
  max_pages_per_job: 100,
  status: 'active',
})

function quotaLabel(kind: string) {
  return quotaOptions.find((x) => x.value === kind)?.label || kind
}

function limitText(t: KeyTemplate) {
  if (t.quota_kind === 'one_time') return '1 次'
  if (t.quota_kind === 'limited_uses') return `${t.max_uses ?? '-'} 次`
  if (t.quota_kind === 'limited_time') return `${t.validity_days ?? '-'} 天`
  return `${t.validity_days ?? '-'} 天 / ${t.max_uses ?? '-'} 次`
}

function payload(t: KeyTemplate, status: string) {
  return {
    product_id: t.product_id,
    name: t.name,
    quota_kind: t.quota_kind,
    validity_days: t.validity_days ?? null,
    max_uses: t.max_uses ?? null,
    daily_export_cap: t.daily_export_cap,
    daily_page_cap: t.daily_page_cap,
    max_pages_per_job: t.max_pages_per_job,
    status,
  }
}

const columns: DataTableColumns<KeyTemplate> = [
  { title: '模板', key: 'name', width: 160 },
  { title: '额度', key: 'quota_kind', width: 120, render: (r) => quotaLabel(r.quota_kind) },
  { title: '限制', key: 'limit', width: 140, render: (r) => limitText(r) },
  {
    title: '每日上限',
    key: 'caps',
    render: (r) => `${r.daily_export_cap} 次 / ${r.daily_page_cap} 页`,
  },
  { title: '单任务页数', key: 'max_pages_per_job', width: 100 },
  {
    title: '状态',
    key: 'status',
    width: 90,
    render: (r) =>
      h(NTag, { size: 'small', bordered: false, type: r.status === 'active' ? 'success' : 'default' }, {
        default: () => (r.status === 'active' ? '启用' : '停用'),
      }),
  },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    render: (r) =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => openEdit(r) }, { default: () => '编辑' }),
          h(
            NButton,
            {
              text: true,
              size: 'small',
              onClick: async () => {
                await api(`/key-templates/${r.id}`, {
                  method: 'PUT',
                  body: JSON.stringify(payload(r, r.status === 'active' ? 'disabled' : 'active')),
                })
                await load()
              },
            },
            { default: () => (r.status === 'active' ? '停用' : '启用') },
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
    const res = await api<ListResponse<KeyTemplate>>(`/key-templates?product_id=${encodeURIComponent(productId)}`)
    rows.value = res.items
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = false
  Object.assign(form, {
    id: '',
    name: '',
    quota_kind: 'one_time',
    validity_days: 7,
    max_uses: 10,
    daily_export_cap: 20,
    daily_page_cap: 300,
    max_pages_per_job: 100,
    status: 'active',
  })
  showModal.value = true
}

function openEdit(t: KeyTemplate) {
  editing.value = true
  Object.assign(form, {
    id: t.id,
    name: t.name,
    quota_kind: t.quota_kind,
    validity_days: t.validity_days ?? 7,
    max_uses: t.max_uses ?? 10,
    daily_export_cap: t.daily_export_cap,
    daily_page_cap: t.daily_page_cap,
    max_pages_per_job: t.max_pages_per_job,
    status: t.status,
  })
  showModal.value = true
}

async function save() {
  if (!form.name.trim()) {
    message.warning('请填写模板名称')
    return
  }
  const body: Record<string, unknown> = {
    product_id: catalog.currentProduct?.id,
    name: form.name,
    quota_kind: form.quota_kind,
    daily_export_cap: form.daily_export_cap,
    daily_page_cap: form.daily_page_cap,
    max_pages_per_job: form.max_pages_per_job,
    status: form.status,
    validity_days: ['limited_time', 'combo'].includes(form.quota_kind) ? form.validity_days : null,
    max_uses: ['limited_uses', 'combo'].includes(form.quota_kind) ? form.max_uses : null,
  }
  try {
    if (editing.value) {
      await api(`/key-templates/${form.id}`, { method: 'PUT', body: JSON.stringify(body) })
    } else {
      await api('/key-templates', { method: 'POST', body: JSON.stringify(body) })
    }
    showModal.value = false
    await load()
    message.success('已保存')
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
        <h1>密钥模板</h1>
        <p>一次性、限次、限时与组合额度，生成批次时直接引用。</p>
      </div>
      <n-button type="primary" size="small" @click="openCreate">新建模板</n-button>
    </div>

    <div class="panel">
      <n-data-table :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" />
      <div v-if="!loading && rows.length === 0" class="empty">还没有模板，先创建一个。</div>
    </div>

    <n-modal v-model:show="showModal">
      <n-card :title="editing ? '编辑模板' : '新建模板'" :bordered="false" style="width: 520px">
        <n-form label-placement="left" label-width="96">
          <n-form-item label="名称">
            <n-input v-model:value="form.name" placeholder="如：单次导出 / 7 天体验" />
          </n-form-item>
          <n-form-item label="额度类型">
            <n-select v-model:value="form.quota_kind" :options="quotaOptions" />
          </n-form-item>
          <n-form-item v-if="['limited_time', 'combo'].includes(form.quota_kind)" label="有效期">
            <n-input-number v-model:value="form.validity_days" :min="1" :max="3650" style="width: 100%">
              <template #suffix>天</template>
            </n-input-number>
          </n-form-item>
          <n-form-item v-if="['limited_uses', 'combo'].includes(form.quota_kind)" label="可用次数">
            <n-input-number v-model:value="form.max_uses" :min="1" :max="100000" style="width: 100%" />
          </n-form-item>
          <n-form-item label="每日导出">
            <n-input-number v-model:value="form.daily_export_cap" :min="1" :max="10000" style="width: 100%">
              <template #suffix>次</template>
            </n-input-number>
          </n-form-item>
          <n-form-item label="每日页数">
            <n-input-number v-model:value="form.daily_page_cap" :min="1" :max="100000" style="width: 100%">
              <template #suffix>页</template>
            </n-input-number>
          </n-form-item>
          <n-form-item label="单任务页数">
            <n-input-number v-model:value="form.max_pages_per_job" :min="1" :max="1000" style="width: 100%">
              <template #suffix>页</template>
            </n-input-number>
          </n-form-item>
        </n-form>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showModal = false">取消</n-button>
            <n-button type="primary" @click="save">保存</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>
  </div>
</template>
