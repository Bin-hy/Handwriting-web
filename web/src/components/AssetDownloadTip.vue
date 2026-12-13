<script setup lang="ts">
//! 资源下载提示：字体/背景按需下载时显示「正在准备字体：XX 45%」，
//! 完成或失败后自动隐藏；失败时提示可重试。

import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { subscribeAssetProgress, type AssetProgressEvent } from "../platform/web/assets";

const visible = ref(false);
const label = ref("");
const loaded = ref(0);
const total = ref(0);
const failed = ref(false);
const message = ref("");

let activeUrl = "";
let hideTimer: ReturnType<typeof setTimeout> | undefined;

const percent = computed(() => {
  if (total.value <= 0) return null;
  return Math.min(100, Math.floor((loaded.value / total.value) * 100));
});

const sizeText = computed(() => {
  if (total.value <= 0) return "";
  return `${formatBytes(loaded.value)} / ${formatBytes(total.value)}`;
});

function formatBytes(n: number): string {
  if (n >= 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  if (n >= 1024) return `${Math.round(n / 1024)} KB`;
  return `${n} B`;
}

function clearHideTimer() {
  if (hideTimer !== undefined) {
    clearTimeout(hideTimer);
    hideTimer = undefined;
  }
}

function scheduleHide(delay: number) {
  clearHideTimer();
  hideTimer = setTimeout(() => {
    visible.value = false;
    activeUrl = "";
  }, delay);
}

function onProgress(event: AssetProgressEvent) {
  if (event.state === "start") {
    clearHideTimer();
    activeUrl = event.url;
    label.value = event.label;
    loaded.value = 0;
    total.value = 0;
    failed.value = false;
    message.value = "";
    visible.value = true;
    return;
  }
  if (event.url !== activeUrl) return;

  if (event.state === "progress") {
    loaded.value = event.loaded;
    total.value = event.total;
  } else if (event.state === "done") {
    loaded.value = event.loaded || total.value;
    total.value = event.total || loaded.value;
    scheduleHide(800);
  } else if (event.state === "error") {
    failed.value = true;
    message.value = event.message || "下载失败，可重试";
    scheduleHide(800);
  }
}

let unsubscribe: (() => void) | undefined;
onMounted(() => {
  unsubscribe = subscribeAssetProgress(onProgress);
});
onBeforeUnmount(() => {
  unsubscribe?.();
  clearHideTimer();
});
</script>

<template>
  <Transition name="asset-tip">
    <div v-if="visible" class="asset-tip" :class="{ failed }">
      <div class="asset-tip-row">
        <span class="asset-tip-text">
          <template v-if="failed">资源准备失败：{{ label }}</template>
          <template v-else-if="percent === null">正在准备：{{ label }}…</template>
          <template v-else-if="percent >= 100">已就绪：{{ label }}</template>
          <template v-else>正在准备：{{ label }} {{ percent }}%</template>
        </span>
        <span v-if="!failed && sizeText" class="asset-tip-size">{{ sizeText }}</span>
        <span v-if="percent !== null" class="asset-tip-percent">{{ percent }}%</span>
      </div>
      <div v-if="!failed" class="asset-tip-bar">
        <div
          class="asset-tip-bar-fill"
          :class="{ indeterminate: percent === null }"
          :style="percent === null ? undefined : { width: `${percent}%` }"
        ></div>
      </div>
      <div v-else class="asset-tip-message">{{ message }}（请重试，或换个字体）</div>
    </div>
  </Transition>
</template>

<style scoped>
.asset-tip {
  position: fixed;
  left: 50%;
  bottom: 44px;
  transform: translateX(-50%);
  z-index: 3000;
  min-width: 260px;
  max-width: min(520px, calc(100vw - 32px));
  padding: 10px 14px;
  border-radius: 10px;
  background: rgba(30, 30, 30, 0.92);
  color: #f2efe8;
  box-shadow: 0 6px 24px rgba(0, 0, 0, 0.28);
  font-size: 12px;
  backdrop-filter: blur(6px);
}
.asset-tip.failed {
  background: rgba(96, 30, 26, 0.94);
}
.asset-tip-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.asset-tip-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.asset-tip-size,
.asset-tip-percent {
  flex-shrink: 0;
  opacity: 0.72;
  font-variant-numeric: tabular-nums;
}
.asset-tip-bar {
  position: relative;
  margin-top: 8px;
  height: 3px;
  border-radius: 2px;
  background: rgba(255, 255, 255, 0.18);
  overflow: hidden;
}
.asset-tip-bar-fill {
  height: 100%;
  border-radius: 2px;
  background: #6cc3b6;
  transition: width 0.15s ease-out;
}
.asset-tip-bar-fill.indeterminate {
  width: 40%;
  animation: asset-tip-slide 1.1s ease-in-out infinite;
}
.asset-tip-message {
  margin-top: 6px;
  opacity: 0.85;
  line-height: 1.4;
}
@keyframes asset-tip-slide {
  0% {
    transform: translateX(-100%);
  }
  100% {
    transform: translateX(260%);
  }
}
.asset-tip-enter-active,
.asset-tip-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}
.asset-tip-enter-from,
.asset-tip-leave-to {
  opacity: 0;
  transform: translate(-50%, 6px);
}
</style>
