<script setup lang="ts">
// Create/edit editor for an agent workspace's manifest. It writes the fields
// it shows (name, command, the mcps, skills and schedules lists, and the
// directory name at creation); hand-written comments in the YAML survive the
// write. Deleting the workspace also lives here, because the editor is the
// workspace's whole management surface and its sidebar row has no menu.
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import IconArrowLeft from '~icons/lucide/arrow-left'
import IconExternalLink from '~icons/lucide/external-link'
import IconFolderCog from '~icons/lucide/folder-cog'
import IconFolderOpen from '~icons/lucide/folder-open'
import IconX from '~icons/lucide/x'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import BaseButton from '@hive/ui/components/ui/BaseButton.vue'
import DrawerSheet from '@hive/ui/components/ui/DrawerSheet.vue'
import FormField from '@hive/ui/components/ui/FormField.vue'
import InlineConfirm from '@hive/ui/components/ui/InlineConfirm.vue'
import InlineError from '@hive/ui/components/ui/InlineError.vue'
import TextInput from '@hive/ui/components/ui/TextInput.vue'
import AppSelect, { type AppSelectOption } from '@hive/ui/components/ui/AppSelect.vue'
import CommandField from './workspace/CommandField.vue'
import McpServerList from './workspace/McpServerList.vue'
import ScheduleEditor from './workspace/ScheduleEditor.vue'
import ScheduleList from './workspace/ScheduleList.vue'
import SkillPackageList from './workspace/SkillPackageList.vue'
import { TextField } from '../pipeline/fields'
import { useScheduleDraft } from '../composables/useScheduleDraft'
import { useAgentServers } from '../stores/useAgentServers'
import { useAgentWorkspaces } from '../stores/useAgentWorkspaces'
import type { AgentPreset, AgentWorkspace, WorkspaceEditRequest } from '../lib/agentWorkspacesClient'
import { seedRef } from '@hive/ui/lib/seedRef'

const props = defineProps<{
  /** The workspace being edited, or null to create one. */
  workspace?: AgentWorkspace | null
  busy?: boolean
  error?: string | null
}>()
const emit = defineEmits<{
  close: []
  save: [request: WorkspaceEditRequest]
  delete: [dir: string]
}>()

const { root, editor, presets, hostPresets, openWorkspaceInEditor, revealWorkspace } = useAgentWorkspaces()
const agentServers = useAgentServers()

const creating = computed(() => !props.workspace)

// The host is the workspace's own when it exists. A new one picks it: this
// machine, or a server that answered the last list.
const host = seedRef(() => props.workspace?.server ?? '')
const hostOptions = computed<AppSelectOption[]>(() => [
  { value: '', label: 'This Mac' },
  ...agentServers.servers.value
    .filter((server) => server.state === 'connected')
    .map((server) => ({ value: server.name, label: server.name, hint: server.ssh })),
])
// A server's presets come from that server; null means this machine's.
const serverPresets = ref<AgentPreset[] | null>(null)
const hostPresetRows = computed(() => serverPresets.value ?? presets.value)

/** A server workspace's dir without its "<server>:" prefix, for display. */
function bareDir(workspace: AgentWorkspace): string {
  return workspace.server ? workspace.dir.slice(workspace.server.length + 1) : workspace.dir
}

// The confirm strip names the folder it is about to delete, in full: the
// directory name alone reads as a label in the app, not as a path on disk.
const deletedPath = computed(() => {
  const workspace = props.workspace
  if (workspace?.server) return `${bareDir(workspace)} on ${workspace.server}`
  return root.value ? `${root.value}/${workspace?.dir ?? ''}` : (workspace?.dir ?? '')
})

// A manifest the loader could not read leaves every list on this form empty,
// and Save reconciles the file to what the form holds, so it would rewrite
// mcps:, skills: and schedules: to nothing. The Go side refuses such an update
// (KindInvalid); the form refuses it first, and says what to fix instead.
const manifestProblem = computed(() => (creating.value ? '' : (props.workspace?.problem ?? '')))

const dir = seedRef(() => props.workspace?.dir ?? '')
const name = seedRef(() => props.workspace?.name ?? '')
const command = seedRef(() => props.workspace?.command ?? '')
const selectedMCPs = seedRef<string[]>(() => props.workspace?.mcps ?? [])
const selectedSkills = seedRef<string[]>(() => props.workspace?.skills ?? [])

