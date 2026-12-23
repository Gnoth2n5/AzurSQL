<script setup lang="ts">
import { computed, ref } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useProgramStore } from '../../stores/programStore'
import MonacoDiffViewer from '../editor/MonacoDiffViewer.vue'
import AppIcon from '../shell/AppIcon.vue'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const prog = useProgramStore()
const viewerRef = ref<InstanceType<typeof MonacoDiffViewer> | null>(null)

const st = computed(() => prog.ensureDiffState(props.tabId))

const OBJECT_TYPES = ['PACKAGE', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'TYPE', 'VIEW']

async function compareBoth() {
  if (st.value.left.mode === 'db') {
    await prog.loadDiffSide(props.tabId, 'left')
  }
  if (st.value.right.mode === 'db') {
    await prog.loadDiffSide(props.tabId, 'right')
  }
}

function swapSides() {
  const tmp = { ...st.value.left }
  st.value.left = { ...st.value.right }
  st.value.right = tmp
}

function clearBoth() {
  st.value.left.text = ''
  st.value.right.text = ''
  st.value.statusMsg = ''
}
</script>

<template>
  <div class="diffwin">
    <!-- Top Source Selector Bar -->
    <div class="diff-controls">
      <div class="side-box">
        <span class="side-tag">Left:</span>
        <select v-model="st.left.mode">
          <option value="tab">Buffer / Paste</option>
          <option value="db">DB Connection</option>
          <option value="file">Local File</option>
        </select>

        <template v-if="st.left.mode === 'db'">
          <select v-model.number="st.left.profileId">
            <option :value="0">-- Connection --</option>
            <option v-for="c in connStore.connections" :key="c.id" :value="c.id">
              [{{ c.envTag }}] {{ c.name }}
            </option>
          </select>
          <select v-model="st.left.objectType" class="w-type">
            <option v-for="t in OBJECT_TYPES" :key="t" :value="t">{{ t }}</option>
          </select>
          <input v-model="st.left.owner" class="w-own" placeholder="Owner" />
          <input v-model="st.left.objectName" class="w-obj" placeholder="Object name" />
          <select v-if="st.left.objectType === 'PACKAGE' || st.left.objectType === 'TYPE'" v-model="st.left.section" class="w-sec">
            <option value="spec">Spec</option>
            <option value="body">Body</option>
          </select>
          <button :disabled="st.loading" @click="prog.loadDiffSide(tabId, 'left')">Load</button>
        </template>

        <template v-else-if="st.left.mode === 'file'">
          <span class="mono path-lbl">{{ st.left.filePath || 'No file chosen' }}</span>
          <button :disabled="st.loading" @click="prog.loadDiffSide(tabId, 'left')">Open File...</button>
        </template>

        <span v-else class="muted mono">{{ st.left.label || 'Paste or type directly below' }}</span>
      </div>

      <div class="side-box">
        <span class="side-tag">Right:</span>
        <select v-model="st.right.mode">
          <option value="tab">Buffer / Paste</option>
          <option value="db">DB Connection</option>
          <option value="file">Local File</option>
        </select>

        <template v-if="st.right.mode === 'db'">
          <select v-model.number="st.right.profileId">
            <option :value="0">-- Connection --</option>
            <option v-for="c in connStore.connections" :key="c.id" :value="c.id">
              [{{ c.envTag }}] {{ c.name }}
            </option>
          </select>
          <select v-model="st.right.objectType" class="w-type">
            <option v-for="t in OBJECT_TYPES" :key="t" :value="t">{{ t }}</option>
          </select>
          <input v-model="st.right.owner" class="w-own" placeholder="Owner" />
          <input v-model="st.right.objectName" class="w-obj" placeholder="Object name" />
          <select v-if="st.right.objectType === 'PACKAGE' || st.right.objectType === 'TYPE'" v-model="st.right.section" class="w-sec">
            <option value="spec">Spec</option>
            <option value="body">Body</option>
          </select>
          <button :disabled="st.loading" @click="prog.loadDiffSide(tabId, 'right')">Load</button>
        </template>

        <template v-else-if="st.right.mode === 'file'">
          <span class="mono path-lbl">{{ st.right.filePath || 'No file chosen' }}</span>
          <button :disabled="st.loading" @click="prog.loadDiffSide(tabId, 'right')">Open File...</button>
        </template>

        <span v-else class="muted mono">{{ st.right.label || 'Paste or type directly below' }}</span>
      </div>

      <div class="diff-toolbar">
        <button class="primary" :disabled="st.loading" @click="compareBoth">Compare</button>
        <button @click="swapSides"><AppIcon name="swap" :size="12" /> Swap</button>
        <button @click="clearBoth">Clear</button>
        <label class="chk">
          <input v-model="st.ignoreWhitespace" type="checkbox" /> Ignore Whitespace
        </label>
        <label class="chk">
          <input v-model="st.ignoreCase" type="checkbox" /> Ignore Case
        </label>
        <label class="chk">
          <input v-model="st.sideBySide" type="checkbox" /> Side-by-Side
        </label>
        <button @click="viewerRef?.stepDiff(-1)"><AppIcon name="arrow-up" :size="12" /> Prev Diff</button>
        <button @click="viewerRef?.stepDiff(1)"><AppIcon name="arrow-down" :size="12" /> Next Diff</button>
        <div class="spacer"></div>
        <span class="muted mono">{{ st.statusMsg }}</span>
      </div>
    </div>

    <div class="diff-body">
      <MonacoDiffViewer
        ref="viewerRef"
        :original-text="st.left.text"
        :modified-text="st.right.text"
        :original-editable="st.left.mode === 'tab'"
        :modified-editable="st.right.mode === 'tab'"
        :theme="connStore.settings.theme"
        :ignore-whitespace="st.ignoreWhitespace"
        :ignore-case="st.ignoreCase"
        :side-by-side="st.sideBySide"
        @update:original-text="(v) => { st.left.text = v }"
        @update:modified-text="(v) => { st.right.text = v }"
      />
    </div>
  </div>
</template>

<style scoped>
.diffwin {
  display: flex;
  flex-direction: column;
  height: 100%;
  width: 100%;
  min-height: 0;
}
.diff-controls {
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  padding: 4px 6px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.side-box {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}
.side-tag {
  width: 38px;
  font-weight: 600;
  font-size: 11px;
}
.w-type {
  width: 105px;
}
.w-own {
  width: 90px;
}
.w-obj {
  width: 150px;
}
.w-sec {
  width: 65px;
}
.path-lbl {
  font-size: 11px;
  max-width: 280px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.diff-toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding-top: 2px;
  border-top: 1px solid var(--border-color);
}
.chk {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 11px;
  cursor: pointer;
}
.chk input {
  height: auto;
}
.spacer {
  flex: 1;
}
.muted {
  color: var(--text-muted);
  font-size: 11px;
}
.diff-body {
  flex: 1;
  min-height: 0;
}
</style>
