<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NDivider,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NProgress,
  NStep,
  NSteps,
  useMessage,
} from 'naive-ui'
import {
  completeFontUpload,
  createFont,
  requestFontUpload,
} from '@/api/fonts'
import { errorMessage } from '@/api/http'
import type { FontAsset, FontMetaInput, FontUploadTicket } from '@/types'
import { fontContentType, renderFontPreview, sha256Hex } from '@/utils/fontPreview'

const props = defineProps<{
  show: boolean
  font?: FontAsset | null
}>()

const emit = defineEmits<{ (e: 'update:show', value: boolean): void }>()

const MAX_FONT_BYTES = 50 * 1024 * 1024
const message = useMessage()

const step = ref(0)
const target = ref<FontAsset | null>(null)
const meta = reactive<FontMetaInput>({
  name: '',
  family: '',
  tags: [],
  license_name: '',
  license_url: '',
  license_spdx: '',
})

const file = ref<File | null>(null)
const fileSha = ref('')
const hashing = ref(false)
const ticket = shallowRef<FontUploadTicket | null>(null)
const uploader = shallowRef<{ abort: () => void } | null>(null)
const uploading = ref(false)
const progress = ref(0)
const creating = ref(false)
const error = ref('')

const previewBlob = ref<Blob | null>(null)
const previewUrl = ref('')
const previewing = ref(false)
const savingPreview = ref(false)

const fileSizeText = computed(() => {
  if (!file.value) return ''
  const mb = file.value.size / 1024 / 1024
  return mb >= 1 ? `${mb.toFixed(1)} MB` : `${(file.value.size / 1024).toFixed(0)} KB`
})

const busy = computed(() => creating.value || hashing.value || uploading.value || previewing.value || savingPreview.value)
const title = computed(() => {
  if (target.value) return `上传字体文件 · ${target.value.name}`
  return '新建字体'
})

function reset() {
  step.value = props.font ? 1 : 0
  target.value = props.font ?? null
  Object.assign(meta, { name: '', family: '', tags: [], license_name: '', license_url: '', license_spdx: '' })
  file.value = null
  fileSha.value = ''
  ticket.value = null
  uploader.value = null
  uploading.value = false
  progress.value = 0
  creating.value = false
  hashing.value = false
  previewBlob.value = null
  previewing.value = false
  savingPreview.value = false
  error.value = ''
  revokePreview()
}

function revokePreview() {
  if (previewUrl.value) {
    URL.revokeObjectURL(previewUrl.value)
    previewUrl.value = ''
  }
  previewBlob.value = null
}

watch(
  () => props.show,
  (open) => {
    if (open) reset()
  },
)

onBeforeUnmount(revokePreview)

function requestClose() {
  if (busy.value) {
    message.warning('操作进行中，请等待完成或取消上传')
    return
  }
  close()
}

function close() {
  if (uploading.value) {
    uploader.value?.abort()
    releaseUploadLock()
  }
  emit('update:show', false)
}

// 服务端上传锁在 complete 时才释放；客户端中止后补一次 complete 以释放锁，失败可忽略。
function releaseUploadLock() {
  const font = target.value
  const t = ticket.value
  if (!font || !t || !file.value) return
  completeFontUpload(font.id, {
    kind: 'font',
    key: t.key,
    size: file.value.size,
    sha256: fileSha.value,
  }).catch(() => undefined)
}

function validateMeta() {
  if (!meta.name.trim()) return '请填写字体名称'
  if (!meta.family.trim()) return '请填写字体族名'
  if (!meta.tags.length) return '请至少添加一个标签'
  if (!meta.license_name.trim()) return '请填写授权说明'
  return ''
}

