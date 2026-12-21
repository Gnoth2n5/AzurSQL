import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type BrowserFavorite,
  type BrowserFilter,
  type ColumnDetail,
  type ConstraintDetail,
  type IndexDetail,
  type ObjectItem
} from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useProgramStore } from './programStore'
import { useWorkspaceStore } from './workspaceStore'
import { useToastStore } from './toastStore'

export const OBJECT_GROUPS = [
  'Tables',
  'Views',
  'Packages',
  'Package Bodies',
  'Procedures',
  'Functions',
  'Triggers',
  'Types',
  'Sequences',
  'Synonyms',
  'Indexes',
  'DB Links',
  'Jobs'
]

export interface TableSubMeta {
  columns?: ColumnDetail[]
  indexes?: IndexDetail[]
  constraints?: ConstraintDetail[]
  triggers?: ObjectItem[]
  references?: ObjectItem[]
}

export const useBrowserStore = defineStore('browser', () => {
  const owners = ref<string[]>([])
  const ownerScope = ref<string>('MY')
  const nameFilter = ref<string>('')
  const loadingGroup = ref<string>('')

  const expandedGroups = ref<Record<string, boolean>>({ Tables: true })
  const objectsByGroup = ref<Record<string, ObjectItem[]>>({})
  const expandedTables = ref<Record<string, boolean>>({})
  const expandedSubCats = ref<Record<string, boolean>>({})
  const tableSubMeta = ref<Record<string, TableSubMeta>>({})

  const favorites = ref<BrowserFavorite[]>([])
  const filters = ref<BrowserFilter[]>([])
  const browserErr = ref<string>('')
  const tableInspectorMap = ref<Record<string, { owner: string; objectType: string; objectName: string }>>({})

  async function openTableInspector(
    owner: string,
    objectType: string,
    objectName: string,
    sourceTabId?: string
  ) {
    const connStore = useConnectionStore()
    const own = owner.trim().toUpperCase()
    const obj = objectName.trim().toUpperCase()
    const typ = objectType.trim().toUpperCase() || 'TABLE'
    const srcTabId = sourceTabId ?? connStore.activeTabId
    const srcTab = connStore.tabs.find((t) => t.tabId === srcTabId)
    const srcProfId = srcTab?.session?.profileId

    // Reuse an already-open inspector tab for the same object + connection
    const existing = connStore.tabs.find((t) => {
      if (t.kind !== 'table') return false
      const target = tableInspectorMap.value[t.tabId]
      if (!target) return false
      const sameObj = target.owner === own && target.objectName === obj
      const sameProf = !srcProfId || !t.session?.profileId || t.session.profileId === srcProfId
      return sameObj && sameProf
    })
    if (existing) {
      connStore.activeTabId = existing.tabId
      return existing
    }

    const tab = connStore.createTableTab(`${obj} (${typ})`)
    tableInspectorMap.value[tab.tabId] = { owner: own, objectType: typ, objectName: obj }
    if (isWailsRuntime() && srcProfId) {
      try {
        const info = await azurApi.switchTabConnection(tab.tabId, srcProfId, '')
        tab.session = info
      } catch (e) {
        browserErr.value = e instanceof Error ? e.message : String(e)
      }
    }
    return tab
  }

  function removeTableTab(tabId: string) {
    delete tableInspectorMap.value[tabId]
  }

  async function openObjectByIdentifier(tabId: string, owner: string, name: string) {
    const toast = useToastStore()
    const prog = useProgramStore()
    const workspace = useWorkspaceStore()
    const connStore = useConnectionStore()
    const tab = connStore.tabs.find((t) => t.tabId === tabId)
    if (!isWailsRuntime() || !tab?.session || tab.session.status !== 'connected') {
      toast.warn('Connect tab to Oracle to navigate objects (Ctrl+Click).')
      return
    }
    try {
      const resolved = await azurApi.resolveObject(tabId, owner, name)
      const typ = resolved.objectType.toUpperCase()
      if (typ === 'TABLE' || typ === 'VIEW' || typ === 'MATERIALIZED VIEW') {
        await openTableInspector(resolved.owner, typ, resolved.objectName, tabId)
      } else if (
        ['PACKAGE', 'PACKAGE BODY', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'TYPE', 'TYPE BODY'].includes(typ)
      ) {
        await prog.openDbObject(resolved.owner, typ, resolved.objectName)
      } else {
        const ddl = await azurApi.getObjectDDL(tabId, resolved.owner, typ, resolved.objectName)
        workspace.openSqlInNewTab(`DDL: ${resolved.objectName}`, ddl + '\n', false)
      }
    } catch (e) {
      toast.warn(e instanceof Error ? e.message : `Object ${owner ? owner + '.' : ''}${name} not found.`)
    }
  }

  async function refreshOwnersAndMeta(tabId: string, profileId: number) {
    if (!isWailsRuntime()) return
    browserErr.value = ''
    try {
      const [ownList, favs, flts] = await Promise.all([
        azurApi.listOwners(tabId),
        azurApi.listFavorites(profileId),
        azurApi.listFilters()
      ])
      owners.value = ownList
      favorites.value = favs
      filters.value = flts
    } catch (e) {
      browserErr.value = e instanceof Error ? e.message : String(e)
    }
  }

  async function loadGroup(tabId: string, group: string) {
    if (!isWailsRuntime()) return
    loadingGroup.value = group
    browserErr.value = ''
    try {
      const list = await azurApi.listObjects(tabId, ownerScope.value, group, nameFilter.value)
      objectsByGroup.value[group] = list
    } catch (e) {
      browserErr.value = e instanceof Error ? e.message : String(e)
    } finally {
      loadingGroup.value = ''
    }
  }

  async function toggleGroup(tabId: string, group: string) {
    const next = !expandedGroups.value[group]
    expandedGroups.value[group] = next
    if (next && !objectsByGroup.value[group]) {
      await loadGroup(tabId, group)
    }
  }

  async function reloadExpandedGroups(tabId: string) {
    objectsByGroup.value = {}
    for (const grp of OBJECT_GROUPS) {
      if (expandedGroups.value[grp]) {
        await loadGroup(tabId, grp)
      }
    }
  }

  function tableKey(owner: string, name: string) {
    return `${owner}.${name}`
  }

  function toggleTable(owner: string, name: string) {
    const k = tableKey(owner, name)
    expandedTables.value[k] = !expandedTables.value[k]
  }

  function collapseAll() {
    expandedGroups.value = {}
    expandedTables.value = {}
    expandedSubCats.value = {}
  }

  async function toggleTableSubCat(
    tabId: string,
    owner: string,
    tableName: string,
    sub: 'columns' | 'indexes' | 'constraints' | 'triggers' | 'references'
  ) {
    const k = tableKey(owner, tableName)
    const subKey = `${k}:${sub}`
    const next = !expandedSubCats.value[subKey]
    expandedSubCats.value[subKey] = next
    if (!next || !isWailsRuntime()) return

    if (!tableSubMeta.value[k]) tableSubMeta.value[k] = {}
    const meta = tableSubMeta.value[k]
    try {
      if (sub === 'columns' && !meta.columns) {
        meta.columns = await azurApi.listTableColumns(tabId, owner, tableName)
      } else if (sub === 'indexes' && !meta.indexes) {
        meta.indexes = await azurApi.listTableIndexes(tabId, owner, tableName)
      } else if (sub === 'constraints' && !meta.constraints) {
        meta.constraints = await azurApi.listTableConstraints(tabId, owner, tableName)
      } else if (sub === 'triggers' && !meta.triggers) {
        meta.triggers = await azurApi.listTableTriggers(tabId, owner, tableName)
      } else if (sub === 'references' && !meta.references) {
        meta.references = await azurApi.listReferences(tabId, owner, tableName)
      }
    } catch (e) {
      browserErr.value = e instanceof Error ? e.message : String(e)
    }
  }

  return {
    owners,
    ownerScope,
    nameFilter,
    loadingGroup,
    expandedGroups,
    objectsByGroup,
    expandedTables,
    expandedSubCats,
    tableSubMeta,
    favorites,
    filters,
    browserErr,
    tableInspectorMap,
    openTableInspector,
    removeTableTab,
    openObjectByIdentifier,
    refreshOwnersAndMeta,
    loadGroup,
    toggleGroup,
    reloadExpandedGroups,
    tableKey,
    toggleTable,
    collapseAll,
    toggleTableSubCat
  }
})
