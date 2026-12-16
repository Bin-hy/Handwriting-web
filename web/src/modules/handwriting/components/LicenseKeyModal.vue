<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { NButton, NInput, NModal, useMessage } from "naive-ui";
import { getLicenseKey } from "../platform/web/license";
import {
  closeLicenseModal,
  forgetLicenseKey,
  saveLicenseKeyAndResume,
  store,
} from "../store";

const message = useMessage();
const draft = ref("");

const show = computed({
  get: () => store.licenseModalOpen,
  set: (value: boolean) => {
    if (!value) closeLicenseModal();
  },
});

watch(
  () => store.licenseModalOpen,
  (open) => {
    if (open) draft.value = getLicenseKey();
  },
);

function submit(): void {
  const key = draft.value.trim();
  if (!key) {
    message.warning("请输入授权码");
    return;
  }
  saveLicenseKeyAndResume(key);
  message.success("授权码已保存");
}
</script>

<template>
  <NModal v-model:show="show" preset="card" title="导出授权" style="max-width: 460px">
    <div class="license-body">
      <p class="license-tip">
        {{ store.licenseModalReason || "导出 PDF / 图片需要授权码。" }}
      </p>
      <NInput
        v-model:value="draft"
        placeholder="请输入授权码"
        clearable
        show-password-on="click"
        @keyup.enter="submit"
      />
      <p class="license-hint">授权码只保存在本机浏览器，不会上传到其他位置。</p>
    </div>
    <template #footer>
      <div class="license-actions">
        <NButton v-if="getLicenseKey()" tertiary @click="forgetLicenseKey()">清除授权码</NButton>
        <div style="flex: 1" />
        <NButton @click="closeLicenseModal()">取消</NButton>
        <NButton type="primary" @click="submit()">保存并继续</NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.license-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.license-tip {
  margin: 0;
  font-size: 13px;
}
.license-hint {
  margin: 0;
  font-size: 12px;
  color: var(--n-text-color-3, #8e9e95);
}
.license-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
