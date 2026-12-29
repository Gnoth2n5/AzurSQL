<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { azurApi, type BrowserFilter, type ObjectItem, type PackageMemberHint } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { OBJECT_GROUPS, useBrowserStore } from '../../stores/browserStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import { useImportStore } from '../../stores/importStore'
import { useDialogStore } from '../../stores/dialogStore'
import { useToastStore } from '../../stores/toastStore'

const connStore = useConnectionStore()
const browser = useBrowserStore()
const workspace = useWorkspaceStore()
const prog = useProgramStore()
const testStore = useTestStore()
const importStore = useImportStore()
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
const selectedKey = ref('')
const favExpanded = ref(false)
const presetOpen = ref(false)
const presetWrapRef = ref<HTMLElement | null>(null)
const busyAction = ref(false)
let filterDebounce: number | null = null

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
  if (filterDebounce !== null) {
    window.clearTimeout(filterDebounce)
    filterDebounce = null
  }
  if (!activeSession.value || activeSession.value.status !== 'connected') return
  void browser.reloadExpandedGroups(tabId.value)
}

function scheduleFilterReload() {
  if (filterDebounce !== null) {
    window.clearTimeout(filterDebounce)
  }
  filterDebounce = window.setTimeout(() => {
    filterDebounce = null
    if (activeSession.value?.status === 'connected') {
      void browser.reloadExpandedGroups(tabId.value)
    }
  }, 280)
}

function clearFilter() {
  if (!browser.nameFilter) return
  browser.nameFilter = ''
  onOwnerOrFilterApply()
}

function applySavedFilter(flt: BrowserFilter) {
  browser.ownerScope = flt.ownerScope
  browser.nameFilter = flt.namePattern
  presetOpen.value = false
  onOwnerOrFilterApply()
}

async function deleteSavedFilter(flt: BrowserFilter) {
  await azurApi.deleteFilter(flt.id)
  browser.filters = await azurApi.listFilters()
  toast.info(`Deleted preset "${flt.name}".`)
}

async function saveCurrentFilter() {
  presetOpen.value = false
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

function onDocMouseDown(ev: MouseEvent) {
  if (presetOpen.value && presetWrapRef.value && !presetWrapRef.value.contains(ev.target as Node)) {
    presetOpen.value = false
  }
}

function togglePresetPopover() {
  presetOpen.value = !presetOpen.value
  if (presetOpen.value) {
    window.addEventListener('mousedown', onDocMouseDown)
  } else {
    window.removeEventListener('mousedown', onDocMouseDown)
  }
}

function closeMenus() {
  ctxMenu.value.open = false
  window.removeEventListener('click', closeMenus)
}

function onObKeyDown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (pkgMemberModal.value.open) {
    pkgMemberModal.value.open = false
    e.preventDefault()
    e.stopPropagation()
  } else if (presetOpen.value) {
    presetOpen.value = false
    window.removeEventListener('mousedown', onDocMouseDown)
    e.preventDefault()
  } else if (ctxMenu.value.open) {
    closeMenus()
    e.preventDefault()
  }
}

onMounted(() => window.addEventListener('keydown', onObKeyDown, true))

onUnmounted(() => {
  window.removeEventListener('keydown', onObKeyDown, true)
  if (filterDebounce !== null) {
    window.clearTimeout(filterDebounce)
  }
  window.removeEventListener('mousedown', onDocMouseDown)
  window.removeEventListener('click', closeMenus)
})

function onDragStart(text: string, e: DragEvent) {
  e.dataTransfer?.setData('text/plain', text)
}

function openContextMenu(item: ObjectItem, e: MouseEvent) {
  e.preventDefault()
  selectedKey.value = itemKey(item)
  const menuW = 190
  const menuH = 290
  const x = Math.min(e.clientX, Math.max(4, window.innerWidth - menuW))
  const y = Math.min(e.clientY, Math.max(4, window.innerHeight - menuH))
  ctxMenu.value = { open: true, x, y, item }
  window.removeEventListener('click', closeMenus)
  setTimeout(() => window.addEventListener('click', closeMenus), 0)
}

function itemKey(item: ObjectItem) {
  return `${item.owner}.${item.objectName}:${item.objectType}`
}