const sheet = ref<{ body: HTMLElement | null } | null>(null)
const schedules = reactive(
  useScheduleDraft({
    schedules: () => props.workspace?.schedules ?? [],
    workspace: () => props.workspace?.dir ?? '',
    scroller: () => sheet.value?.body,
  }),
)

// What Save would write, in one comparable shape. A schedule whose next run
// time moved while the sheet was open changed the card, not the manifest, and
// must not make the form dirty.
function formState(): string {
  return JSON.stringify({
    host: host.value,
    dir: dir.value.trim(),
    name: name.value.trim(),
    command: command.value.trim(),
    mcps: [...selectedMCPs.value].sort(),
    skills: [...selectedSkills.value].sort(),
    schedules: schedules.edits(),
  })
}

const baseline = ref(formState())
const dirty = computed(() => formState() !== baseline.value)

// A watch, not an initializer: presets arrive with the area's overview, which
// can land after this sheet is mounted. Picking another host swaps a command
// the form seeded for that host's first preset, and keeps one the user chose.
let seededCommand = ''
watch(
  hostPresetRows,
  (rows) => {
    if (!creating.value || !rows.length) return
    if (command.value && command.value !== seededCommand) return
    const first = !command.value
    command.value = seededCommand = rows[0].command
    // A default the form fills in for itself is not an edit the user has to be
    // asked about on the way out.
    if (first) baseline.value = formState()
  },
  { immediate: true },
)

const headerTitle = computed(() => {
  if (schedules.draft) return schedules.draft.key === null ? 'New schedule' : 'Edit schedule'
  return creating.value ? 'New workspace' : 'Edit workspace'
})

const headerSubtitle = computed(() => {
  const draft = schedules.draft
  if (draft)
    return schedules.draftId(draft) || `Starts a chat in ${name.value.trim() || 'this workspace'} on its own timetable`
  if (creating.value) return 'A directory an agent works in'
  const workspace = props.workspace!
  return workspace.server ? `${bareDir(workspace)} on ${workspace.server}` : workspace.dir
})

const actionError = ref('')
const presetsError = ref('')

watch(
  host,
  async (server, previous) => {
    presetsError.value = ''
    serverPresets.value = server ? [] : null
    // A new workspace's MCP servers and skill packages name entries in its
    // host's catalogue, so another host starts the picks over.
    if (creating.value && previous !== undefined) {
      selectedMCPs.value = []
      selectedSkills.value = []
    }
    if (!server) return
    try {
      const rows = await hostPresets(server)
      if (host.value === server) serverPresets.value = rows
    } catch (failure) {
      if (host.value !== server) return
      presetsError.value = failure instanceof Error ? failure.message : `The presets of ${server} could not be read.`
      // A command the form seeded from another host's presets is no default
      // for this one.
      if (command.value === seededCommand) command.value = seededCommand = ''
    }
  },
  { immediate: true },
)

async function openOutside(open: (dir: string) => Promise<void>, fallback: string): Promise<void> {
  actionError.value = ''
  try {
    await open(props.workspace!.dir)
  } catch (failure) {
    actionError.value = failure instanceof Error ? failure.message : fallback
  }
}

const valid = computed(
  () =>
    !!name.value.trim() && !!command.value.trim() && (!creating.value || !!dir.value.trim()) && !manifestProblem.value,
)

const confirming = ref(false)
const discarding = ref(false)

function submit(): void {
  if (props.busy || confirming.value || schedules.draft || !valid.value) return
  emit('save', {
    dir: !creating.value ? props.workspace!.dir : host.value ? `${host.value}:${dir.value.trim()}` : dir.value.trim(),
    name: name.value.trim(),
    command: command.value.trim(),
    mcps: selectedMCPs.value,
    skills: selectedSkills.value,
    schedules: schedules.edits(),
  })
}

// Escape and the backdrop step back one surface: off the schedule page while
// one is open, and out of the sheet otherwise.
function cancel(): void {
  if (props.busy || confirming.value || discarding.value) return
  if (schedules.draft) schedules.close()
  else closeSheet()
}

// Every gesture that leaves asks before it throws an edit away. The question
// is a footer strip rather than a second dialog: a modal over the sheet doubles
// the backdrop and both would answer the same Escape.
function closeSheet(): void {
  if (props.busy || confirming.value) return
  if (dirty.value) discarding.value = true
  else emit('close')
}

const nameInput = ref<{ focus: () => void } | null>(null)
const dirInput = ref<{ focus: () => void } | null>(null)
onMounted(async () => {
  await nextTick()
  ;(creating.value ? dirInput.value : nameInput.value)?.focus()
})
</script>

