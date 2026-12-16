<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { NButton, NCard, NInput, NModal, NSpin, NTag, useMessage } from "naive-ui";
import { dialogs } from "@api";
import { loadManifest } from "../platform/web/assets";
import type { AssetManifest, BackgroundAsset, FontAsset, PresetAsset } from "../../../generated";

const props = withDefaults(
  defineProps<{
    show: boolean;
    kind: "font" | "background" | "preset";
    current?: string;
  }>(),
  { current: "" },
);
const emit = defineEmits<{ "update:show": [boolean]; select: [string] }>();
const message = useMessage();

const manifest = ref<AssetManifest | null>(null);
const loading = ref(false);
const error = ref("");
const search = ref("");
const category = ref("");

const titles = {
  font: "字体素材库",
  background: "纸张素材库",
  preset: "精选方案",
} as const;

const placeholders = {
  font: "搜索名称 / 标签 / 字体族",
  background: "搜索名称 / 分类 / 标签",
  preset: "搜索方案 / 字体 / 纸张",
} as const;

async function ensureManifest() {
  if (manifest.value) return;
  loading.value = true;
  error.value = "";
  try {
    manifest.value = await loadManifest(true);
  } catch (e) {
    error.value = String(e);
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.show,
  (v) => {
    if (v) {
      search.value = "";
      category.value = "";
      void ensureManifest();
    }
  },
);

const fontName = computed(() => {
  const map = new Map<string, string>();
  manifest.value?.fonts.forEach((f) => map.set(f.id, f.name));
  return map;
});

const backgroundName = computed(() => {
  const map = new Map<string, string>();
  manifest.value?.backgrounds.forEach((b) => map.set(b.id, b.name));
  return map;
});

const backgroundThumb = computed(() => {
  const map = new Map<string, string>();
  manifest.value?.backgrounds.forEach((b) => map.set(b.id, b.thumbUrl));
  return map;
});

const categories = computed(() => {
  if (props.kind !== "background" || !manifest.value) return [];
  const set = new Set<string>();
  manifest.value.backgrounds.forEach((b) => {
    if (b.category) set.add(b.category);
  });
  return [...set];
});

type GalleryItem = FontAsset | BackgroundAsset | PresetAsset;

function presetText(p: PresetAsset): string {
  return [
    p.name,
    ...(p.tags || []),
    fontName.value.get(p.fontId || "") || "",
    p.fontId,
    backgroundName.value.get(p.backgroundId || "") || "",
    p.backgroundId,
  ]
    .join(" ")
    .toLowerCase();
}

const items = computed<GalleryItem[]>(() => {
  if (!manifest.value) return [];
  const q = search.value.trim().toLowerCase();
  if (props.kind === "preset") {
    return manifest.value.presets.filter((p) => !q || presetText(p).includes(q));
  }
  const source = props.kind === "font" ? manifest.value.fonts : manifest.value.backgrounds;
  return source.filter((item) => {
    if (props.kind === "background" && category.value && (item as BackgroundAsset).category !== category.value) {
      return false;
    }
    if (!q) return true;
    const text = [
      item.name,
      (item as FontAsset).id,
      ...(item.tags || []),
      (item as FontAsset).family || "",
      (item as BackgroundAsset).category || "",
    ]
      .join(" ")
      .toLowerCase();
    return text.includes(q);
  });
});

function uriOf(item: GalleryItem): string {
  if (props.kind === "font") return `asset://font/${item.id}`;
  if (props.kind === "background") return `asset://image/${item.id}`;
  return `asset://preset/${item.id}`;
}

function isCurrent(item: GalleryItem): boolean {
  return !!props.current && props.current === uriOf(item);
}

function pick(item: GalleryItem) {
  emit("select", uriOf(item));
  emit("update:show", false);
}

function sizeText(size?: number): string {
  if (!size) return "";
  return size >= 1024 * 1024 ? `${(size / 1024 / 1024).toFixed(1)} MB` : `${Math.round(size / 1024)} KB`;
}

async function uploadLocal() {
  const path = props.kind === "font" ? await dialogs.pickFont() : await dialogs.pickImage();
  if (path) {
    emit("select", path);
    emit("update:show", false);
  } else if (path === null) {
    message.info("未选择文件");
  }
}
</script>

<template>
  <n-modal :show="props.show" @update:show="(v: boolean) => emit('update:show', v)">
    <n-card :title="titles[props.kind]" :bordered="false" style="width: 880px; max-width: 94vw">
      <div class="gallery-toolbar">
        <n-input v-model:value="search" size="small" clearable :placeholder="placeholders[props.kind]" style="width: 280px" />
        <div v-if="categories.length > 0" class="gallery-cats">
          <button
            v-for="cat in ['', ...categories]"
            :key="cat || 'all'"
            type="button"
            class="gallery-chip"
            :class="{ active: category === cat }"
            @click="category = cat"
          >
            {{ cat || "全部" }}
          </button>
        </div>
        <span class="gallery-spacer" />
        <n-button v-if="props.kind !== 'preset'" size="small" secondary @click="uploadLocal">
          {{ props.kind === 'font' ? '上传本地字体' : '上传本地纸张' }}
        </n-button>
      </div>

      <div v-if="loading" class="gallery-state"><n-spin size="small" /> 正在加载素材…</div>
      <div v-else-if="error" class="gallery-state gallery-error">{{ error }}</div>
      <div v-else-if="items.length === 0" class="gallery-state">没有匹配的素材</div>

      <div v-else class="gallery-grid" :class="{ presets: props.kind === 'preset' }">
        <button
          v-for="item in items"
          :key="item.id"
          type="button"
          class="gallery-card"
          :class="{ background: props.kind === 'background', selected: isCurrent(item) }"
          @click="pick(item)"
        >
          <template v-if="props.kind === 'font'">
            <img class="font-preview" :src="(item as FontAsset).previewUrl" :alt="item.name" loading="lazy" />
            <div class="gallery-meta">
              <strong>{{ item.name }}</strong>
              <div class="gallery-tags">
                <n-tag v-for="tag in item.tags?.slice(0, 3)" :key="tag" size="tiny" :bordered="false">{{ tag }}</n-tag>
                <n-tag v-if="(item as FontAsset).license?.name" size="tiny" :bordered="false" type="success">
                  {{ (item as FontAsset).license.name }}
                </n-tag>
              </div>
              <span class="gallery-size">{{ sizeText((item as FontAsset).size) }}</span>
            </div>
          </template>
          <template v-else-if="props.kind === 'background'">
            <img class="paper-thumb" :src="(item as BackgroundAsset).thumbUrl" :alt="item.name" loading="lazy" />
            <div class="gallery-meta">
              <strong>{{ item.name }}</strong>
              <div class="gallery-tags">
                <n-tag v-if="(item as BackgroundAsset).category" size="tiny" :bordered="false" type="info">
                  {{ (item as BackgroundAsset).category }}
                </n-tag>
                <n-tag v-for="tag in item.tags?.slice(0, 2)" :key="tag" size="tiny" :bordered="false">{{ tag }}</n-tag>
              </div>
            </div>
          </template>
          <template v-else>
            <img
              v-if="backgroundThumb.get((item as PresetAsset).backgroundId || '')"
              class="paper-thumb"
              :src="backgroundThumb.get((item as PresetAsset).backgroundId || '')"
              :alt="item.name"
              loading="lazy"
            />
            <div v-else class="paper-thumb placeholder"></div>
            <div class="gallery-meta">
              <strong>{{ item.name }}</strong>
              <div class="gallery-sub">
                {{ fontName.get((item as PresetAsset).fontId || '') || (item as PresetAsset).fontId }}
                <span class="dot">·</span>
                {{ backgroundName.get((item as PresetAsset).backgroundId || '') || (item as PresetAsset).backgroundId }}
              </div>
              <div class="gallery-tags">
                <n-tag v-for="tag in item.tags?.slice(0, 3)" :key="tag" size="tiny" :bordered="false">{{ tag }}</n-tag>
              </div>
            </div>
          </template>
          <span v-if="isCurrent(item)" class="gallery-current-badge">当前</span>
        </button>
      </div>

      <template #footer>
        <div class="gallery-foot">
          <span class="muted">{{ props.kind === 'preset' ? '精选方案会同时应用字体、纸张与版式，可继续微调。' : '内置字体已获授权，选中后按需下载；也可导入本地字体。' }}</span>
          <n-button size="small" @click="emit('update:show', false)">关闭</n-button>
        </div>
      </template>
    </n-card>
  </n-modal>
</template>

<style scoped>
.gallery-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}
.gallery-cats {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.gallery-chip {
  border: 1px solid var(--border);
  background: var(--card-bg);
  color: var(--text-sub);
  border-radius: 999px;
  padding: 4px 11px;
  font-size: 12px;
  cursor: pointer;
}
.gallery-chip.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}
.gallery-spacer { flex: 1; }
.gallery-state {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 36px 0;
  justify-content: center;
  color: var(--text-sub);
  font-size: 13px;
}
.gallery-error { color: var(--danger); }
.gallery-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: 12px;
  max-height: 56vh;
  overflow: auto;
  padding: 2px;
}
.gallery-card {
  position: relative;
  border: 1px solid var(--border);
  background: var(--card-bg);
  border-radius: 10px;
  padding: 10px;
  text-align: left;
  cursor: pointer;
  color: var(--text-main);
  transition: border-color 0.15s, transform 0.15s, box-shadow 0.15s;
}
.gallery-card:hover {
  border-color: var(--accent);
  transform: translateY(-1px);
  box-shadow: 0 8px 20px rgba(46, 125, 116, 0.12);
}
.gallery-card.selected {
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent) inset;
}
.gallery-current-badge {
  position: absolute;
  top: 8px;
  right: 8px;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--accent);
  color: #fff;
  font-size: 10px;
  line-height: 16px;
}
.font-preview {
  width: 100%;
  aspect-ratio: 1120 / 280;
  object-fit: contain;
  border-radius: 7px;
  background: var(--hover-bg);
  display: block;
}
.paper-thumb {
  width: 100%;
  aspect-ratio: 2480 / 3508;
  object-fit: cover;
  border-radius: 7px;
  background: var(--hover-bg);
  display: block;
}
.paper-thumb.placeholder { background: var(--hover-bg); }
.gallery-grid.presets .paper-thumb {
  aspect-ratio: 4 / 5;
  object-fit: cover;
}
.gallery-meta {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-top: 8px;
}
.gallery-meta strong {
  font-size: 12px;
  font-weight: 600;
}
.gallery-sub {
  font-size: 11px;
  color: var(--text-sub);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.gallery-sub .dot { opacity: 0.6; margin: 0 2px; }
.gallery-size {
  font-size: 10.5px;
  color: var(--text-sub);
  opacity: 0.8;
}
.gallery-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.gallery-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 11px;
}
.muted { color: var(--text-sub); }
</style>
