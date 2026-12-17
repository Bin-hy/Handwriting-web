<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { useDocumentState } from "@embedpdf/core/vue";
import { useRenderCapability } from "@embedpdf/plugin-render/vue";

const props = defineProps<{
  documentId: string;
  pageIndex: number;
  /** 页面有效旋转（PDF 页自身 rotation + 视图 rotation） */
  rotation: number;
}>();

const docState = useDocumentState(() => props.documentId);
const { provides: renderCap } = useRenderCapability();

const imageUrl = ref<string | null>(null);
let currentUrl: string | null = null;
let token = 0;

function revoke() {
  if (currentUrl) {
    URL.revokeObjectURL(currentUrl);
    currentUrl = null;
  }
}

watch(
  [
    () => props.documentId,
    () => props.pageIndex,
    () => props.rotation,
    () => docState.value?.scale,
    renderCap,
  ],
  ([docId, pageIndex, rotation, scale, cap]) => {
    if (!docId || !cap) return;
    const myToken = ++token;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const task = cap.forDocument(docId).renderPage({
      pageIndex,
      options: {
        scaleFactor: scale ?? 1,
        dpr,
        rotation: rotation as never,
        imageType: "image/png",
      },
    });
    task.wait(
      (blob) => {
        if (myToken !== token) return;
        revoke();
        currentUrl = URL.createObjectURL(blob);
        imageUrl.value = currentUrl;
      },
      () => {
        // 取消/失败由下次渲染覆盖；页面保持空白
      },
    );
  },
  { immediate: true },
);

onBeforeUnmount(() => {
  token += 1;
  revoke();
});
</script>

<template>
  <img
    v-if="imageUrl"
    :src="imageUrl"
    class="pdf-page-image"
    alt=""
    draggable="false"
  />
</template>

<style scoped>
.pdf-page-image {
  display: block;
  width: 100%;
  height: 100%;
  user-select: none;
  pointer-events: none;
}
</style>
