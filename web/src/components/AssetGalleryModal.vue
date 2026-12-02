<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { NButton, NCard, NInput, NModal, NSpin, NTag, useMessage } from "naive-ui";
import { dialogs } from "@api";
import { loadManifest } from "../platform/web/assets";
import type { AssetManifest, BackgroundAsset, FontAsset } from "../generated";

const props = defineProps<{ show: boolean; kind: "font" | "background" }>();
const emit = defineEmits<{ "update:show": [boolean]; select: [string] }>();
const message = useMessage();

const manifest = ref<AssetManifest | null>(null);
const loading = ref(false);
const error = ref("");
const search = ref("");
const category = ref("");
const fontReady = ref<Record<string, boolean>>({});

async function ensureManifest() {
  if (manifest.value) return;
  loading.value = true;
  error.value = "";
  try {
    manifest.value = await loadManifest(true);
    await loadFontPreviews(manifest.value.fonts);
  } catch (e) {
    error.value = String(e);
  } finally {
    loading.value = false;
  }
}

async function loadFontPreviews(fonts: FontAsset[]) {
  await Promise.all(
    fonts.map(async (font) => {
      try {
        const family = `asset-${font.id}`;
        if (document.fonts.check(`12px "${family}"`)) {
          fontReady.value[font.id] = true;
          return;
        }
        const face = new FontFace(family, `url("${font.fileUrl}")`);
        await face.load();
        document.fonts.add(face);
        fontReady.value[font.id] = true;
      } catch {
        // 字体预览失败不影响列表选择
      }
    }),
  );
}

watch(
  () => props.show,
  (v) => {
    if (v) void ensureManifest();
  },
);

const categories = computed(() => {
  if (props.kind !== "background" || !manifest.value) return [];
  const set = new Set<string>();
  manifest.value.backgrounds.forEach((b) => {
    if (b.category) set.add(b.category);
  });
  return [...set];
});

const items = computed<(FontAsset | BackgroundAsset)[]>(() => {
  if (!manifest.value) return [];
  const source = props.kind === "font" ? manifest.value.fonts : manifest.value.backgrounds;
  const q = search.value.trim().toLowerCase();
  return source.filter((item) => {
    if (props.kind === "background" && category.value && (item as BackgroundAsset).category !== category.value) {
      return false;
    }
    if (!q) return true;
    const text = [
      item.name,
      ...(item.tags || []),
      (item as FontAsset).family || "",
      (item as BackgroundAsset).category || "",
    ]
      .join(" ")
      .toLowerCase();
    return text.includes(q);
  });
});

function pick(item: FontAsset | BackgroundAsset) {
  const uri = props.kind === "font" ? `asset://font/${item.id}` : `asset://image/${item.id}`;
  emit("select", uri);
  emit("update:show", false);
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

function fontStyle(item: FontAsset) {
  return fontReady.value[item.id]
    ? { fontFamily: `"asset-${item.id}", serif` }
    : { fontFamily: "serif" };
}
</script>

<template>
  <n-modal :show="props.show" @update:show="(v: boolean) => emit('update:show', v)">
    <n-card
      :title="props.kind === 'font' ? '字体素材库' : '纸张素材库'"
      :bordered="false"
      style="width: 880px; max-width: 94vw"
    >
      <div class="gallery-toolbar">
        <n-input v-model:value="search" size="small" clearable placeholder="搜索名称 / 分类 / 标签" style="width: 280px" />
        <div class="gallery-cats">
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
        <n-button size="small" secondary @click="uploadLocal">
          {{ props.kind === 'font' ? '上传本地字体' : '上传本地纸张' }}
        </n-button>
      </div>

      <div v-if="loading" class="gallery-state"><n-spin size="small" /> 正在加载素材…</div>
      <div v-else-if="error" class="gallery-state gallery-error">{{ error }}</div>
      <div v-else-if="items.length === 0" class="gallery-state">没有匹配的素材</div>

      <div v-else class="gallery-grid">
        <button
          v-for="item in items"
          :key="item.id"
          type="button"
          class="gallery-card"
          :class="{ background: props.kind === 'background' }"
          @click="pick(item)"
        >
          <template v-if="props.kind === 'font'">
            <div class="font-sample" :style="fontStyle(item as FontAsset)">你好，世界 2026</div>
            <div class="gallery-meta">
              <strong>{{ item.name }}</strong>
              <div class="gallery-tags">
                <n-tag v-for="tag in item.tags?.slice(0, 3)" :key="tag" size="tiny" :bordered="false">{{ tag }}</n-tag>
                <n-tag v-if="(item as FontAsset).license?.spdx" size="tiny" :bordered="false" type="success">
                  {{ (item as FontAsset).license.spdx }}
                </n-tag>
              </div>
            </div>
          </template>
          <template v-else>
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
        </button>
      </div>

      <template #footer>
        <div class="gallery-foot">
          <span class="muted">内置 OFL 字体可免费商用；淘宝购买的字体请确认「网页嵌入/商用」授权。</span>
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
.font-sample {
  min-height: 72px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 22px;
  line-height: 1.35;
  border-radius: 7px;
  background: var(--hover-bg);
  color: var(--text-main);
  overflow: hidden;
}
.paper-thumb {
  width: 100%;
  aspect-ratio: 2480 / 3508;
  object-fit: cover;
  border-radius: 7px;
  background: var(--hover-bg);
  display: block;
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