function qualified(item: ObjectItem) {
  return item.owner ? `${item.owner}.${item.objectName}` : item.objectName
}

function isInvalidStatus(status: string | undefined) {
  return Boolean(status && status !== 'VALID' && status !== 'SCHEDULED' && status !== 'DISABLED')
}

function isFav(item: ObjectItem) {
  return browser.favorites.some(
    (f) => f.owner === item.owner && f.objectType === item.objectType && f.objectName === item.objectName
  )
}

function iconColorForType(label: string): string {
  const up = label.toUpperCase()
  if (up.startsWith('TABLE')) return '#65B8D9'
  if (up.startsWith('VIEW')) return '#7EC8A0'
  if (up.startsWith('PACKAGE')) return '#D6A65F'
  if (up.startsWith('PROCEDURE')) return '#A3C962'
  if (up.startsWith('FUNCTION')) return '#8CC63E'
  if (up.startsWith('TRIGGER')) return '#E08B5A'
  if (up.startsWith('TYPE')) return '#B497D6'
  if (up.startsWith('SEQUENCE')) return '#7AA6DA'
  if (up.startsWith('SYNONYM')) return '#94B0B7'
  if (up.startsWith('INDEX')) return '#E5C07B'
  if (up.startsWith('DB LINK')) return '#62B6CB'
  if (up.startsWith('JOB')) return '#E06C75'
  return '#8CA3A8'
}

