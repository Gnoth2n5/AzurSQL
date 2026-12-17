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
    refreshOwnersAndMeta,
    loadGroup,
    toggleGroup,
    reloadExpandedGroups,
    tableKey,
    toggleTable,
    toggleTableSubCat
  }
})
