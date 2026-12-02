<script setup lang="ts">
import { ref } from 'vue'
import { NButton, NCard, NForm, NFormItem, NInput, NModal, useMessage } from 'naive-ui'
import { api, errorMessage, setReauth } from '@/api/http'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ 'update:show': [boolean]; success: [] }>()
const message = useMessage()

const password = ref('')
const code = ref('')
const loading = ref(false)

async function submit() {
  if (loading.value) return
  loading.value = true
  try {
    const res = await api<{ reauth_token: string }>('/auth/reauth', {
      method: 'POST',
      body: JSON.stringify({ password: password.value, totp_code: code.value }),
    })
    setReauth(res.reauth_token)
    password.value = ''
    code.value = ''
    emit('update:show', false)
    emit('success')
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <n-modal
    :show="props.show"
    :mask-closable="false"
    @update:show="(v: boolean) => emit('update:show', v)"
  >
    <n-card title="重新验证身份" :bordered="false" style="width: 380px">
      <p class="muted" style="margin-top: 0; font-size: 12px">
        该操作涉及敏感数据，请输入当前管理员密码（如已启用 2FA 还需验证码）。
      </p>
      <n-form @submit.prevent="submit">
        <n-form-item label="密码">
          <n-input v-model:value="password" type="password" show-password-on="click" autofocus @keyup.enter="submit" />
        </n-form-item>
        <n-form-item label="2FA 验证码（可选）">
          <n-input v-model:value="code" maxlength="6" placeholder="000000" @keyup.enter="submit" />
        </n-form-item>
      </n-form>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 8px">
          <n-button @click="emit('update:show', false)">取消</n-button>
          <n-button type="primary" :loading="loading" @click="submit">验证</n-button>
        </div>
      </template>
    </n-card>
  </n-modal>
</template>
