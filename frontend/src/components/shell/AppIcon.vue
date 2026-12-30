<script lang="ts">
export type IconName =
  | 'play'
  | 'stop'
  | 'settings'
  | 'edit'
  | 'more'
  | 'grip'
  | 'refresh'
  | 'undo'
  | 'swap'
  | 'arrow-up'
  | 'arrow-down'
  | 'chevron-down'
  | 'chevron-up'
  | 'chevron-right'
  | 'key'
  | 'file-plus'
  | 'folder-open'
  | 'save'
  | 'plan'
  | 'check'
  | 'rollback'
  | 'search'
  | 'history'
  | 'diff'
  | 'sidebar'
  | 'clipboard'
  | 'moon'
  | 'sun'
</script>

<script setup lang="ts">
withDefaults(
  defineProps<{
    name: IconName
    size?: number
    color?: string
    fill?: string
  }>(),
  {
    size: 13,
    color: 'currentColor',
    fill: 'none'
  }
)
</script>

<template>
  <svg
    class="app-icon"
    :width="size"
    :height="size"
    viewBox="0 0 16 16"
    fill="none"
    aria-hidden="true"
  >
    <!-- Play / Run / Execute -->
    <path
      v-if="name === 'play'"
      d="M4.2 2.9a.7.7 0 0 1 1.05-.6l7.8 4.9a.7.7 0 0 1 0 1.2l-7.8 4.9a.7.7 0 0 1-1.05-.6V2.9Z"
      :fill="fill !== 'none' ? fill : color"
      :stroke="color"
      stroke-width="1.2"
      stroke-linejoin="round"
    />

    <!-- Stop / Break / Cancel -->
    <rect
      v-else-if="name === 'stop'"
      x="3.5"
      y="3.5"
      width="9"
      height="9"
      rx="1.6"
      :fill="fill !== 'none' ? fill : color"
    />

    <!-- Settings / Gear (symmetric 24x24 scaled to 16x16) -->
    <g
      v-else-if="name === 'settings'"
      transform="scale(0.666667)"
      :stroke="color"
      stroke-width="2"
      stroke-linecap="round"
      stroke-linejoin="round"
    >
      <path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z" />
      <circle cx="12" cy="12" r="3" />
    </g>

    <!-- Edit / Rename Pencil -->
    <g v-else-if="name === 'edit'" :stroke="color" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">
      <path d="M11.4 2.4a1.5 1.5 0 0 1 2.12 2.12L5.6 12.44l-3.1.82.82-3.1 8.08-7.76Z" />
      <path d="M9.9 3.9l2.12 2.12" />
    </g>

    <!-- More (Horizontal Ellipsis) -->
    <g v-else-if="name === 'more'" :fill="color">
      <circle cx="3.2" cy="8" r="1.25" />
      <circle cx="8" cy="8" r="1.25" />
      <circle cx="12.8" cy="8" r="1.25" />
    </g>

    <!-- Drag Grip (2x3 Dots) -->
    <g v-else-if="name === 'grip'" :fill="color">
      <circle cx="5.5" cy="3.5" r="1.05" />
      <circle cx="10.5" cy="3.5" r="1.05" />
      <circle cx="5.5" cy="8" r="1.05" />
      <circle cx="10.5" cy="8" r="1.05" />
      <circle cx="5.5" cy="12.5" r="1.05" />
      <circle cx="10.5" cy="12.5" r="1.05" />
    </g>

    <!-- Refresh / Reload / Scan / Preview -->
    <g v-else-if="name === 'refresh'" :stroke="color" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">
      <path d="M13.2 8a5.2 5.2 0 1 1-1.35-3.5L13.3 6" />
      <path d="M13.3 2.7V6H10" />
    </g>

    <!-- Undo / Reset -->
    <g v-else-if="name === 'undo'" :stroke="color" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">
      <path d="M2.8 8a5.2 5.2 0 1 0 1.35-3.5L2.7 6" />
      <path d="M2.7 2.7V6H6" />
    </g>

    <!-- Swap Left/Right -->
    <g v-else-if="name === 'swap'" :stroke="color" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">
      <path d="M10.5 2.8L13.3 5.5 10.5 8.2" />
      <path d="M2.7 5.5h10.4" />
      <path d="M5.5 7.8L2.7 10.5 5.5 13.2" />
      <path d="M13.3 10.5H2.9" />
    </g>

    <!-- Arrow Up -->
    <g v-else-if="name === 'arrow-up'" :stroke="color" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">
      <path d="M8 13V3.2" />
      <path d="M4.2 6.8L8 3l3.8 3.8" />
    </g>

    <!-- Arrow Down -->
    <g v-else-if="name === 'arrow-down'" :stroke="color" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">
      <path d="M8 3v9.8" />
      <path d="M4.2 9.2L8 13l3.8-3.8" />
    </g>

    <!-- Chevron Down -->
    <path
      v-else-if="name === 'chevron-down'"
      d="M4.2 6.2L8 10l3.8-3.8"
      :stroke="color"
      stroke-width="1.5"
      stroke-linecap="round"
      stroke-linejoin="round"
    />

    <!-- Chevron Up -->
    <path
      v-else-if="name === 'chevron-up'"
      d="M4.2 9.8L8 6l3.8 3.8"
      :stroke="color"
      stroke-width="1.5"
      stroke-linecap="round"
      stroke-linejoin="round"
    />

    <!-- Chevron Right -->
    <path
      v-else-if="name === 'chevron-right'"
      d="M6.2 4.2L10 8l-3.8 3.8"
      :stroke="color"
      stroke-width="1.5"
      stroke-linecap="round"
      stroke-linejoin="round"
    />

    <!-- Key / Logon -->
    <g v-else-if="name === 'key'" :stroke="color" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">
      <circle cx="5.2" cy="10.8" r="2.7" />
      <path d="M7.2 8.8l6-6" />
      <path d="M11 5l1.9 1.9" />
      <path d="M12.6 3.4l1.3 1.3" />
    </g>

    <!-- File Plus / New SQL -->
    <g v-else-if="name === 'file-plus'" stroke-linecap="round" stroke-linejoin="round">
      <path d="M3.5 2.2h5.8l3.2 3.2v8.4a1 1 0 0 1-1 1h-8a1 1 0 0 1-1-1V3.2a1 1 0 0 1 1-1Z" :stroke="color" stroke-width="1.35" />
      <path d="M9.1 2.2v3.3h3.4" :stroke="color" stroke-width="1.25" />
      <path d="M8 7.5v4.2M5.9 9.6h4.2" :stroke="fill !== 'none' ? fill : color" stroke-width="1.5" />
    </g>

    <!-- Folder Open -->
    <path
      v-else-if="name === 'folder-open'"
      d="M2 4.5a1 1 0 0 1 1-1h3l1.3 1.6h5.7a1 1 0 0 1 1 1v1.2M2 4.5v7.8a1 1 0 0 0 1 1h9.6a1 1 0 0 0 .97-.76l1.1-4.3a.8.8 0 0 0-.78-1H4.1a1 1 0 0 0-.96.73L2 12.3"
      :stroke="color"
      stroke-width="1.35"
      stroke-linecap="round"
      stroke-linejoin="round"
    />

    <!-- Save / Diskette -->
    <g v-else-if="name === 'save'" :stroke="color" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">
      <path d="M3.2 2.2h7.6l2.8 2.8v7.8a1 1 0 0 1-1 1H3.2a1 1 0 0 1-1-1V3.2a1 1 0 0 1 1-1Z" />
      <path d="M5.4 2.2v3.2h4.6V2.2" />
      <rect x="4.8" y="8.8" width="6.4" height="5" rx="0.6" />
    </g>

    <!-- Explain Plan Tree -->
    <g v-else-if="name === 'plan'" :stroke="color" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">
      <rect x="1.8" y="2" width="4.4" height="3.2" rx="0.8" />
      <rect x="9.8" y="6.2" width="4.4" height="3.2" rx="0.8" />
      <rect x="9.8" y="10.8" width="4.4" height="3.2" rx="0.8" />
      <path d="M4 5.2v7.2h5.8M4 7.8h5.8" />
    </g>

    <!-- Check / Commit -->
    <path
      v-else-if="name === 'check'"
      d="M2.8 8.3l3.3 3.4L13.2 4.3"
      :stroke="color"
      stroke-width="1.75"
      stroke-linecap="round"
      stroke-linejoin="round"
    />

    <!-- Rollback Transaction -->
    <g v-else-if="name === 'rollback'" :stroke="color" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">
      <path d="M5.8 3.6L2.5 6.9l3.3 3.3" />
      <path d="M2.9 6.9h6.9a3.2 3.2 0 1 1 0 6.4H7.6" />
    </g>

    <!-- Search Magnifier -->
    <g v-else-if="name === 'search'" :stroke="color" stroke-width="1.45" stroke-linecap="round">
      <circle cx="7.1" cy="7.1" r="4.3" />
      <path d="M10.4 10.4l3.2 3.2" />
    </g>

    <!-- History Clock -->
    <g v-else-if="name === 'history'" :stroke="color" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">
      <path d="M2.5 8a5.5 5.5 0 1 0 1.35-3.6L2.4 6" />
      <path d="M2.4 2.8V6h3.2" />
      <path d="M8 4.8V8l2.2 1.4" />
    </g>

    <!-- Compare / Diff Split Pane (- / +) -->
    <g v-else-if="name === 'diff'" :stroke="color" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">
      <rect x="1.8" y="2.4" width="12.4" height="11.2" rx="1.4" />
      <path d="M8 2.4v11.2" />
      <path d="M3.7 8h2.4" />
      <path d="M10 8h2.4M11.2 6.8v2.4" />
    </g>

    <!-- Sidebar Toggle -->
    <g v-else-if="name === 'sidebar'" :stroke="color" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">
      <rect x="1.8" y="2.5" width="12.4" height="11" rx="1.5" />
      <path d="M5.6 2.5v11" />
    </g>

    <!-- Clipboard Lists -->
    <g v-else-if="name === 'clipboard'" :stroke="color" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">
      <rect x="3" y="3.2" width="10" height="10.8" rx="1.4" />
      <path d="M6 3.2V2.4a.6.6 0 0 1 .6-.6h2.8a.6.6 0 0 1 .6.6v.8" />
      <path d="M5.5 7.1h5M5.5 9.6h5M5.5 12h3.2" />
    </g>

    <!-- Moon (Dark theme) -->
    <path
      v-else-if="name === 'moon'"
      d="M12.7 10.1A5.2 5.2 0 0 1 5.9 3.3a5.5 5.5 0 1 0 6.8 6.8Z"
      :stroke="color"
      stroke-width="1.35"
      stroke-linejoin="round"
    />

    <!-- Sun (Light theme) -->
    <g v-else-if="name === 'sun'" :stroke="color" stroke-width="1.35" stroke-linecap="round">
      <circle cx="8" cy="8" r="2.8" />
      <path d="M8 1.6v1.5M8 12.9v1.5M1.6 8h1.5M12.9 8h1.5M3.5 3.5l1.1 1.1M11.4 11.4l1.1 1.1M12.5 3.5l-1.1 1.1M4.6 11.4l-1.1 1.1" />
    </g>
  </svg>
</template>

<style scoped>
.app-icon {
  display: inline-block;
  vertical-align: middle;
  flex-shrink: 0;
}
</style>