async function createDraft() {
  const invalid = validateMeta()
  if (invalid) {
    error.value = invalid
    return
  }
  creating.value = true
  error.value = ''
  try {
    target.value = await createFont({ ...meta, tags: [...meta.tags] })
    step.value = 1
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

function pickFile() {
  document.getElementById('font-upload-input')?.click()
}

async function onFileChange(evt: Event) {
  const input = evt.target as HTMLInputElement
  const picked = input.files?.[0]
  input.value = ''
  if (!picked) return
  if (!fontContentType(picked.name)) {
    error.value = '仅支持 .ttf 或 .otf 字体文件'
    return
  }
  if (picked.size <= 0 || picked.size > MAX_FONT_BYTES) {
    error.value = '字体文件大小需在 1 字节到 50MB 之间'
    return
  }
  file.value = picked
  ticket.value = null
  error.value = ''
  hashing.value = true
  try {
    fileSha.value = await sha256Hex(picked)
  } catch {
    error.value = '读取文件失败，请重新选择'
  } finally {
    hashing.value = false
  }
}

function putObject(url: string, body: Blob, contentType: string, onProgress: (pct: number) => void) {
  const xhr = new XMLHttpRequest()
  const promise = new Promise<void>((resolve, reject) => {
    xhr.open('PUT', url, true)
    xhr.setRequestHeader('Content-Type', contentType)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(Math.round((e.loaded / e.total) * 100))
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve()
      else reject(new Error(`上传失败（HTTP ${xhr.status}）`))
    }
    xhr.onerror = () => reject(new Error('网络错误，上传中断'))
    xhr.onabort = () => reject(new Error('上传已取消'))
    xhr.send(body)
  })
  return { promise, abort: () => xhr.abort() }
}

async function uploadFontFile() {
  const font = target.value
  const picked = file.value
  if (!font || !picked || !fileSha.value) return
  const contentType = fontContentType(picked.name)
  if (!contentType) return

  uploading.value = true
  error.value = ''
  progress.value = 0
  try {
    if (!ticket.value) {
      ticket.value = await requestFontUpload(font.id, {
        kind: 'font',
        filename: picked.name,
        size: picked.size,
        sha256: fileSha.value,
      })
    }
    const job = putObject(ticket.value.upload_url, picked, contentType, (pct) => {
      progress.value = pct
    })
    uploader.value = job
    await job.promise
    try {
      await completeFontUpload(font.id, {
        kind: 'font',
        key: ticket.value.key,
        size: picked.size,
        sha256: fileSha.value,
      })
    } catch (err) {
      // 校验失败时服务端已释放上传锁，下次重试需重新申请地址
      ticket.value = null
      throw err
    }
    ticket.value = null
    uploading.value = false
    step.value = 2
    await regeneratePreview()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    uploading.value = false
    uploader.value = null
  }
}

function cancelUpload() {
  uploader.value?.abort()
  uploading.value = false
  progress.value = 0
  message.info('已取消上传，可重新开始')
  releaseUploadLock()
}

async function regeneratePreview() {
  if (!file.value) return
  previewing.value = true
  error.value = ''
  revokePreview()
  try {
    const blob = await renderFontPreview(file.value)
    previewBlob.value = blob
    previewUrl.value = URL.createObjectURL(blob)
  } catch (err) {
    error.value = `预览生成失败：${errorMessage(err)}`
  } finally {
    previewing.value = false
  }
}

async function savePreview() {
  const font = target.value
  const blob = previewBlob.value
  if (!font || !blob) {
    error.value = '请先选择字体文件并生成预览图'
    return
  }
  savingPreview.value = true
  error.value = ''
  progress.value = 0
  try {
    const sha = await sha256Hex(blob)
    const t = await requestFontUpload(font.id, {
      kind: 'preview',
      filename: 'preview.png',
      size: blob.size,
      sha256: sha,
    })
    const job = putObject(t.upload_url, blob, 'image/png', (pct) => {
      progress.value = pct
    })
    uploader.value = job
    await job.promise
    await completeFontUpload(font.id, { kind: 'preview', key: t.key, size: blob.size, sha256: sha })
    message.success('字体文件与预览已保存，可在列表中发布')
    emit('update:show', false)
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    savingPreview.value = false
    uploader.value = null
  }
}
</script>

<template>
  <n-modal
    :show="show"
    :mask-closable="!busy"
    :close-on-esc="!busy"
    @update:show="(v: boolean) => (v ? emit('update:show', true) : requestClose())"
  >
    <n-card :title="title" :bordered="false" class="upload-card">
      <n-steps :current="step + 1" size="small">
        <n-step title="字体信息" description="名称、标签与授权" />
        <n-step title="上传文件" description="直传对象存储并校验" />
        <n-step title="样张预览" description="确认预览后完成" />
      </n-steps>

      <n-divider />

      <div v-if="step === 0" class="step-body">
        <n-form label-placement="left" label-width="96">
          <n-form-item label="名称">
            <n-input v-model:value="meta.name" placeholder="如：云游手写体" />
          </n-form-item>
          <n-form-item label="字体族">
            <n-input v-model:value="meta.family" placeholder="字体内部族名，如 HangWriting" />
          </n-form-item>
          <n-form-item label="标签">
            <n-dynamic-tags v-model:value="meta.tags" :max="8" />
          </n-form-item>
          <n-divider style="margin: 4px 0 14px" />
          <n-form-item label="授权说明">
            <n-input v-model:value="meta.license_name" placeholder="如：企业授权 · 允许 Web 嵌入" />
          </n-form-item>
          <n-form-item label="授权链接">
            <n-input v-model:value="meta.license_url" placeholder="https://" />
          </n-form-item>
          <n-form-item label="SPDX">
            <n-input v-model:value="meta.license_spdx" placeholder="如：LicenseRef-Proprietary" />
          </n-form-item>
        </n-form>
      </div>

      <div v-else-if="step === 1" class="step-body">
        <input id="font-upload-input" type="file" accept=".ttf,.otf" hidden @change="onFileChange" />
        <div class="dropzone">
          <div v-if="!file" class="drop-hint">
            <p>选择 .ttf / .otf 字体文件，单个不超过 50MB</p>
            <n-button size="small" :disabled="hashing" @click="pickFile">选择文件</n-button>
          </div>
          <div v-else class="file-info">
            <div>
              <strong>{{ file.name }}</strong>
              <div class="muted" style="font-size: 12px">{{ fileSizeText }}</div>
              <div class="mono muted sha">{{ hashing ? '正在计算 SHA-256…' : `SHA-256 ${fileSha}` }}</div>
            </div>
            <n-button size="small" :disabled="uploading || hashing" @click="pickFile">重新选择</n-button>
          </div>
        </div>

        <div v-if="uploading" class="progress">
          <n-progress type="line" :percentage="progress" :show-indicator="true" />
          <div class="progress-actions">
            <span class="muted" style="font-size: 12px">正在直传对象存储，请勿关闭窗口</span>
            <n-button size="tiny" @click="cancelUpload">取消上传</n-button>
          </div>
        </div>
      </div>

      <div v-else class="step-body">
        <div class="preview-box">
          <img v-if="previewUrl" :src="previewUrl" alt="字体样张预览" />
          <div v-else class="preview-empty">
            <span class="muted">{{ previewing ? '正在生成样张…' : '尚未生成预览' }}</span>
          </div>
        </div>
        <div class="preview-hint muted">
          样张固定使用「永字八法 春夏秋冬」与「Aa 123 期末复习」，发布后作为素材库预览图。
        </div>
        <div v-if="savingPreview" class="progress">
          <n-progress type="line" :percentage="progress" />
        </div>
      </div>

      <n-alert v-if="error" type="error" :bordered="false" style="margin-top: 12px" closable @close="error = ''">
        {{ error }}
      </n-alert>

      <template #footer>
        <div class="footer">
          <n-button @click="requestClose" :disabled="busy">取消</n-button>
          <div class="spacer" />
          <template v-if="step === 0">
            <n-button type="primary" :loading="creating" :disabled="hashing" @click="createDraft">
              创建草稿并继续
            </n-button>
          </template>
          <template v-else-if="step === 1">
            <n-button
              v-if="!uploading && error && ticket"
              type="primary"
              :disabled="!file || hashing"
              @click="uploadFontFile"
            >
              重试上传
            </n-button>
            <n-button
              v-else
              type="primary"
              :loading="uploading"
              :disabled="!file || hashing || uploading"
              @click="uploadFontFile"
            >
              上传并继续
            </n-button>
          </template>
          <template v-else>
            <n-button :loading="previewing" :disabled="savingPreview" @click="regeneratePreview">
              重新生成预览
            </n-button>
            <n-button type="primary" :loading="savingPreview" :disabled="previewing || !previewBlob" @click="savePreview">
              保存预览并完成
            </n-button>
          </template>
        </div>
      </template>
    </n-card>
  </n-modal>
</template>

<style scoped>
.upload-card {
  width: 720px;
  max-width: calc(100vw - 32px);
}

.step-body {
  min-height: 280px;
}

.dropzone {
  border: 1px dashed var(--border);
  border-radius: 12px;
  background: var(--panel-soft);
  padding: 28px 20px;
}

.drop-hint {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}

.drop-hint p {
  margin: 0;
  color: var(--muted);
  font-size: 13px;
}

.file-info {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.sha {
  margin-top: 6px;
  font-size: 11px;
  word-break: break-all;
}

.progress {
  margin-top: 16px;
}

.progress-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 8px;
}

.preview-box {
  border: 1px solid var(--border);
  border-radius: 12px;
  background: #fff;
  overflow: hidden;
  min-height: 180px;
  display: grid;
  place-items: center;
}

.preview-box img {
  display: block;
  width: 100%;
  height: auto;
}

.preview-empty {
  padding: 40px 0;
}

.preview-hint {
  margin-top: 10px;
  font-size: 12px;
}

.footer {
  display: flex;
  align-items: center;
  gap: 8px;
}

.footer .spacer {
  flex: 1;
}
</style>