<template>
  <DrawerSheet
    ref="sheet"
    :ariaLabel="creating ? 'New workspace' : 'Edit workspace'"
    :title="headerTitle"
    :subtitle="headerSubtitle"
    :icon="IconFolderCog"
    header-size="lg"
    testid="agent-workspace-editor"
    :default-size="520"
    :close-on-escape="!confirming && !discarding && !schedules.draft?.removing"
    :close-on-backdrop="!confirming && !discarding"
    @close="cancel"
  >
    <template v-if="schedules.draft" #icon>
      <IconButton
        label="Back to the workspace"
        :icon="IconArrowLeft"
        size="xl"
        variant="outline"
        data-testid="agent-workspace-editor-schedule-back"
        @click="schedules.close()"
      />
    </template>
    <template #header-actions>
      <IconButton
        label="Close"
        :icon="IconX"
        size="lg"
        data-testid="agent-workspace-editor-close"
        :disabled="busy || confirming || discarding"
        @click="closeSheet"
      />
    </template>

    <!-- The schedule page takes the body over, the way the confirm strip takes
         the footer: one surface at a time, so Escape has one thing to answer. -->
    <ScheduleEditor
      v-if="schedules.draft"
      v-model:draft="schedules.draft"
      :busy="busy"
      :issue="schedules.issue"
      :previewable="!!workspace"
    />

    <!-- While a delete is pending the form recedes: dimmed and inert, so the
         two states can't be misread for each other. -->
    <div
      v-else
      class="flex flex-col gap-7 transition-opacity"
      :class="{ 'pointer-events-none opacity-45': confirming || discarding }"
    >
      <!-- Above the open/reveal actions on purpose: the fix is in the file,
           and those two buttons are what reach it. -->
      <InlineError v-if="manifestProblem" class="flex flex-col gap-1" testid="agent-workspace-editor-problem">
        <p>{{ manifestProblem }}</p>
        <p>
          Fix agent-workspace.yaml before saving from here. This form could not read the file, so saving would rewrite
          its lists as empty. The buttons below open it.
        </p>
      </InlineError>

      <div v-if="!creating" class="flex flex-col gap-1.5">
        <div class="flex items-center gap-2">
          <BaseButton
            v-if="editor.command"
            variant="secondary"
            size="xs"
            class="shrink-0"
            :disabled="busy"
            data-testid="agent-workspace-editor-open-editor"
            @click="openOutside(openWorkspaceInEditor, 'The editor could not be opened.')"
          >
            <template #icon><IconExternalLink class="size-3.5" /></template>Open in {{ editor.title
            }}{{ workspace?.server ? ' over SSH' : '' }}
          </BaseButton>
          <BaseButton
            variant="secondary"
            size="xs"
            class="shrink-0"
            :disabled="busy"
            data-testid="agent-workspace-editor-reveal"
            @click="openOutside(revealWorkspace, 'The directory could not be opened.')"
          >
            <template #icon><IconFolderOpen class="size-3.5" /></template
            >{{ workspace?.server ? 'Show over SSH' : 'Show in Finder' }}
          </BaseButton>
        </div>
        <span v-if="!editor.command" class="text-xs text-text-4"
          >Pick a default editor in Settings › General to open this directory in it.</span
        >
        <InlineError
          v-if="actionError"
          testid="agent-workspace-editor-action-error"
          variant="line"
          :message="actionError"
        />
      </div>

      <div class="flex flex-col gap-3">
        <FormField
          v-if="creating && hostOptions.length > 1"
          v-slot="{ id }"
          label="Host"
          hint="Where the workspace lives and its chats run. A server's MCP servers and skill packages are its own."
        >
          <AppSelect
            :id="id"
            v-model="host"
            :options="hostOptions"
            :disabled="busy"
            aria-label="Host"
            testid="agent-workspace-editor-host"
          />
          <InlineError
            v-if="presetsError"
            testid="agent-workspace-editor-host-error"
            variant="line"
            :message="presetsError"
          />
        </FormField>
        <FormField
          v-if="creating"
          v-slot="{ id }"
          label="Directory name"
          hint="A new directory under the workspace root, seeded with an AGENTS.md to shape."
        >
          <TextInput
            :id="id"
            ref="dirInput"
            v-model="dir"
            placeholder="my-project"
            autocapitalize="off"
            autocorrect="off"
            spellcheck="false"
            aria-label="Directory name"
            :disabled="busy"
            data-testid="agent-workspace-editor-dir"
            @keydown.enter="submit"
            monospace
          />
        </FormField>
        <TextField
          ref="nameInput"
          v-model="name"
          label="Name"
          :disabled="busy"
          testid="agent-workspace-editor-name"
          @keydown.enter="submit"
        />
      </div>

      <CommandField v-model="command" :busy="busy" :host-presets="hostPresetRows" />
      <McpServerList v-model="selectedMCPs" :busy="busy" :server="host" />
      <SkillPackageList v-model="selectedSkills" :busy="busy" :server="host" />
      <ScheduleList v-model:cards="schedules.cards" :busy="busy" @open="schedules.open" @run="schedules.runNow" />

      <p v-if="!creating" class="border-t border-border pt-4 text-xs leading-relaxed text-text-4">
        Saving rewrites these fields in agent-workspace.yaml and re-syncs the workspace's generated files. Comments and
        anything else in the file stay as written — edit the file for those.
      </p>
      <InlineError v-if="error && !confirming" :message="error" testid="agent-workspace-editor-error" />
    </div>

    <template #footer>
      <!-- The strip escapes the footer's own padding so it reads as the
           sheet's bottom edge, the way InlineConfirm is designed to sit. -->
      <InlineConfirm
        v-if="schedules.draft?.removing"
        class="-mx-4.5 -my-3.25"
        title="Remove this schedule?"
        description="It leaves agent-workspace.yaml when you save the workspace."
        confirm-label="Remove"
        testid="agent-workspace-editor-schedule-remove-confirm"
        @confirm="schedules.remove"
        @cancel="schedules.draft.removing = false"
      />
      <div v-else-if="schedules.draft" class="flex items-center gap-2.5">
        <button
          v-if="schedules.draft.key !== null"
          type="button"
          class="cursor-pointer text-small text-text-3 hover:text-severity-error disabled:opacity-50"
          :disabled="busy"
          data-testid="agent-workspace-editor-schedule-remove"
          @click="schedules.draft.removing = true"
        >
          Remove schedule
        </button>
        <div class="flex-1" />
        <BaseButton
          variant="secondary"
          size="sm"
          :disabled="busy"
          data-testid="agent-workspace-editor-schedule-cancel"
          @click="schedules.close()"
          >Cancel</BaseButton
        >
        <BaseButton
          size="sm"
          :disabled="busy"
          data-testid="agent-workspace-editor-schedule-keep"
          @click="schedules.keep"
        >
          {{ schedules.draft.key === null ? 'Add schedule' : 'Done' }}
        </BaseButton>
      </div>
      <InlineConfirm
        v-else-if="confirming"
        class="-mx-4.5 -my-3.25"
        title="Delete this workspace?"
        :description="`Every live chat in ${workspace!.name || workspace!.dir} closes, its chat history is removed, and ${deletedPath} is deleted from disk with everything in it — AGENTS.md, docs, canvases, and anything else written there. This cannot be undone.`"
        confirm-label="Delete"
        :busy="busy"
        :error="error"
        testid="agent-workspace-editor-delete-confirm"
        @confirm="emit('delete', workspace!.dir)"
        @cancel="confirming = false"
      />
      <InlineConfirm
        v-else-if="discarding"
        class="-mx-4.5 -my-3.25"
        title="Discard your changes?"
        description="Nothing here is written until you save. Closing now leaves agent-workspace.yaml exactly as it was."
        confirm-label="Discard"
        cancel-label="Keep editing"
        testid="agent-workspace-editor-discard-confirm"
        @confirm="emit('close')"
        @cancel="discarding = false"
      />
      <div v-else class="flex items-center gap-2.5">
        <button
          v-if="!creating"
          type="button"
          class="cursor-pointer text-small text-text-3 hover:text-severity-error disabled:opacity-50"
          :disabled="busy"
          data-testid="agent-workspace-editor-delete"
          @click="confirming = true"
        >
          Delete workspace
        </button>
        <div class="flex-1" />
        <BaseButton
          variant="secondary"
          size="sm"
          :disabled="busy"
          data-testid="agent-workspace-editor-cancel"
          @click="cancel"
          >Cancel</BaseButton
        >
        <BaseButton size="sm" :busy="busy" :disabled="!valid" data-testid="agent-workspace-editor-save" @click="submit">
          {{ creating ? 'Create workspace' : 'Save' }}
        </BaseButton>
      </div>
    </template>
  </DrawerSheet>
</template>
