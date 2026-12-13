<script setup lang="ts">
import { computed, h, onMounted, ref, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  NAvatar,
  NButton,
  NDropdown,
  NIcon,
  NMenu,
  NSelect,
  NTag,
  NTooltip,
  type MenuOption,
} from 'naive-ui'
import {
  CartOutline,
  ChevronBackOutline,
  ChevronForwardOutline,
  ColorPaletteOutline,
  DocumentTextOutline,
  HomeOutline,
  KeyOutline,
  LayersOutline,
  MoonOutline,
  PeopleOutline,
  PricetagsOutline,
  ReceiptOutline,
  SearchOutline,
  SettingsOutline,
  ShieldCheckmarkOutline,
  SunnyOutline,
} from '@vicons/ionicons5'
import { useCatalog } from '@/stores/catalog'
import { useSession } from '@/stores/session'
import { useUi } from '@/stores/ui'
import SecuritySettingsModal from '@/components/SecuritySettingsModal.vue'

const router = useRouter()
const route = useRoute()
const catalog = useCatalog()
const session = useSession()
const ui = useUi()

function renderIcon(icon: Component) {
  return () => h(NIcon, null, { default: () => h(icon) })
}

const menuOptions = computed<MenuOption[]>(() => [
  { label: '总览', key: '/dashboard', icon: renderIcon(HomeOutline) },
  {
    type: 'group',
    key: 'keys-group',
    label: '密钥',
    children: [
      { label: '模板', key: '/templates', icon: renderIcon(DocumentTextOutline) },
      { label: '批次', key: '/batches', icon: renderIcon(LayersOutline) },
      { label: '密钥', key: '/keys', icon: renderIcon(KeyOutline) },
      ...(session.hasPermission('asset.manage')
        ? [{ label: '字体素材', key: '/fonts', icon: renderIcon(ColorPaletteOutline) }]
        : []),
    ],
  },
  {
    type: 'group',
    key: 'trade-group',
    label: '交易',
    children: [
      { label: '卡密池', key: '/card-pool', icon: renderIcon(PricetagsOutline) },
      { label: '订单', key: '/orders', icon: renderIcon(CartOutline) },
    ],
  },
  { label: '核销与审计', key: '/audit', icon: renderIcon(ReceiptOutline) },
  { label: '客服查询', key: '/support', icon: renderIcon(SearchOutline) },
  { label: '系统', key: '/system', icon: renderIcon(SettingsOutline) },
])

const selectedKey = computed(() => route.path)
const productOptions = computed(() => catalog.products.map((p) => ({ label: p.name, value: p.id })))
const productValue = computed(() => catalog.currentProduct?.id || null)
const isProd = import.meta.env.PROD

const userOptions = [
  { label: '安全设置', key: 'security' },
  { label: '退出登录', key: 'logout' },
]

const showSecurity = ref(false)

async function onUserSelect(key: string) {
  if (key === 'security') {
    showSecurity.value = true
    return
  }
  if (key === 'logout') {
    await session.logout()
    router.push({ name: 'login' })
  }
}

onMounted(async () => {
  await catalog.load()
})
</script>

<template>
  <div class="shell">
    <aside class="sider" :class="{ collapsed: ui.collapsed }">
      <div class="brand">
        <div class="mark">手</div>
        <div v-if="!ui.collapsed" class="brand-text">
          <strong>手写模拟器</strong>
          <span>商业化后台</span>
        </div>
      </div>
      <n-menu
        :options="menuOptions"
        :value="selectedKey"
        :collapsed="ui.collapsed"
        :collapsed-width="64"
        :collapsed-icon-size="20"
        :indent="18"
        @update:value="(key) => router.push(key)"
      />
      <div class="sider-foot">
        <n-tooltip placement="right">
          <template #trigger>
            <n-button quaternary size="small" @click="ui.toggleCollapsed()">
              <template #icon>
                <n-icon><ChevronForwardOutline v-if="ui.collapsed" /><ChevronBackOutline v-else /></n-icon>
              </template>
            </n-button>
          </template>
          {{ ui.collapsed ? '展开侧栏' : '收起侧栏' }}
        </n-tooltip>
      </div>
    </aside>

    <div class="main">
      <header class="topbar">
        <div class="left">
          <n-select
            :value="productValue"
            :options="productOptions"
            size="small"
            style="width: 180px"
            placeholder="选择产品"
            @update:value="(id: string) => catalog.setProduct(id)"
          />
          <n-tag size="small" :bordered="false" type="info">{{ isProd ? '生产' : '本地' }}</n-tag>
        </div>
        <div class="right">
          <n-button quaternary size="small" @click="ui.toggleDark()">
            <template #icon>
              <n-icon><MoonOutline v-if="!ui.dark" /><SunnyOutline v-else /></n-icon>
            </template>
          </n-button>
          <n-dropdown :options="userOptions" trigger="click" @select="onUserSelect">
            <div class="user">
              <n-avatar round size="small" color="#4f46e5">
                {{ session.admin?.username?.slice(0, 1).toUpperCase() }}
              </n-avatar>
              <div class="user-meta">
                <strong>{{ session.admin?.username }}</strong>
                <span>{{ session.admin?.role }}</span>
              </div>
            </div>
          </n-dropdown>
        </div>
      </header>
      <main class="content">
        <router-view />
      </main>
    </div>

    <SecuritySettingsModal v-model:show="showSecurity" />
  </div>
</template>

<style scoped>
.shell {
  display: flex;
  height: 100vh;
  background: var(--bg);
}

.sider {
  width: 232px;
  flex-shrink: 0;
  border-right: 1px solid var(--border);
  background: var(--panel);
  display: flex;
  flex-direction: column;
  padding: 12px 10px;
  transition: width 0.16s ease;
}

.sider.collapsed {
  width: 64px;
  padding: 12px 6px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 8px 16px;
}

.mark {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  background: linear-gradient(135deg, #4f46e5, #7c3aed);
  color: #fff;
  display: grid;
  place-items: center;
  font-weight: 700;
  font-size: 15px;
  flex-shrink: 0;
}

.brand-text {
  display: flex;
  flex-direction: column;
  line-height: 1.15;
}

.brand-text strong {
  font-size: 13px;
}

.brand-text span {
  font-size: 10px;
  color: var(--muted);
  letter-spacing: 0.04em;
}

.sider-foot {
  margin-top: auto;
  display: flex;
  justify-content: flex-end;
  padding: 8px;
}

.main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.topbar {
  height: 56px;
  flex-shrink: 0;
  border-bottom: 1px solid var(--border);
  background: var(--panel);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 20px;
}

.left,
.right {
  display: flex;
  align-items: center;
  gap: 10px;
}

.user {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  padding: 4px 6px;
  border-radius: 8px;
}

.user:hover {
  background: var(--panel-soft);
}

.user-meta {
  display: flex;
  flex-direction: column;
  line-height: 1.15;
}

.user-meta strong {
  font-size: 12px;
}

.user-meta span {
  font-size: 10px;
  color: var(--muted);
  text-transform: capitalize;
}

.content {
  flex: 1;
  overflow: auto;
}
</style>
