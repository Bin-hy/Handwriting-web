<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NForm, NFormItem, NInput, NTag, useMessage } from 'naive-ui'
import { useSession } from '@/stores/session'
import { errorMessage } from '@/api/http'

const router = useRouter()
const route = useRoute()
const session = useSession()
const message = useMessage()

const username = ref('')
const password = ref('')
const totp = ref('')
const step = ref<'password' | 'totp'>('password')
const loading = ref(false)

async function submit() {
  if (loading.value) return
  loading.value = true
  try {
    const res = await session.login(username.value.trim(), password.value, totp.value.trim())
    if (res.requires_totp) {
      step.value = 'totp'
      return
    }
    const redirect = (route.query.redirect as string) || '/dashboard'
    await router.replace(redirect)
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login">
    <section class="brand-side">
      <div class="brand">
        <div class="mark">手</div>
        <span>手写模拟器 · 商业化后台</span>
      </div>
      <h1>把每一次导出<br />变成可管理的授权。</h1>
      <p>密钥签发、卡密池、淘宝对账与核销审计，集中在一个后台完成。</p>
      <div class="features">
        <div><strong>一次性 / 限次 / 限时</strong><span>统一额度模型</span></div>
        <div><strong>卡密池导出</strong><span>对接淘宝自动发货</span></div>
        <div><strong>核销与审计</strong><span>每个操作可追溯</span></div>
      </div>
      <div class="glow" />
    </section>

    <section class="form-side">
      <div class="form-card">
        <div class="form-head">
          <h2>{{ step === 'password' ? '登录后台' : '两步验证' }}</h2>
          <p>{{ step === 'password' ? '使用管理员账号继续' : '输入验证器中的 6 位验证码' }}</p>
        </div>

        <n-form @submit.prevent="submit">
          <template v-if="step === 'password'">
            <n-form-item label="用户名">
              <n-input v-model:value="username" placeholder="root" autofocus @keyup.enter="submit" />
            </n-form-item>
            <n-form-item label="密码">
              <n-input
                v-model:value="password"
                type="password"
                show-password-on="click"
                placeholder="至少 12 位"
                @keyup.enter="submit"
              />
            </n-form-item>
          </template>
          <template v-else>
            <n-form-item label="验证码">
              <n-input
                v-model:value="totp"
                placeholder="000000"
                maxlength="6"
                autofocus
                @keyup.enter="submit"
              />
            </n-form-item>
            <n-tag size="small" :bordered="false" type="info">密码已验证</n-tag>
          </template>

          <n-button type="primary" block :loading="loading" style="margin-top: 20px" @click="submit">
            {{ step === 'password' ? '登录' : '验证并进入' }}
          </n-button>
        </n-form>

        <p class="foot">仅限授权管理员访问 · 会话 8 小时</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.login {
  min-height: 100vh;
  display: grid;
  grid-template-columns: 1.1fr 0.9fr;
  background: var(--bg);
}

.brand-side {
  position: relative;
  overflow: hidden;
  padding: 56px 64px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  background: radial-gradient(1200px 600px at 0% 0%, #2b2f6b 0%, #171a2b 55%, #0f1115 100%);
  color: #fff;
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  opacity: 0.85;
}

.mark {
  width: 30px;
  height: 30px;
  border-radius: 9px;
  background: linear-gradient(135deg, #6366f1, #a855f7);
  display: grid;
  place-items: center;
  font-weight: 700;
  letter-spacing: 0;
}

h1 {
  font-size: 38px;
  line-height: 1.18;
  letter-spacing: -0.03em;
  margin: 40px 0 16px;
  font-weight: 650;
}

p {
  max-width: 460px;
  color: rgba(255, 255, 255, 0.62);
  font-size: 13px;
  line-height: 1.7;
  margin: 0;
}

.features {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  margin-top: 48px;
  max-width: 560px;
}

.features div {
  border-top: 1px solid rgba(255, 255, 255, 0.14);
  padding-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.features strong {
  font-size: 12px;
  font-weight: 600;
}

.features span {
  font-size: 11px;
  color: rgba(255, 255, 255, 0.5);
}

.glow {
  position: absolute;
  width: 520px;
  height: 520px;
  right: -160px;
  bottom: -220px;
  background: radial-gradient(circle, rgba(99, 102, 241, 0.35), transparent 65%);
  filter: blur(20px);
}

.form-side {
  display: grid;
  place-items: center;
  padding: 32px;
}

.form-card {
  width: min(380px, 100%);
}

.form-head h2 {
  font-size: 22px;
  margin: 0 0 6px;
  letter-spacing: -0.02em;
}

.form-head p {
  color: var(--muted);
  font-size: 12px;
  margin: 0 0 24px;
}

.foot {
  margin-top: 24px;
  text-align: center;
  font-size: 11px;
  color: var(--muted);
}

@media (max-width: 900px) {
  .login {
    grid-template-columns: 1fr;
  }
  .brand-side {
    display: none;
  }
}
</style>
