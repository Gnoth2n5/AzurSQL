<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { azurApi, type ObjectItem, type PackageMemberHint } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { OBJECT_GROUPS, useBrowserStore } from '../../stores/browserStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import { useDialogStore } from '../../stores/dialogStore'
import { useToastStore } from '../../stores/toastStore'

const connStore = useConnectionStore()
const browser = useBrowserStore()
const workspace = useWorkspaceStore()
const prog = useProgramStore()
const testStore = useTestStore()
const dialog = useDialogStore()
const toast = useToastStore()

const pkgMemberModal = ref<{ open: boolean; owner: string; pkgName: string; members: PackageMemberHint[] }>({
  open: false,
  owner: '',
  pkgName: '',
  members: []
})

const activeSession = computed(() => connStore.activeTab?.session ?? null)
const tabId = computed(() => connStore.activeTabId)

const ctxMenu = ref<{ open: boolean; x: number; y: number; item: ObjectItem | null }>({
  open: false,
  x: 0,
  y: 0,
  item: null
})

watch(
  () => [activeSession.value?.tabId, activeSession.value?.status, activeSession.value?.profileId] as const,
  ([tId, status, profId]) => {
    if (tId && status === 'connected') {
      browser.refreshOwnersAndMeta(tId, profId ?? 0)
      browser.reloadExpandedGroups(tId)
    }
  },
  { immediate: true }
)

function onOwnerOrFilterApply() {
  if (!activeSession.value || activeSession.value.status !== 'connected') return
  browser.reloadExpandedGroups(tabId.value)
}

function applySavedFilter(ev: Event) {
  const id = Number((ev.target as HTMLSelectElement).value)
  const flt = browser.filters.find((f) => f.id === id)
  if (!flt) return
  browser.ownerScope = flt.ownerScope
  browser.nameFilter = flt.namePattern
  onOwnerOrFilterApply()
}

async function saveCurrentFilter() {
  const name = await dialog.prompt({
    title: 'Save Filter Preset',
    message: 'Enter filter preset name:',
    placeholder: 'e.g. LMS Tables',
    confirmLabel: 'Save'
  })
  if (!name?.trim()) return
  await azurApi.saveFilter({
    id: 0,
    name: name.trim(),
    ownerScope: browser.ownerScope,
    namePattern: browser.nameFilter,
    whereClause: ''
  })
  browser.filters = await azurApi.listFilters()
  toast.success(`Filter preset "${name.trim()}" saved.`)
}

function onDragStart(text: string, e: DragEvent) {
  e.dataTransfer?.setData('text/plain', text)
}

function openContextMenu(item: ObjectItem, e: MouseEvent) {
  e.preventDefault()
  ctxMenu.value = { open: true, x: e.clientX, y: e.clientY, item }
  const close = () => {
    ctxMenu.value.open = false
    window.removeEventListener('click', close)
  }
  setTimeout(() => window.addEventListener('click', close), 0)
}

function qualified(item: ObjectItem) {
  return item.owner ? `${item.owner}.${item.objectName}` : item.objectName
}

function isFav(item: ObjectItem) {
  return browser.favorites.some(
    (f) => f.owner === item.owner && f.objectType === item.objectType && f.objectName === item.objectName
  )
}

function ctxQueryData(item: ObjectItem) {
  workspace.openSqlInNewTab(
    item.objectName,
    `SELECT t.*, t.rowid\n  FROM ${qualified(item)} t\n WHERE ROWNUM <= 200;`,
    true
  )
}

function ctxEditData(item: ObjectItem) {
  workspace.openSqlInNewTab(
    `Edit: ${item.objectName}`,
    `SELECT t.*, t.rowid\n  FROM ${qualified(item)} t\n FOR UPDATE;`,
    true
  )
}

function ctxDescribe(item: ObjectItem) {
  workspace.openSqlInNewTab(
    `Desc: ${item.objectName}`,
    `SELECT column_id, column_name, data_type, data_length, nullable\n  FROM all_tab_columns\n WHERE owner = '${item.owner}' AND table_name = '${item.objectName}'\n ORDER BY column_id;`,
    true
  )
}

async function ctxViewDDL(item: ObjectItem) {
  try {
    const ddl = await azurApi.getObjectDDL(tabId.value, item.owner, item.objectType, item.objectName)
    workspace.openSqlInNewTab(`DDL: ${item.objectName}`, ddl + '\n', false)
  } catch (e) {
    browser.browserErr = e instanceof Error ? e.message : String(e)
  }
}

