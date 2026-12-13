<script setup lang="ts">
import { h, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  NButton,
  NDataTable,
  NDivider,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NPopconfirm,
  NSelect,
  NSpace,
  NTag,
  NTooltip,
  useMessage,
  type DataTableColumns,
} from 'naive-ui'
import dayjs from 'dayjs'
import { deleteFont, listFonts, publishFont, unpublishFont, updateFont } from '@/api/fonts'
import { errorMessage } from '@/api/http'
import FontUploadModal from '@/components/FontUploadModal.vue'
import type { FontAsset, FontMetaInput } from '@/types'

const message = useMessage()
const router = useRouter()

const rows = ref<FontAsset[]>([])
const loading = ref(false)
const search = ref('')
const status = ref<string | null>(null)
const showUpload = ref(false)
const uploadFont = ref<FontAsset | null>(null)
const showEdit = ref(false)
const editId = ref('')
const editBuiltin = ref(false)
const saving = ref(false)

const statusOptions = [
  { label: '全部状态', value: '' },
  { label: '已发布', value: 'published' },
  { label: '草稿', value: 'draft' },
  { label: '已下线', value: 'offline' },
]

const draft = reactive<FontMetaInput>({
  name: '',
  family: '',
  tags: [],
  license_name: '',
  license_url: '',
  license_spdx: '',
})

