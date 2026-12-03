<script setup lang="ts">
// One open view as a sidebar row, in the Code tree and in the Chats sidebar.
// Each sidebar passes its own classes, testids, and handlers through, and puts
// its close button in the slot, so its scoped styles still reach both.
import { appletIdOf } from '../../lib/appletTabs'
import type { PanelTab } from '../../lib/panelLayout'
import SessionTabIcon from '../terminal/SessionTabIcon.vue'
import { useSessionTabLabel } from './sessionTabRows'

defineProps<{ tab: PanelTab; active: boolean }>()
const label = useSessionTabLabel()
</script>

<template>
  <div role="button" :data-active="active" :data-view-kind="tab.kind" :data-tab-id="tab.id">
    <SessionTabIcon :kind="tab.kind" :applet="appletIdOf(tab)" class="text-text-4" />
    <span class="min-w-0 flex-1 truncate text-small">{{ label(tab) }}</span>
    <slot :label="label(tab)" />
  </div>
</template>