async function ctxRecompile(item: ObjectItem) {
  try {
    const msg = await azurApi.recompileObject(tabId.value, item.owner, item.objectType, item.objectName)
    browser.browserErr = msg
    await browser.reloadExpandedGroups(tabId.value)
  } catch (e) {
    browser.browserErr = e instanceof Error ? e.message : String(e)
  }
}

async function ctxToggleFavorite(item: ObjectItem) {
  const profId = activeSession.value?.profileId ?? 0
  if (isFav(item)) {
    await azurApi.removeFavorite(profId, item.owner, item.objectType, item.objectName)
  } else {
    await azurApi.addFavorite({
      id: 0,
      profileId: profId,
      owner: item.owner,
      objectType: item.objectType,
      objectName: item.objectName
    })
  }
  browser.favorites = await azurApi.listFavorites(profId)
}

function isProgramObject(objType: string) {
  return ['VIEW', 'PACKAGE', 'PACKAGE BODY', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'TYPE', 'TYPE BODY'].includes(
    objType.toUpperCase()
  )
}

function onDblClickObject(item: ObjectItem) {
  if (isProgramObject(item.objectType)) {
    prog.openDbObject(item.owner, item.objectType, item.objectName)
  } else if (item.objectType === 'TABLE') {
    ctxQueryData(item)
  }
}

function ctxEditProgram(item: ObjectItem) {
  prog.openDbObject(item.owner, item.objectType, item.objectName)
}

function isTestableObject(objType: string) {
  return ['PROCEDURE', 'FUNCTION', 'PACKAGE', 'PACKAGE BODY'].includes(objType.toUpperCase())
}

async function ctxTestObject(item: ObjectItem) {
  const up = item.objectType.toUpperCase()
  if (up === 'PROCEDURE' || up === 'FUNCTION') {
    await testStore.openTestForObject(item.owner, '', item.objectName)
    return
  }
  const profId = activeSession.value?.profileId ?? 0
  const pk = profId > 0 ? `prof:${profId}` : 'default'
  try {
    const members = await azurApi.getPackageMembers(tabId.value, pk, item.owner, item.objectName)
    if (members.length === 1) {
      await testStore.openTestForObject(item.owner, item.objectName, members[0].memberName)
    } else if (members.length > 1) {
      pkgMemberModal.value = {
        open: true,
        owner: item.owner,
        pkgName: item.objectName,
        members
      }
    } else {
      await testStore.openTestForObject(item.owner, item.objectName, item.objectName)
    }
  } catch (e) {
    browser.browserErr = e instanceof Error ? e.message : String(e)
  }
}

async function pickPackageMemberForTest(m: PackageMemberHint) {
  const { owner, pkgName } = pkgMemberModal.value
  pkgMemberModal.value.open = false
  await testStore.openTestForObject(owner, pkgName, m.memberName)
}

function ctxDiffProgram(item: ObjectItem) {
  prog.openDiffForBrowserObject(item.owner, item.objectType, item.objectName)
}

async function ctxDrop(item: ObjectItem) {
  const ok = await dialog.confirm({
    title: 'Drop Oracle Object',
    message: `DROP ${item.objectType} ${qualified(item)}?\nThis action cannot be undone.`,
    confirmLabel: 'Drop Object',
    tone: 'danger'
  })
  if (!ok) return
  try {
    await azurApi.dropObject(tabId.value, item.owner, item.objectType, item.objectName)
    await browser.reloadExpandedGroups(tabId.value)
    toast.success(`Dropped ${item.objectType} ${qualified(item)}.`)
  } catch (e) {
    browser.browserErr = e instanceof Error ? e.message : String(e)
    toast.error(browser.browserErr)
  }
}
</script>

