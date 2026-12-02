<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NButton, NCard, NInput, NModal, NTag, useMessage } from 'naive-ui'
import QrcodeVue from 'qrcode.vue'
import { api, errorMessage } from '@/api/http'
import { useSession } from '@/stores/session'
import ReauthModal from '@/components/ReauthModal.vue'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ 'update:show': [boolean] }>()
const message = useMessage()
const session = useSession()

const enabled = computed(() => !!session.admin?.totp_enabled)
const step = ref<'idle' | 'scan'>('idle')
const otpauthUrl = ref('')
const code = ref('')
const loading = ref(false)
const showReauth = ref(false)
let pendingAction: (() => Promise<void>) | null = null

const secret = computed(() => {
  if (!otpauthUrl.value) return ''
  try {
    return new URL(otpauthUrl.value).searchParams.get('secret') || ''
  } catch {
    return ''
  }
})

function requireReauth(action: () => Promise<void>) {
  pendingAction = action
  showReauth.value = true
}
async function onReauthSuccess() {
  const action = pendingAction
  pendingAction = null
  if (action) await action()
}

async function refreshSession() {
  const me = await api<{ admin: typeof session.admin; csrf_token: string; permissions: string[] }>('/auth/me')
  if (me.admin) session.setSession(me.admin, me.csrf_token, me.permissions)
}

function startSetup() {
  requireReauth(async () => {
    loading.value = true
    try {
      const res = await api<{ otpauth_url: string }>('/auth/totp/setup', { method: 'POST' })
      otpauthUrl.value = res.otpauth_url
      code.value = ''
      step.value = 'scan'
    } catch (err) {
      message.error(errorMessage(err))
    } finally {
      loading.value = false
    }
  })
}

async function confirm() {
  if (!code.value.trim()) {
    message.warning('请输入验证码')
    return
  }
  loading.value = true
  try {
    await api('/auth/totp/confirm', { method: 'POST', body: JSON.stringify({ code: code.value.trim() }) })
    step.value = 'idle'
    otpauthUrl.value = ''
    code.value = ''
    await refreshSession()
    message.success('2FA 已启用')
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function disable() {
  if (!code.value.trim()) {
    message.warning('请输入当前验证码')
    return
  }
  requireReauth(async () => {
    loading.value = true
    try {
      await api('/auth/totp/disable', { method: 'POST', body: JSON.stringify({ code: code.value.trim() }) })
      code.value = ''
      await refreshSession()
      message.success('2FA 已停用')
    } catch (err) {
      message.error(errorMessage(err))
    } finally {
      loading.value = false
    }
  })
}

const newPassword = ref('')
const confirmPassword = ref('')
const passwordLoading = ref(false)

function changePassword() {
  if (newPassword.value.length < 12) {
    message.warning('新密码至少 12 位')
    return
  }
  if (newPassword.value !== confirmPassword.value) {
    message.warning('两次输入的新密码不一致')
    return
  }
  requireReauth(async () => {
    passwordLoading.value = true
    try {
      await api('/auth/password', {
        method: 'POST',
        body: JSON.stringify({ new_password: newPassword.value }),
      })
      newPassword.value = ''
      confirmPassword.value = ''
      message.success('密码已修改')
    } catch (err) {
      message.error(errorMessage(err))
    } finally {
      passwordLoading.value = false
    }
  })
}

watch(
  () => props.show,
  (v) => {
    if (!v) {
      step.value = 'idle'
      otpauthUrl.value = ''
      code.value = ''
      newPassword.value = ''
      confirmPassword.value = ''
    }
  },
)
</script>

<template>
  <n-modal :show="props.show" @update:show="(v: boolean) => emit('update:show', v)">
    <n-card title="安全设置" :bordered="false" style="width: 480px">
      <div class="status-line">
        <div>
          <strong>两步验证（TOTP）</strong>
          <p class="muted">登录时在密码之外，要求验证器中的 6 位验证码。</p>
        </div>
        <n-tag :bordered="false" :type="enabled ? 'success' : 'default'">{{ enabled ? '已启用' : '未启用' }}</n-tag>
      </div>

      <template v-if="!enabled && step === 'idle'">
        <div class="hint">
          <p>建议所有管理员开启。启用后需保存密钥；遗失时由超级管理员重置。</p>
        </div>
        <n-button type="primary" :loading="loading" @click="startSetup">启用 2FA</n-button>
      </template>

      <template v-if="step === 'scan'">
        <div class="qr">
          <qrcode-vue :value="otpauthUrl" :size="180" level="M" />
        </div>
        <p class="muted secret-line">
          无法扫码时手动输入：
          <span class="mono">{{ secret }}</span>
        </p>
        <n-input v-model:value="code" maxlength="6" placeholder="输入验证器中的 6 位验证码" @keyup.enter="confirm" />
        <div class="actions">
          <n-button @click="step = 'idle'; otpauthUrl = ''">取消</n-button>
          <n-button type="primary" :loading="loading" @click="confirm">确认启用</n-button>
        </div>
      </template>

      <template v-if="enabled">
        <div class="hint">
          <p>停用需要重新认证并输入当前验证码。停用后登录只需密码。</p>
        </div>
        <n-input v-model:value="code" maxlength="6" placeholder="当前 6 位验证码" @keyup.enter="disable" />
        <div class="actions">
          <n-button type="error" :loading="loading" @click="disable">停用 2FA</n-button>
        </div>
      </template>

      <div class="password-section">
        <strong>修改密码</strong>
        <p class="muted">修改后请使用新密码登录，新密码至少 12 位。</p>
        <div class="password-form">
          <n-input
            v-model:value="newPassword"
            type="password"
            show-password-on="click"
            placeholder="新密码（至少 12 位）"
          />
          <n-input
            v-model:value="confirmPassword"
            type="password"
            show-password-on="click"
            placeholder="确认新密码"
            @keyup.enter="changePassword"
          />
        </div>
        <div class="actions">
          <n-button type="primary" :loading="passwordLoading" @click="changePassword">修改密码</n-button>
        </div>
      </div>

      <template #footer>
        <div style="display: flex; justify-content: flex-end">
          <n-button @click="emit('update:show', false)">关闭</n-button>
        </div>
      </template>
    </n-card>
  </n-modal>

  <ReauthModal v-model:show="showReauth" @success="onReauthSuccess" />
</template>

<style scoped>
.status-line {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--border);
  margin-bottom: 12px;
}

.status-line strong {
  font-size: 13px;
}

.status-line p {
  margin: 4px 0 0;
  font-size: 11px;
}

.hint {
  background: var(--panel-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 10px 12px;
  margin-bottom: 12px;
}

.hint p {
  margin: 0;
  font-size: 11px;
  color: var(--muted);
  line-height: 1.6;
}

.qr {
  display: grid;
  place-items: center;
  padding: 12px;
  background: #fff;
  border-radius: 10px;
  margin-bottom: 8px;
}

.secret-line {
  font-size: 11px;
  margin: 0 0 10px;
  word-break: break-all;
}

.actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 12px;
}

.password-section {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--border);
}

.password-section strong {
  font-size: 13px;
}

.password-section p {
  margin: 4px 0 0;
  font-size: 11px;
}

.password-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 10px;
}
</style>
