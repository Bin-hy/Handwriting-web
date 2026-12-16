<script setup lang="ts">
import { computed, ref, onMounted } from "vue";
import { NButton, NTag } from "naive-ui";
import { loadManifest } from "../platform/web/assets";
import { selectPreset, store } from "../store";
import type { AssetManifest } from "../../../generated";
import AssetGalleryModal from "./AssetGalleryModal.vue";

const manifest = ref<AssetManifest | null>(null);
const showGallery = ref(false);

onMounted(async () => {
  try {
    manifest.value = await loadManifest();
  } catch {
    manifest.value = null;
  }
});

const backgrounds = computed(() => {
  const map = new Map<string, string>();
  manifest.value?.backgrounds.forEach((b) => map.set(b.id, b.thumbUrl));
  return map;
});

const presets = computed(() => {
  const list = manifest.value?.presets ?? [];
  const recommended = list.filter((p) => p.tags?.includes("推荐"));
  return (recommended.length > 0 ? recommended : list).slice(0, 4);
});

function selected(id: string) {
  return store.currentPresetPath === `asset://preset/${id}`;
}

function choose(id: string) {
  void selectPreset(`asset://preset/${id}`);
}

const total = computed(() => manifest.value?.presets.length ?? 0);

function onGallerySelect(path: string) {
  void selectPreset(path);
}
</script>

<template>
  <div v-if="presets.length > 0" class="preset-strip">
    <div class="preset-strip-head">
      <span class="preset-strip-title">精选方案</span>
      <span class="preset-strip-sub">一键套用字体、纸张与版式</span>
      <n-button
        v-if="total > 4"
        size="tiny"
        quaternary
        class="preset-strip-more"
        @click="showGallery = true"
      >
        全部 {{ total }} 套 →
      </n-button>
    </div>
    <div class="preset-strip-row">
      <button
        v-for="preset in presets"
        :key="preset.id"
        type="button"
        class="preset-mini"
        :class="{ active: selected(preset.id) }"
        @click="choose(preset.id)"
      >
        <img
          v-if="preset.backgroundId && backgrounds.get(preset.backgroundId)"
          class="preset-mini-thumb"
          :src="backgrounds.get(preset.backgroundId)"
          :alt="preset.name"
          loading="lazy"
        />
        <div class="preset-mini-body">
          <strong>{{ preset.name }}</strong>
          <div class="preset-mini-tags">
            <n-tag v-for="tag in preset.tags?.slice(0, 2)" :key="tag" size="tiny" :bordered="false">{{ tag }}</n-tag>
          </div>
        </div>
      </button>
    </div>

    <AssetGalleryModal
      v-model:show="showGallery"
      kind="preset"
      :current="store.currentPresetPath"
      @select="onGallerySelect"
    />
  </div>
</template>

<style scoped>
.preset-strip {
  border: 1px solid var(--border);
  border-radius: 9px;
  padding: 10px;
  background: var(--card-bg);
}
.preset-strip-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin-bottom: 8px;
}
.preset-strip-title {
  font-size: 12px;
  font-weight: 700;
}
.preset-strip-sub {
  font-size: 11px;
  color: var(--text-sub);
}
.preset-strip-more {
  margin-left: auto;
  font-size: 11px;
}
.preset-strip-row {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 7px;
}
.preset-mini {
  display: flex;
  align-items: center;
  gap: 8px;
  border: 1px solid var(--border);
  background: var(--panel-bg);
  color: var(--text-main);
  border-radius: 7px;
  padding: 6px;
  cursor: pointer;
  text-align: left;
  min-width: 0;
}
.preset-mini:hover,
.preset-mini.active {
  border-color: var(--accent);
  background: var(--select-bg);
}
.preset-mini-thumb {
  width: 38px;
  height: 54px;
  object-fit: cover;
  border-radius: 4px;
  background: var(--hover-bg);
  flex-shrink: 0;
}
.preset-mini-body {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.preset-mini-body strong {
  font-size: 11.5px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.preset-mini-tags {
  display: flex;
  gap: 3px;
  flex-wrap: wrap;
}
</style>