<template>
  <div class="ob-wrap">
    <div v-if="!activeSession || activeSession.status !== 'connected'" class="ob-empty">
      Connect a tab to browse Oracle objects.
    </div>

    <template v-else>
      <div class="ob-controls">
        <div class="ob-row">
          <select v-model="browser.ownerScope" @change="onOwnerOrFilterApply">
            <option value="MY">My Objects</option>
            <option value="ALL">All Objects</option>
            <option v-for="o in browser.owners" :key="o" :value="o">{{ o }}</option>
          </select>
          <button title="Refresh Browser" @click="onOwnerOrFilterApply">↻</button>
        </div>
        <div class="ob-row">
          <input
            v-model="browser.nameFilter"
            placeholder="Filter name (e.g. PPSFC%)..."
            @keydown.enter="onOwnerOrFilterApply"
          />
          <button title="Apply Filter" @click="onOwnerOrFilterApply">Go</button>
          <button title="Save Filter Preset" @click="saveCurrentFilter">★</button>
        </div>
        <div v-if="browser.filters.length > 0" class="ob-row">
          <select @change="applySavedFilter">
            <option value="">Saved filters...</option>
            <option v-for="f in browser.filters" :key="f.id" :value="f.id">{{ f.name }}</option>
          </select>
        </div>
      </div>

      <div v-if="browser.browserErr" class="ob-msg">{{ browser.browserErr }}</div>

      <div class="ob-tree">
        <!-- Favorites -->
        <div v-if="browser.favorites.length > 0" class="grp-block">
          <div class="grp-hdr">★ Favorites ({{ browser.favorites.length }})</div>
          <div
            v-for="fav in browser.favorites"
            :key="fav.id"
            class="obj-row mono"
            draggable="true"
            @dragstart="onDragStart(fav.owner ? `${fav.owner}.${fav.objectName}` : fav.objectName, $event)"
            @contextmenu="openContextMenu({ owner: fav.owner, objectName: fav.objectName, objectType: fav.objectType, status: 'VALID' }, $event)"
          >
            <span class="type-tag">{{ fav.objectType.slice(0, 3) }}</span>
            <span class="obj-name">{{ fav.objectName }}</span>
          </div>
        </div>

        <!-- Standard PL/SQL Dev Object Groups -->
        <div v-for="grp in OBJECT_GROUPS" :key="grp" class="grp-block">
          <div class="grp-hdr" @click="browser.toggleGroup(tabId, grp)">
            <span>{{ browser.expandedGroups[grp] ? '▾' : '▸' }} {{ grp }}</span>
            <span v-if="browser.loadingGroup === grp" class="muted">...</span>
            <span v-else-if="browser.objectsByGroup[grp]" class="muted">
              ({{ browser.objectsByGroup[grp].length }})
            </span>
          </div>

          <template v-if="browser.expandedGroups[grp]">
            <div v-for="it in browser.objectsByGroup[grp] || []" :key="it.owner + '.' + it.objectName + ':' + it.objectType">
              <div
                class="obj-row mono"
                :class="{ invalid: it.status && it.status !== 'VALID' && it.status !== 'SCHEDULED' && it.status !== 'DISABLED' }"
                draggable="true"
                @dragstart="onDragStart(qualified(it), $event)"
                @dblclick="onDblClickObject(it)"
                @contextmenu="openContextMenu(it, $event)"
              >
                <span
                  v-if="it.objectType === 'TABLE' || it.objectType === 'VIEW'"
                  class="exp-btn"
                  @click.stop="browser.toggleTable(it.owner, it.objectName)"
                >
                  {{ browser.expandedTables[browser.tableKey(it.owner, it.objectName)] ? '▾' : '▸' }}
                </span>
                <span v-else class="exp-spacer"></span>

                <span class="obj-name" :title="qualified(it) + ' (' + it.status + ')'">
                  {{ browser.ownerScope === 'ALL' ? `${it.owner}.${it.objectName}` : it.objectName }}
                </span>
              </div>

              <!-- Table sub-nodes: Columns, Indexes, Constraints, Triggers, Referenced by -->
              <div
                v-if="(it.objectType === 'TABLE' || it.objectType === 'VIEW') && browser.expandedTables[browser.tableKey(it.owner, it.objectName)]"
                class="sub-block"
              >
                <div
                  v-for="sub in (['columns', 'indexes', 'constraints', 'triggers', 'references'] as const)"
                  :key="sub"
                >
                  <div class="sub-hdr" @click="browser.toggleTableSubCat(tabId, it.owner, it.objectName, sub)">
                    {{ browser.expandedSubCats[browser.tableKey(it.owner, it.objectName) + ':' + sub] ? '▾' : '▸' }}
                    {{ sub === 'references' ? 'Referenced by' : sub.charAt(0).toUpperCase() + sub.slice(1) }}
                  </div>

                  <template v-if="browser.expandedSubCats[browser.tableKey(it.owner, it.objectName) + ':' + sub]">
                    <template v-if="sub === 'columns'">
                      <div
                        v-for="col in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.columns || []"
                        :key="col.columnName"
                        class="leaf-row mono"
                        draggable="true"
                        @dragstart="onDragStart(col.columnName, $event)"
                      >
                        <span v-if="col.isPk" class="pk-mark">PK</span>
                        <span>{{ col.columnName }}</span>
                        <span class="muted">{{ col.dataType }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'indexes'">
                      <div
                        v-for="ix in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.indexes || []"
                        :key="ix.indexName"
                        class="leaf-row mono"
                      >
                        <span>{{ ix.indexName }} ({{ ix.columns }})</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'constraints'">
                      <div
                        v-for="cs in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.constraints || []"
                        :key="cs.constraintName"
                        class="leaf-row mono"
                      >
                        <span>[{{ cs.constraintType }}] {{ cs.constraintName }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'triggers'">
                      <div
                        v-for="tr in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.triggers || []"
                        :key="tr.objectName"
                        class="leaf-row mono"
                      >
                        <span>{{ tr.objectName }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'references'">
                      <div
                        v-for="rf in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.references || []"
                        :key="rf.owner + '.' + rf.objectName"
                        class="leaf-row mono"
                      >
                        <span>{{ rf.objectType }} {{ rf.owner }}.{{ rf.objectName }}</span>
                      </div>
                    </template>
                  </template>
                </div>
              </div>
            </div>
          </template>
        </div>
      </div>
    </template>

    <!-- Context Menu -->
    <div v-if="ctxMenu.open && ctxMenu.item" class="ctx-menu" :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }">
      <div
        v-if="ctxMenu.item.objectType === 'TABLE' || ctxMenu.item.objectType === 'VIEW'"
        class="ctx-item"
        @click="ctxQueryData(ctxMenu.item)"
      >
        Query Data (ROWID)
      </div>
      <div
        v-if="ctxMenu.item.objectType === 'TABLE'"
        class="ctx-item"
        @click="ctxEditData(ctxMenu.item)"
      >
        Edit Data (FOR UPDATE)
      </div>
      <div
        v-if="ctxMenu.item.objectType === 'TABLE' || ctxMenu.item.objectType === 'VIEW'"
        class="ctx-item"
        @click="browser.openTableInspector(ctxMenu.item.owner, ctxMenu.item.objectType, ctxMenu.item.objectName, tabId)"
      >
        View / Edit Table...
      </div>
      <div
        v-if="ctxMenu.item.objectType === 'TABLE' || ctxMenu.item.objectType === 'VIEW'"
        class="ctx-item"
        @click="ctxDescribe(ctxMenu.item)"
      >
        Describe Columns
      </div>
      <div class="ctx-item" @click="ctxViewDDL(ctxMenu.item)">View DDL</div>
      <div
        v-if="isProgramObject(ctxMenu.item.objectType)"
        class="ctx-item"
        @click="ctxEditProgram(ctxMenu.item)"
      >
        Edit Source (Program Window)
      </div>
      <div
        v-if="isTestableObject(ctxMenu.item.objectType)"
        class="ctx-item"
        @click="ctxTestObject(ctxMenu.item)"
      >
        Test (Generate Script)...
      </div>
      <div
        v-if="isProgramObject(ctxMenu.item.objectType)"
        class="ctx-item"
        @click="ctxDiffProgram(ctxMenu.item)"
      >
        Compare (Diff)...
      </div>
      <div
        v-if="['VIEW', 'PACKAGE', 'PACKAGE BODY', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'TYPE'].includes(ctxMenu.item.objectType)"
        class="ctx-item"
        @click="ctxRecompile(ctxMenu.item)"
      >
        Recompile
      </div>
      <div class="ctx-item" @click="ctxToggleFavorite(ctxMenu.item)">
        {{ isFav(ctxMenu.item) ? 'Remove Favorite' : 'Add to Favorites' }}
      </div>
      <div class="ctx-sep"></div>
      <div class="ctx-item danger" @click="ctxDrop(ctxMenu.item)">Drop {{ ctxMenu.item.objectType }}...</div>
    </div>

    <!-- Package Member Picker Modal for Test Window -->
    <div v-if="pkgMemberModal.open" class="pkg-modal-bg" @mousedown.self="pkgMemberModal.open = false">
      <div v-draggable-modal class="pkg-modal">
        <div class="pkg-modal-hdr">
          <span>Select {{ pkgMemberModal.pkgName }} Member to Test</span>
          <button @click="pkgMemberModal.open = false">×</button>
        </div>
        <div class="pkg-modal-list">
          <div
            v-for="(m, i) in pkgMemberModal.members"
            :key="m.memberName + ':' + i"
            class="pkg-member-row mono"
            @click="pickPackageMemberForTest(m)"
          >
            <span class="type-tag">{{ m.kind }}</span>
            <span>{{ m.memberName }}{{ m.signature }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ob-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: var(--sb-bg);
  color: var(--sb-text);
}
.ob-empty {
  padding: 16px 12px;
  color: var(--sb-muted);
  text-align: center;
}
.ob-controls {
  padding: 6px;
  border-bottom: 1px solid var(--sb-border);
  background: var(--sb-deep);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.ob-row {
  display: flex;
  gap: 4px;
}
.ob-row select,
.ob-row input {
  flex: 1;
  min-width: 0;
  background: var(--sb-bg);
  color: var(--sb-text);
  border-color: var(--sb-border);
}
.ob-row button {
  background: var(--sb-bg);
  color: var(--sb-text);
  border-color: var(--sb-border);
}
.ob-row button:hover:not(:disabled) {
  background: var(--sb-hover);
  border-color: var(--accent-lime);
}
.ob-msg {
  padding: 4px 8px;
  font-size: 10px;
  background: var(--sb-deep);
  border-bottom: 1px solid var(--sb-border);
  color: var(--accent-lime);
}
.ob-tree {
  flex: 1;
  overflow-y: auto;
  padding: 2px 0;
}
.grp-hdr {
  padding: 4px 8px;
  font-weight: 600;
  font-size: 11px;
  cursor: pointer;
  background: var(--sb-deep);
  color: var(--sb-text);
  border-bottom: 1px solid var(--sb-border);
  display: flex;
  justify-content: space-between;
}
.grp-hdr:hover {
  background: var(--sb-hover);
}
.obj-row {
  display: flex;
  align-items: center;
  padding: 3px 6px;
  cursor: pointer;
  font-size: 11px;
  color: var(--sb-text);
}
.obj-row:hover {
  background: var(--sb-hover);
}
.obj-row.invalid .obj-name {
  color: #F47A7A;
}
.exp-btn {
  width: 14px;
  display: inline-block;
  text-align: center;
  color: var(--accent-lime);
}
.exp-spacer {
  width: 14px;
  display: inline-block;
}
.obj-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sub-block {
  padding-left: 16px;
  background: rgba(0, 0, 0, 0.14);
}
.sub-hdr {
  padding: 2px 4px;
  font-size: 11px;
  color: var(--sb-muted);
  cursor: pointer;
}
.sub-hdr:hover {
  background: var(--sb-hover);
  color: var(--sb-text);
}
.leaf-row {
  padding: 2px 6px 2px 14px;
  font-size: 10px;
  display: flex;
  gap: 5px;
  color: var(--sb-text);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pk-mark {
  color: var(--accent-lime);
  font-weight: 700;
}
.type-tag {
  font-size: 9px;
  color: var(--sb-muted);
  margin-right: 4px;
}
.muted {
  color: var(--sb-muted);
}
.ctx-menu {
  position: fixed;
  z-index: 80;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 4px 14px rgba(0, 0, 0, 0.25);
  min-width: 175px;
  padding: 3px 0;
}
.ctx-item {
  padding: 5px 10px;
  font-size: 11px;
  cursor: pointer;
}
.ctx-item:hover {
  background: var(--bg-selected);
}
.ctx-item.danger {
  color: var(--danger);
}
.ctx-sep {
  border-top: 1px solid var(--border-color);
  margin: 2px 0;
}
.pkg-modal-bg {
  position: fixed;
  inset: 0;
  z-index: 95;
  background: rgba(0, 0, 0, 0.42);
  display: flex;
  align-items: center;
  justify-content: center;
}
.pkg-modal {
  width: 440px;
  max-height: 60vh;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  display: flex;
  flex-direction: column;
}
.pkg-modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-weight: 600;
}
.pkg-modal-list {
  overflow-y: auto;
  max-height: 300px;
}
.pkg-member-row {
  padding: 5px 8px;
  border-bottom: 1px solid var(--border-color);
  cursor: pointer;
  font-size: 11px;
}
.pkg-member-row:hover {
  background: var(--bg-selected);
}
</style>