function formatBytes(size: number) {
  if (!size) return '—'
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / 1024 / 1024).toFixed(1)} MB`
}

function statusTag(row: FontAsset) {
  if (row.status === 'published') {
    return h(NTag, { size: 'small', bordered: false, type: 'success' }, { default: () => '已发布' })
  }
  if (row.status === 'draft') {
    return h(NTag, { size: 'small', bordered: false, type: 'warning' }, { default: () => '草稿' })
  }
  return h(NTag, { size: 'small', bordered: false }, { default: () => '已下线' })
}

const columns: DataTableColumns<FontAsset> = [
  {
    title: '字体',
    key: 'font',
    minWidth: 260,
    render: (r) =>
      h('div', { class: 'font-cell' }, [
        r.preview_url
          ? h('img', { class: 'thumb', src: r.preview_url, alt: `${r.name} 预览` })
          : h('div', { class: 'thumb thumb-empty' }, r.name.slice(0, 1) || '字'),
        h('div', { class: 'font-meta' }, [
          h('div', { class: 'font-name' }, [
            h('span', null, r.name),
            r.source === 'builtin'
              ? h(NTag, { size: 'small', bordered: false, type: 'info' }, { default: () => '内置' })
              : null,
          ]),
          h('span', { class: 'mono muted' }, r.id),
        ]),
      ]),
  },
  {
    title: '标签',
    key: 'tags',
    width: 180,
    render: (r) =>
      h(
        NSpace,
        { size: 4 },
        {
          default: () =>
            r.tags.length
              ? r.tags.slice(0, 3).map((tag) => h(NTag, { size: 'small', bordered: false }, { default: () => tag }))
              : h('span', { class: 'muted' }, '—'),
        },
      ),
  },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (r) => statusTag(r),
  },
  {
    title: '授权',
    key: 'license',
    width: 150,
    render: (r) =>
      r.license_name
        ? h(
            NTooltip,
            { placement: 'top' },
            {
              trigger: () => h('span', { class: 'ellipsis' }, r.license_name),
              default: () => h('div', null, [
                h('div', null, r.license_name),
                r.license_spdx ? h('div', { class: 'muted' }, r.license_spdx) : null,
              ]),
            },
          )
        : h('span', { class: 'muted' }, '—'),
  },
  {
    title: '大小',
    key: 'file_size',
    width: 96,
    render: (r) => h('span', { class: 'mono' }, formatBytes(r.file_size)),
  },
  {
    title: '更新时间',
    key: 'updated_at',
    width: 130,
    render: (r) => dayjs(r.updated_at).format('YYYY-MM-DD HH:mm'),
  },
  {
    title: '操作',
    key: 'actions',
    width: 300,
    render: (r) =>
      h(
        NSpace,
        { size: 4 },
        {
          default: () => {
            const actions = [
              h(
                NButton,
                { text: true, type: 'primary', size: 'small', onClick: () => openEdit(r) },
                { default: () => '编辑' },
              ),
            ]
            if (r.source === 'managed' && r.status !== 'published') {
              actions.push(
                h(
                  NButton,
                  { text: true, size: 'small', onClick: () => openUpload(r) },
                  { default: () => (r.file_name ? '替换文件' : '上传文件') },
                ),
              )
            }
            if (r.status !== 'published') {
              actions.push(
                h(
                  NButton,
                  {
                    text: true,
                    type: 'primary',
                    size: 'small',
                    onClick: () => runAction(r, 'publish'),
                  },
                  { default: () => '发布' },
                ),
              )
            }
            if (r.status === 'published') {
              actions.push(
                h(
                  NPopconfirm,
                  { onPositiveClick: () => runAction(r, 'unpublish') },
                  {
                    trigger: () =>
                      h(NButton, { text: true, type: 'warning', size: 'small' }, { default: () => '下线' }),
                    default: () => (r.source === 'builtin' ? '内置字体下线后将不在公共素材库展示，确认下线？' : '下线后从公共素材库移除，文件保留。确认下线？'),
                  },
                ),
              )
            }
            if (r.source === 'managed' && r.status === 'draft') {
              actions.push(
                h(
                  NPopconfirm,
                  {
                    onPositiveClick: () => runAction(r, 'delete'),
                    positiveText: '删除',
                    negativeText: '取消',
                  },
                  {
                    trigger: () =>
                      h(NButton, { text: true, type: 'error', size: 'small' }, { default: () => '删除' }),
                    default: () => '删除草稿会同时清理已上传的字体与预览对象，确认删除？',
                  },
                ),
              )
            }
            actions.push(
              h(
                NButton,
                { text: true, size: 'small', onClick: () => router.push(`/audit?target_id=${encodeURIComponent(r.id)}`) },
                { default: () => '审计' },
              ),
            )
            return actions
          },
        },
      ),
  },
]

async function load() {
  loading.value = true
  try {
    const res = await listFonts({ q: search.value.trim() || undefined, status: status.value || undefined })
    rows.value = res.items
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function openUpload(font: FontAsset | null) {
  uploadFont.value = font
  showUpload.value = true
}

function openEdit(font: FontAsset) {
  editId.value = font.id
  editBuiltin.value = font.source === 'builtin'
  Object.assign(draft, {
    name: font.name,
    family: font.family,
    tags: [...font.tags],
    license_name: font.license_name,
    license_url: font.license_url,
    license_spdx: font.license_spdx,
  })
  showEdit.value = true
}

async function saveMeta() {
  if (!draft.name.trim()) {
    message.warning('请填写字体名称')
    return
  }
  if (!draft.tags.length) {
    message.warning('请至少添加一个标签')
    return
  }
  if (!draft.license_name.trim()) {
    message.warning('请填写授权说明')
    return
  }
  saving.value = true
  try {
    await updateFont(editId.value, { ...draft, tags: [...draft.tags] })
    showEdit.value = false
    message.success('已保存')
    await load()
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    saving.value = false
  }
}

async function runAction(font: FontAsset, action: 'publish' | 'unpublish' | 'delete') {
  try {
    if (action === 'publish') {
      await publishFont(font.id)
      message.success('已发布，公共清单将在 60 秒内生效')
    } else if (action === 'unpublish') {
      await unpublishFont(font.id)
      message.success('已下线')
    } else {
      await deleteFont(font.id)
      message.success('已删除')
    }
    await load()
  } catch (err) {
    message.error(errorMessage(err))
  }
}

let searchTimer: number | undefined
watch(search, () => {
  window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(load, 300)
})

watch(status, load)
watch(() => showUpload.value, (open) => {
  if (!open) load()
})

load()
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h1>字体素材</h1>
        <p>统一管理 14 款手写字体：内置字体只读文件、可改元数据与上下架；新字体草稿发布后进入公共素材库。</p>
      </div>
      <n-button type="primary" size="small" @click="openUpload(null)">新建字体</n-button>
    </div>

    <div class="toolbar">
      <n-input
        v-model:value="search"
        size="small"
        clearable
        placeholder="按名称或 ID 搜索"
        style="width: 240px"
      />
      <n-select
        v-model:value="status"
        size="small"
        :options="statusOptions"
        clearable
        placeholder="状态"
        style="width: 140px"
      />
      <n-button size="small" @click="load">刷新</n-button>
      <div class="spacer" />
      <span class="muted" style="font-size: 12px">共 {{ rows.length }} 款</span>
    </div>

    <div class="panel">
      <n-data-table :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" />
      <div v-if="!loading && rows.length === 0" class="empty">没有匹配的字体。</div>
    </div>

    <FontUploadModal v-model:show="showUpload" :font="uploadFont" />

    <n-modal v-model:show="showEdit">
      <n-card :title="editBuiltin ? '编辑内置字体元数据' : '编辑字体元数据'" :bordered="false" style="width: 560px">
        <n-form label-placement="left" label-width="96">
          <n-form-item label="名称">
            <n-input v-model:value="draft.name" placeholder="如：云游手写体" />
          </n-form-item>
          <n-form-item label="字体族">
            <n-input v-model:value="draft.family" placeholder="字体内部族名，如 HangWriting" />
          </n-form-item>
          <n-form-item label="标签">
            <n-dynamic-tags v-model:value="draft.tags" :max="8" />
          </n-form-item>
          <n-divider style="margin: 4px 0 14px" />
          <n-form-item label="授权说明">
            <n-input v-model:value="draft.license_name" placeholder="如：企业授权 · 允许 Web 嵌入" />
          </n-form-item>
          <n-form-item label="授权链接">
            <n-input v-model:value="draft.license_url" placeholder="授权协议页面链接（可选）" />
          </n-form-item>
          <n-form-item label="SPDX">
            <n-input v-model:value="draft.license_spdx" placeholder="如：LicenseRef-Proprietary" />
          </n-form-item>
        </n-form>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 8px">
            <n-button @click="showEdit = false">取消</n-button>
            <n-button type="primary" :loading="saving" @click="saveMeta">保存</n-button>
          </div>
        </template>
      </n-card>
    </n-modal>
  </div>
</template>

<style scoped>
.font-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.thumb {
  width: 84px;
  height: 30px;
  object-fit: cover;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--panel-soft);
  flex-shrink: 0;
}

.thumb-empty {
  display: grid;
  place-items: center;
  font-size: 14px;
  color: var(--muted);
}

.font-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.font-name {
  display: flex;
  align-items: center;
  gap: 6px;
  font-weight: 600;
  font-size: 13px;
}

.ellipsis {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