function subCatCount(owner: string, name: string, sub: 'columns' | 'indexes' | 'constraints' | 'triggers' | 'references') {
  const list = browser.tableSubMeta[browser.tableKey(owner, name)]?.[sub]
  return list ? list.length : null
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
  if (busyAction.value) return
  busyAction.value = true
  try {
    const ddl = await azurApi.getObjectDDL(tabId.value, item.owner, item.objectType, item.objectName)
    workspace.openSqlInNewTab(`DDL: ${item.objectName}`, ddl + '\n', false)
  } catch (e) {
    toast.error('Load DDL failed: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    busyAction.value = false
  }
}

async function ctxRecompile(item: ObjectItem) {
  if (busyAction.value) return
  busyAction.value = true
  try {
    const msg = await azurApi.recompileObject(tabId.value, item.owner, item.objectType, item.objectName)
    toast.success(msg || `Recompiled ${qualified(item)}.`)
    await browser.reloadExpandedGroups(tabId.value)
  } catch (e) {
    toast.error('Recompile failed: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    busyAction.value = false
  }
}

async function ctxToggleFavorite(item: ObjectItem) {
  const profId = activeSession.value?.profileId ?? 0
  if (isFav(item)) {
    await azurApi.removeFavorite(profId, item.owner, item.objectType, item.objectName)
    toast.info(`Removed ${item.objectName} from Favorites.`)
  } else {
    await azurApi.addFavorite({
      id: 0,
      profileId: profId,
      owner: item.owner,
      objectType: item.objectType,
      objectName: item.objectName
    })
    toast.success(`Added ${item.objectName} to Favorites.`)
  }
  browser.favorites = await azurApi.listFavorites(profId)
}

function isRelationObject(objType: string) {
  const up = objType.toUpperCase()
  return up === 'TABLE' || up === 'VIEW'
}

function isProgramObject(objType: string) {
  return ['VIEW', 'PACKAGE', 'PACKAGE BODY', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'TYPE', 'TYPE BODY'].includes(
    objType.toUpperCase()
  )
}

function onDblClickObject(item: ObjectItem) {
  selectedKey.value = itemKey(item)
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
  if (busyAction.value) return
  busyAction.value = true
  try {
    const up = item.objectType.toUpperCase()
    if (up === 'PROCEDURE' || up === 'FUNCTION') {
      await testStore.openTestForObject(item.owner, '', item.objectName)
      return
    }
    const pk = prog.profileKeyForTab(tabId.value)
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
    toast.error('Load package members failed: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    busyAction.value = false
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
    toast.error('Drop failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}
</script>

<template>
  <div class="ob-wrap">
    <div v-if="!activeSession || activeSession.status !== 'connected'" class="ob-empty">
      Connect a tab to browse Oracle objects.
    </div>

    <template v-else>
      <!-- Compact 2-row header matching ConnectionTree -->
      <div class="ob-controls">
        <div class="ob-row">
          <select v-model="browser.ownerScope" class="ob-scope" title="Schema Scope" @change="onOwnerOrFilterApply">
            <option value="MY">My Objects</option>
            <option value="ALL">All Objects</option>
            <option v-for="o in browser.owners" :key="o" :value="o">{{ o }}</option>
          </select>

          <button class="sb-icon-btn" title="Refresh Browser" @click="onOwnerOrFilterApply">
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none">
              <path d="M13 8a5 5 0 11-1.35-3.42" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
              <path d="M13 2.5v3h-3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </button>

          <button class="sb-icon-btn" title="Collapse All" @click="browser.collapseAll()">
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none">
              <path d="M4.5 3.5L8 7l3.5-3.5M4.5 12.5L8 9l3.5 3.5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </button>

          <div ref="presetWrapRef" class="preset-wrap">
            <button
              class="sb-icon-btn"
              :class="{ active: presetOpen }"
              title="Filter Presets"
              @click="togglePresetPopover"
            >
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none">
                <path
                  d="M8 2.2l1.75 3.55 3.92.57-2.84 2.76.67 3.9L8 11.13l-3.5 1.85.67-3.9-2.84-2.76 3.92-.57L8 2.2z"
                  :stroke="browser.filters.length ? '#E6A23C' : 'currentColor'"
                  stroke-width="1.3"
                  stroke-linejoin="round"
                />
              </svg>
            </button>
            <div v-if="presetOpen" class="preset-pop">
              <div class="preset-item preset-save" @click="saveCurrentFilter">+ Save current filter...</div>
              <div v-if="browser.filters.length > 0" class="preset-sep"></div>
              <div v-if="browser.filters.length === 0" class="preset-empty">No saved presets</div>
              <div v-for="flt in browser.filters" :key="flt.id" class="preset-item">
                <span class="preset-name" :title="`${flt.ownerScope} / ${flt.namePattern || '*'}`" @click="applySavedFilter(flt)">
                  {{ flt.name }}
                </span>
                <button class="preset-del" title="Delete preset" @click.stop="deleteSavedFilter(flt)">×</button>
              </div>
            </div>
          </div>
        </div>

        <div class="ob-flt-wrap">
          <svg class="ob-flt-ico" width="11" height="11" viewBox="0 0 16 16" fill="none">
            <circle cx="7" cy="7" r="4.3" stroke="currentColor" stroke-width="1.4" />
            <path d="M10.4 10.4l3.3 3.3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
          </svg>
          <input
            v-model="browser.nameFilter"
            class="ob-flt-in"
            placeholder="Filter name (e.g. PPC00%)..."
            @input="scheduleFilterReload"
            @keydown.enter="onOwnerOrFilterApply"
          />
          <button v-if="browser.nameFilter" class="ob-flt-x" title="Clear Filter" @click="clearFilter">×</button>
        </div>
      </div>

      <div v-if="browser.browserErr" class="ob-err">
        <span>{{ browser.browserErr }}</span>
        <button class="ob-err-x" @click="browser.browserErr = ''">×</button>
      </div>

      <div class="ob-tree">
        <!-- Favorites -->
        <div v-if="browser.favorites.length > 0" class="grp-block">
          <div class="grp-hdr" @click="favExpanded = !favExpanded">
            <span class="fld-chev">{{ favExpanded ? '▾' : '▸' }}</span>
            <svg class="grp-ico" width="13" height="13" viewBox="0 0 16 16" fill="none">
              <path
                d="M8 2.2l1.75 3.55 3.92.57-2.84 2.76.67 3.9L8 11.13l-3.5 1.85.67-3.9-2.84-2.76 3.92-.57L8 2.2z"
                fill="#E6A23C"
                stroke="#C98A2C"
                stroke-width="1"
              />
            </svg>
            <span class="grp-name">Favorites</span>
            <span class="grp-cnt">({{ browser.favorites.length }})</span>
          </div>
          <div v-if="favExpanded" class="grp-children">
            <div
              v-for="fav in browser.favorites"
              :key="fav.id"
              class="obj-row mono"
              :class="{ selected: selectedKey === `${fav.owner}.${fav.objectName}:${fav.objectType}` }"
              draggable="true"
              @click="selectedKey = `${fav.owner}.${fav.objectName}:${fav.objectType}`"
              @dblclick="onDblClickObject({ owner: fav.owner, objectName: fav.objectName, objectType: fav.objectType, status: 'VALID' })"
              @dragstart="onDragStart(fav.owner ? `${fav.owner}.${fav.objectName}` : fav.objectName, $event)"
              @contextmenu="openContextMenu({ owner: fav.owner, objectName: fav.objectName, objectType: fav.objectType, status: 'VALID' }, $event)"
            >
              <span class="exp-spacer"></span>
              <span class="type-dot" :style="{ background: iconColorForType(fav.objectType) }"></span>
              <span class="obj-name" :title="`${fav.owner}.${fav.objectName} (${fav.objectType})`">{{ fav.objectName }}</span>
            </div>
          </div>
        </div>

        <!-- Standard PL/SQL Dev Object Groups -->
        <div v-for="grp in OBJECT_GROUPS" :key="grp" class="grp-block">
          <div class="grp-hdr" @click="browser.toggleGroup(tabId, grp)">
            <span class="fld-chev">{{ browser.expandedGroups[grp] ? '▾' : '▸' }}</span>
            <svg class="grp-ico" width="13" height="13" viewBox="0 0 16 16" fill="none">
              <path
                d="M1.8 4.2h4.2l1.2 1.4h7v7.2H1.8V4.2z"
                :fill="iconColorForType(grp)"
                fill-opacity="0.22"
                :stroke="iconColorForType(grp)"
                stroke-width="1.2"
                stroke-linejoin="round"
              />
            </svg>
            <span class="grp-name">{{ grp }}</span>
            <span v-if="browser.loadingGroup === grp" class="grp-cnt">...</span>
            <span v-else-if="browser.objectsByGroup[grp]" class="grp-cnt">({{ browser.objectsByGroup[grp].length }})</span>
          </div>

          <div v-if="browser.expandedGroups[grp]" class="grp-children">
            <div v-if="browser.loadingGroup !== grp && (browser.objectsByGroup[grp]?.length ?? 0) === 0" class="grp-empty">
              {{ browser.nameFilter.trim() ? 'No matches' : 'Empty' }}
            </div>

            <div
              v-for="it in browser.objectsByGroup[grp] || []"
              :key="itemKey(it)"
            >
              <div
                class="obj-row mono"
                :class="{
                  selected: selectedKey === itemKey(it),
                  invalid: isInvalidStatus(it.status)
                }"
                draggable="true"
                @click="selectedKey = itemKey(it)"
                @dragstart="onDragStart(qualified(it), $event)"
                @dblclick="onDblClickObject(it)"
                @contextmenu="openContextMenu(it, $event)"
              >
                <span
                  v-if="isRelationObject(it.objectType)"
                  class="exp-btn"
                  @click.stop="browser.toggleTable(it.owner, it.objectName)"
                >
                  {{ browser.expandedTables[browser.tableKey(it.owner, it.objectName)] ? '▾' : '▸' }}
                </span>
                <span v-else class="exp-spacer"></span>

                <!-- Mini type icon -->
                <svg v-if="isRelationObject(it.objectType)" class="obj-ico" width="12" height="12" viewBox="0 0 16 16" fill="none">
                  <rect x="2" y="2.5" width="12" height="11" rx="1" :stroke="iconColorForType(it.objectType)" stroke-width="1.3" />
                  <path d="M2 6h12M6.5 6v7.5" :stroke="iconColorForType(it.objectType)" stroke-width="1.1" />
                </svg>
                <span v-else class="type-dot" :style="{ background: isInvalidStatus(it.status) ? 'var(--sb-danger)' : iconColorForType(it.objectType) }"></span>

                <span v-if="isInvalidStatus(it.status) && isRelationObject(it.objectType)" class="inv-dot" title="INVALID"></span>

                <span class="obj-name" :title="`${qualified(it)} (${it.objectType}${it.status ? ', ' + it.status : ''})`">
                  {{ browser.ownerScope === 'ALL' ? `${it.owner}.${it.objectName}` : it.objectName }}
                </span>

                <!-- Hover quick actions -->
                <span class="row-acts">
                  <button
                    v-if="isRelationObject(it.objectType)"
                    class="row-act-btn"
                    title="Query Data (ROWID)"
                    @click.stop="ctxQueryData(it)"
                  >
                    <svg width="10" height="10" viewBox="0 0 16 16" fill="none">
                      <path d="M4.5 3l8.5 5-8.5 5V3z" fill="currentColor" />
                    </svg>
                  </button>
                  <button
                    v-if="isRelationObject(it.objectType)"
                    class="row-act-btn"
                    title="View / Edit Table"
                    @click.stop="browser.openTableInspector(it.owner, it.objectType, it.objectName, tabId)"
                  >
                    <svg width="10" height="10" viewBox="0 0 16 16" fill="none">
                      <rect x="2" y="2.5" width="12" height="11" stroke="currentColor" stroke-width="1.4" />
                      <path d="M2 6.5h12M8 6.5v7" stroke="currentColor" stroke-width="1.2" />
                    </svg>
                  </button>
                  <button
                    v-if="!isRelationObject(it.objectType) && isProgramObject(it.objectType)"
                    class="row-act-btn"
                    title="Edit Source"
                    @click.stop="ctxEditProgram(it)"
                  >
                    <svg width="10" height="10" viewBox="0 0 16 16" fill="none">
                      <path d="M11 2.5l2.5 2.5L6 12.5H3.5V10L11 2.5z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" />
                    </svg>
                  </button>
                  <button
                    class="row-act-btn"
                    title="View DDL"
                    @click.stop="ctxViewDDL(it)"
                  >
                    <svg width="10" height="10" viewBox="0 0 16 16" fill="none">
                      <path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
                    </svg>
                  </button>
                </span>
              </div>

              <!-- Table sub-nodes: Columns, Indexes, Constraints, Triggers, Referenced by -->
              <div
                v-if="isRelationObject(it.objectType) && browser.expandedTables[browser.tableKey(it.owner, it.objectName)]"
                class="sub-block"
              >
                <div
                  v-for="sub in (['columns', 'indexes', 'constraints', 'triggers', 'references'] as const)"
                  :key="sub"
                >
                  <div class="sub-hdr" @click="browser.toggleTableSubCat(tabId, it.owner, it.objectName, sub)">
                    <span class="fld-chev">{{ browser.expandedSubCats[browser.tableKey(it.owner, it.objectName) + ':' + sub] ? '▾' : '▸' }}</span>
                    <span class="sub-label">{{ sub === 'references' ? 'Referenced by' : sub.charAt(0).toUpperCase() + sub.slice(1) }}</span>
                    <span v-if="subCatCount(it.owner, it.objectName, sub) !== null" class="grp-cnt">
                      ({{ subCatCount(it.owner, it.objectName, sub) }})
                    </span>
                  </div>

                  <div
                    v-if="browser.expandedSubCats[browser.tableKey(it.owner, it.objectName) + ':' + sub]"
                    class="leaf-group"
                  >
                    <template v-if="sub === 'columns'">
                      <div
                        v-for="col in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.columns || []"
                        :key="col.columnName"
                        class="leaf-row mono"
                        :title="`${col.columnName} ${col.dataType}${col.nullable ? '' : ' NOT NULL'}${col.comments ? '\n' + col.comments : ''}`"
                        draggable="true"
                        @dragstart="onDragStart(col.columnName, $event)"
                      >
                        <span v-if="col.isPk" class="pk-mark">PK</span>
                        <span class="leaf-name">{{ col.columnName }}</span>
                        <span class="leaf-type">{{ col.dataType }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'indexes'">
                      <div
                        v-for="ix in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.indexes || []"
                        :key="ix.indexName"
                        class="leaf-row mono"
                        :title="`${ix.indexName} (${ix.columns})`"
                      >
                        <span class="leaf-name">{{ ix.indexName }}</span>
                        <span class="leaf-type">{{ ix.columns }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'constraints'">
                      <div
                        v-for="cs in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.constraints || []"
                        :key="cs.constraintName"
                        class="leaf-row mono"
                        :title="`[${cs.constraintType}] ${cs.constraintName}`"
                      >
                        <span class="pk-mark">{{ cs.constraintType }}</span>
                        <span class="leaf-name">{{ cs.constraintName }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'triggers'">
                      <div
                        v-for="tr in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.triggers || []"
                        :key="tr.objectName"
                        class="leaf-row mono"
                      >
                        <span class="leaf-name">{{ tr.objectName }}</span>
                      </div>
                    </template>
                    <template v-else-if="sub === 'references'">
                      <div
                        v-for="rf in browser.tableSubMeta[browser.tableKey(it.owner, it.objectName)]?.references || []"
                        :key="rf.owner + '.' + rf.objectName"
                        class="leaf-row mono"
                      >
                        <span class="leaf-type">{{ rf.objectType.slice(0, 3) }}</span>
                        <span class="leaf-name">{{ rf.owner }}.{{ rf.objectName }}</span>
                      </div>
                    </template>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>

    <!-- Context Menu -->
    <Teleport to="body">
      <div v-if="ctxMenu.open && ctxMenu.item" class="ctx-menu" :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }">
      <div
        v-if="isRelationObject(ctxMenu.item.objectType)"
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
        v-if="ctxMenu.item.objectType === 'TABLE'"
        class="ctx-item"
        @click="importStore.openStandalone({ owner: ctxMenu.item.owner, tableName: ctxMenu.item.objectName }); ctxMenu.open = false"
      >
        Import Data (Excel / CSV)...
      </div>
      <div
        v-if="isRelationObject(ctxMenu.item.objectType)"
        class="ctx-item"
        @click="browser.openTableInspector(ctxMenu.item.owner, ctxMenu.item.objectType, ctxMenu.item.objectName, tabId)"
      >
        View / Edit Table...
      </div>
      <div
        v-if="isRelationObject(ctxMenu.item.objectType)"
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
    </Teleport>

    <!-- Package Member Picker Modal for Test Window -->
    <div v-if="pkgMemberModal.open" class="pkg-modal-bg" @mousedown.self="pkgMemberModal.open = false">
      <div v-draggable-modal.resizable class="pkg-modal" role="dialog" aria-modal="true" aria-label="Select Package Member">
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
  user-select: none;
}
.ob-empty {
  padding: 16px 12px;
  color: var(--sb-muted);
  text-align: center;
  font-size: 11px;
}
.ob-controls {
  padding: 4px 5px;
  border-bottom: 1px solid var(--sb-border);
  background: var(--sb-deep);
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.ob-row {
  display: flex;
  align-items: center;
  gap: 2px;
}
.ob-scope {
  flex: 1;
  min-width: 0;
  height: 20px;
  font-size: 11px;
  background: var(--sb-bg);
  color: var(--sb-text);
  border: 1px solid var(--sb-border);
  border-radius: 2px;
  padding: 0 4px;
}
.sb-icon-btn {
  width: 20px;
  height: 20px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 2px;
  background: transparent;
  color: var(--sb-text);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.sb-icon-btn:hover,
.sb-icon-btn.active {
  background: var(--sb-hover);
  border-color: var(--sb-border);
}
.preset-wrap {
  position: relative;
}
.preset-pop {
  position: absolute;
  top: 22px;
  right: 0;
  z-index: var(--z-dropdown);
  min-width: 175px;
  max-width: 240px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.28);
  padding: 3px 0;
}
.preset-item {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 4px 8px;
  font-size: 11px;
  cursor: pointer;
}
.preset-item:hover {
  background: var(--bg-selected);
}
.preset-save {
  color: var(--accent);
  font-weight: 600;
}
.preset-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.preset-del {
  width: 16px;
  height: 16px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--text-muted);
}
.preset-del:hover {
  color: var(--danger);
}
.preset-sep {
  border-top: 1px solid var(--border-color);
  margin: 2px 0;
}
.preset-empty {
  padding: 5px 8px;
  font-size: 10.5px;
  font-style: italic;
  color: var(--text-muted);
}
.ob-flt-wrap {
  position: relative;
  display: flex;
  align-items: center;
}
.ob-flt-ico {
  position: absolute;
  left: 5px;
  color: var(--sb-muted);
  pointer-events: none;
}
.ob-flt-in {
  width: 100%;
  height: 20px;
  padding: 0 18px 0 20px;
  font-size: 11px;
  background: var(--sb-bg);
  color: var(--sb-text);
  border: 1px solid var(--sb-border);
  border-radius: 2px;
}
.ob-flt-in::placeholder {
  color: var(--sb-muted);
}
.ob-flt-x {
  position: absolute;
  right: 2px;
  width: 15px;
  height: 15px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--sb-muted);
  font-size: 11px;
}
.ob-flt-x:hover {
  color: var(--sb-text-strong);
}
.ob-err {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  padding: 3px 6px;
  font-size: 11px;
  background: var(--danger-bg);
  border-bottom: 1px solid var(--sb-border);
  color: var(--danger);
}
.ob-err-x {
  border: none;
  background: transparent;
  color: inherit;
  padding: 0 2px;
  height: 14px;
}
.ob-tree {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 3px 0;
}
.grp-hdr {
  height: 21px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 6px 0 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--sb-text);
  cursor: pointer;
}
.grp-hdr:hover {
  background: var(--sb-hover);
}
.fld-chev {
  width: 10px;
  font-size: 10px;
  color: var(--sb-muted);
  text-align: center;
  flex-shrink: 0;
}
.grp-ico,
.obj-ico {
  flex-shrink: 0;
}
.grp-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.grp-cnt {
  font-size: 10.5px;
  font-weight: 400;
  color: var(--sb-muted);
  margin-left: 2px;
}
.grp-children {
  margin-left: 10px;
  padding-left: 6px;
  border-left: 1px dotted var(--sb-border);
}
.grp-empty {
  padding: 2px 6px 2px 16px;
  font-size: 10.5px;
  font-style: italic;
  color: var(--sb-muted);
}
.obj-row {
  height: 20px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 4px;
  font-size: 11px;
  color: var(--sb-text);
  cursor: pointer;
}
.obj-row:hover {
  background: var(--sb-hover);
}
.obj-row.selected {
  background: var(--sb-selected);
  color: var(--accent-text);
}
.obj-row.invalid .obj-name {
  color: var(--sb-danger);
}
.exp-btn {
  width: 11px;
  font-size: 10px;
  text-align: center;
  color: var(--sb-muted);
  flex-shrink: 0;
}
.exp-btn:hover {
  color: var(--accent-lime);
}
.exp-spacer {
  width: 11px;
  flex-shrink: 0;
}
.type-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}
.inv-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--sb-danger);
  flex-shrink: 0;
}
.obj-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.row-acts {
  display: flex;
  align-items: center;
  gap: 1px;
  opacity: 0;
  flex-shrink: 0;
}
.obj-row:hover .row-acts,
.obj-row.selected .row-acts {
  opacity: 1;
}
.row-act-btn {
  width: 16px;
  height: 16px;
  padding: 0;
  border: none;
  border-radius: 2px;
  background: transparent;
  color: var(--sb-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.row-act-btn:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.sub-block {
  margin-left: 11px;
  padding-left: 6px;
  border-left: 1px dotted var(--sb-border);
}
.sub-hdr {
  height: 19px;
  display: flex;
  align-items: center;
  gap: 3px;
  padding: 0 4px;
  font-size: 11px;
  color: var(--sb-muted);
  cursor: pointer;
}
.sub-hdr:hover {
  background: var(--sb-hover);
  color: var(--sb-text);
}
.sub-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.leaf-group {
  margin-left: 10px;
  padding-left: 5px;
  border-left: 1px dotted var(--sb-border);
}
.leaf-row {
  height: 18px;
  padding: 0 4px;
  font-size: 10.5px;
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--sb-text);
  white-space: nowrap;
  overflow: hidden;
}
.leaf-row:hover {
  background: var(--sb-hover);
}
.leaf-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.leaf-type {
  font-size: 10.5px;
  color: var(--sb-muted);
  flex-shrink: 0;
  max-width: 96px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pk-mark {
  color: var(--accent-lime);
  font-weight: 700;
  font-size: 10px;
  flex-shrink: 0;
}
.type-tag {
  font-size: 10px;
  color: var(--sb-muted);
  margin-right: 4px;
}
.ctx-menu {
  position: fixed;
  z-index: var(--z-context);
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
  z-index: var(--z-modal);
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
  flex: 1;
  min-height: 0;
  overflow-y: auto;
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
