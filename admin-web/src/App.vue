<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import {
  NConfigProvider,
  NDialogProvider,
  NMessageProvider,
  darkTheme,
  dateZhCN,
  zhCN,
  type GlobalThemeOverrides,
} from 'naive-ui'
import { useUi } from '@/stores/ui'

const ui = useUi()
const theme = computed(() => (ui.dark ? darkTheme : null))

const overrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#4f46e5',
    primaryColorHover: '#6366f1',
    primaryColorPressed: '#4338ca',
    primaryColorSuppl: '#4f46e5',
    borderRadius: '8px',
    fontSize: '13px',
  },
  DataTable: {
    thFontSize: '12px',
    tdFontSize: '13px',
    thColor: 'transparent',
  },
  Card: {
    borderRadius: '12px',
  },
}

watchEffect(() => {
  document.documentElement.dataset.theme = ui.dark ? 'dark' : 'light'
})
</script>

<template>
  <n-config-provider :theme="theme" :theme-overrides="overrides" :locale="zhCN" :date-locale="dateZhCN">
    <n-message-provider>
      <n-dialog-provider>
        <router-view />
      </n-dialog-provider>
    </n-message-provider>
  </n-config-provider>
</template>
