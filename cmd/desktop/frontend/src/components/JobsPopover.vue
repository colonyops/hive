<script setup lang="ts">
import IconCheck from '~icons/lucide/check'
import IconCircleAlert from '~icons/lucide/circle-alert'
import IconClock3 from '~icons/lucide/clock-3'
import IconExternalLink from '~icons/lucide/external-link'
import IconSquareTerminal from '~icons/lucide/square-terminal'
import IconX from '~icons/lucide/x'
import { Cancel } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/jobservice'
import type { Job } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/app/jobs/models'
import AppTooltip from '@hive/ui/components/ui/AppTooltip.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import Spinner from '@hive/ui/components/ui/Spinner.vue'
import { createLogger } from '../lib/log'

const log = createLogger('jobs-popover')

defineProps<{ jobs: readonly Job[] }>()
const emit = defineEmits<{ 'open-run': [commandId: number]; 'open-log': [commandId: number] }>()

function statusClasses(status: string): string {
  if (status === 'failed') return 'border-severity-error-border bg-severity-error-tint text-severity-error'
  if (status === 'done') return 'border-severity-success-border bg-severity-success-tint text-severity-success'
  return 'border-border bg-chip text-text-2'
}

function statusLabel(status: string): string {
  switch (status) {
    case 'queued':
      return 'Queued'
    case 'running':
      return 'Running'
    case 'done':
      return 'Done'
    case 'cancelled':
      return 'Cancelled'
    case 'failed':
      return 'Failed'
    default:
      return status
  }
}

async function cancel(commandId: number): Promise<void> {
  try {
    await Cancel(commandId)
  } catch (error) {
    log.warn('unable to cancel action run', error)
  }
}
</script>

<template>
  <section
    class="absolute right-0 top-[calc(100%+6px)] z-50 w-85 overflow-hidden rounded-lg border border-border bg-raised shadow-xl"
    style="--wails-draggable: no-drag"
    role="dialog"
    aria-label="Action jobs"
    data-testid="jobs-popover"
  >
    <header class="border-b border-border px-3.5 py-2.5">
      <div class="text-xs font-semibold text-text">Action jobs</div>
      <div class="mt-0.5 text-micro text-text-3">Running and recently completed work</div>
    </header>
    <ul class="max-h-80 divide-y divide-border overflow-y-auto">
      <li
        v-for="job in jobs"
        :key="job.id"
        class="flex items-start gap-2.5 px-3.5 py-3"
        :data-testid="`job-row-${job.id}`"
      >
        <AppTooltip class="mt-0.5 shrink-0" :text="statusLabel(job.status)">
          <span
            class="flex size-6 items-center justify-center rounded-full border"
            :class="statusClasses(job.status)"
            role="img"
            :aria-label="statusLabel(job.status)"
            :data-testid="`job-status-${job.id}`"
          >
            <Spinner v-if="job.status === 'running'" />
            <IconClock3 v-else-if="job.status === 'queued'" class="size-3.5" />
            <IconCheck v-else-if="job.status === 'done'" class="size-3.5" />
            <IconX v-else-if="job.status === 'cancelled'" class="size-3.5" />
            <IconCircleAlert v-else class="size-3.5" />
          </span>
        </AppTooltip>
        <div class="min-w-0 flex-1">
          <div class="truncate text-small font-medium text-text">{{ job.label || job.actionId }}</div>
          <div class="mt-0.5 flex items-center gap-1.5 text-micro">
            <span :class="job.status === 'failed' ? 'text-severity-error' : 'text-text-3'">{{ job.step }}</span>
            <span v-if="job.target" class="truncate text-text-4">· {{ job.target }}</span>
          </div>
          <div v-if="job.error" class="mt-1 line-clamp-2 text-micro text-severity-error">{{ job.error }}</div>
        </div>
        <div v-if="job.commandId" class="mt-0.5 flex items-center gap-1">
          <IconButton
            v-if="job.status === 'running'"
            :label="`Cancel ${job.label || job.actionId}`"
            tooltip="Cancel action"
            :icon="IconX"
            :data-testid="`job-cancel-${job.id}`"
            @click="cancel(job.commandId)"
          />
          <IconButton
            :label="`View log for ${job.label || job.actionId}`"
            tooltip="View log"
            :icon="IconSquareTerminal"
            :data-testid="`job-open-log-${job.id}`"
            @click="emit('open-log', job.commandId)"
          />
          <IconButton
            :label="`Open item for ${job.label || job.actionId}`"
            tooltip="Open item"
            :icon="IconExternalLink"
            :data-testid="`job-open-run-${job.id}`"
            @click="emit('open-run', job.commandId)"
          />
        </div>
      </li>
    </ul>
  </section>
</template>
