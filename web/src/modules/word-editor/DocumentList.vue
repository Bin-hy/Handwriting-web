<script setup lang="ts">
import { ref } from "vue";
import { NButton, NInput } from "naive-ui";
import type { WordDocumentMeta } from "./storage";

const props = withDefaults(
  defineProps<{
    documents: WordDocumentMeta[];
    activeId: string | null;
    open?: boolean;
    disabled?: boolean;
    importing?: boolean;
  }>(),
  { open: false, disabled: false, importing: false },
);

const emit = defineEmits<{
  (e: "select", id: string): void;
  (e: "create"): void;
  (e: "import", file: File): void;
  (e: "rename", id: string, name: string): void;
  (e: "delete", id: string): void;
}>();

const fileInput = ref<HTMLInputElement | null>(null);
const editingId = ref<string | null>(null);
const draftName = ref("");

function formatTime(ts: number): string {
  const date = new Date(ts);
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function openFilePicker(): void {
  if (props.disabled || props.importing) return;
  fileInput.value?.click();
}

function onFileChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  emit("import", file);
}

function onSelect(id: string): void {
  if (props.disabled || editingId.value !== null) return;
  emit("select", id);
}

function startRename(doc: WordDocumentMeta): void {
  if (props.disabled) return;
  editingId.value = doc.id;
  draftName.value = doc.name;
}

function commitRename(doc: WordDocumentMeta): void {
  if (editingId.value !== doc.id) return;
  const value = draftName.value;
  editingId.value = null;
  emit("rename", doc.id, value);
}

function cancelRename(): void {
  editingId.value = null;
}
</script>

<template>
  <aside class="document-list" :class="{ 'is-open': props.open }" aria-label="本地文档库">
    <div class="document-list-actions">
      <NButton
        size="small"
        type="primary"
        :disabled="props.disabled"
        :loading="props.importing"
        @click="emit('create')"
      >
        新建空白
      </NButton>
      <NButton
        size="small"
        secondary
        :disabled="props.disabled"
        :loading="props.importing"
        @click="openFilePicker"
      >
        导入 .docx
      </NButton>
    </div>
    <input
      ref="fileInput"
      class="document-list-file"
      type="file"
      accept=".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
      @change="onFileChange"
    />

    <div class="document-list-meta">本地文档 · {{ props.documents.length }}</div>

    <div v-if="props.documents.length === 0" class="document-list-empty">
      还没有本地文档
    </div>
    <ul v-else class="document-list-items">
      <li
        v-for="doc in props.documents"
        :key="doc.id"
        class="document-item"
        :class="{ 'is-active': doc.id === props.activeId, 'is-disabled': props.disabled }"
        role="button"
        tabindex="0"
        @click="onSelect(doc.id)"
        @keydown.enter.prevent="onSelect(doc.id)"
      >
        <div class="document-item-main">
          <NInput
            v-if="editingId === doc.id"
            v-model:value="draftName"
            size="tiny"
            autofocus
            @click.stop
            @keydown.enter.prevent="commitRename(doc)"
            @keydown.esc.stop.prevent="cancelRename"
            @blur="commitRename(doc)"
          />
          <template v-else>
            <span class="document-item-name" :title="doc.name">{{ doc.name }}</span>
            <span class="document-item-time">{{ formatTime(doc.updatedAt) }}</span>
          </template>
        </div>
        <div v-if="editingId !== doc.id" class="document-item-actions">
          <NButton
            size="tiny"
            quaternary
            :disabled="props.disabled"
            @click.stop="startRename(doc)"
          >
            重命名
          </NButton>
          <NButton
            size="tiny"
            quaternary
            type="error"
            :disabled="props.disabled"
            @click.stop="emit('delete', doc.id)"
          >
            删除
          </NButton>
        </div>
      </li>
    </ul>
  </aside>
</template>

<style scoped>
.document-list {
  width: 264px;
  flex: 0 0 264px;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 10px;
  gap: 8px;
  border-right: 1px solid var(--we-border, #d8e2df);
  background: var(--we-panel-bg, #f7faf9);
  overflow: hidden;
}

.document-list-actions {
  display: flex;
  gap: 6px;
}

.document-list-actions > :deep(.n-button) {
  flex: 1;
}

.document-list-file {
  display: none;
}

.document-list-meta {
  padding: 0 2px;
  font-size: 11px;
  color: var(--we-text-sub, #6b7a76);
}

.document-list-empty {
  padding: 18px 8px;
  text-align: center;
  font-size: 12px;
  color: var(--we-text-sub, #6b7a76);
}

.document-list-items {
  list-style: none;
  margin: 0;
  padding: 0;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.document-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 8px;
  border: 1px solid transparent;
  border-radius: 6px;
  cursor: pointer;
  outline: none;
  transition: background-color 0.12s ease, border-color 0.12s ease;
}

.document-item:hover,
.document-item:focus-visible {
  background: var(--we-hover-bg, #f0f5ee);
}

.document-item.is-active {
  background: var(--we-select-bg, #e3efe6);
  border-color: var(--we-accent, #2e7d74);
}

.document-item.is-disabled {
  cursor: default;
  opacity: 0.7;
}

.document-item-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.document-item-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--we-text-main, #24312e);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.document-item-time {
  font-size: 11px;
  color: var(--we-text-sub, #6b7a76);
}

.document-item-actions {
  flex: 0 0 auto;
  display: none;
  align-items: center;
  gap: 2px;
}

.document-item:hover .document-item-actions,
.document-item.is-active .document-item-actions,
.document-item:focus-within .document-item-actions {
  display: flex;
}

@media (max-width: 860px) {
  .document-list {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 5;
    flex: none;
    width: min(280px, 86vw);
    transform: translateX(-100%);
    visibility: hidden;
    transition: transform 0.2s ease, visibility 0.2s ease;
    box-shadow: 8px 0 24px rgba(15, 23, 20, 0.18);
  }

  .document-list.is-open {
    transform: translateX(0);
    visibility: visible;
  }

  .document-item-actions {
    display: flex;
  }
}

@media (prefers-reduced-motion: reduce) {
  .document-list {
    transition: none;
  }
}
</style>
