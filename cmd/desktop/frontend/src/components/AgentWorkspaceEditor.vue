<script setup lang="ts">
// Create/edit editor for an agent workspace's manifest. It writes the fields
// it shows (name, command, context, the mcps, skills and schedules lists, and
// the directory name at creation); hand-written comments in the YAML survive the
// write. Deleting the workspace also lives here, because the editor is the
// workspace's whole management surface and its sidebar row has no menu. An
// external workspace is read-only here: its manifest belongs to the repo that
// holds it, so the sheet only shows it and offers to remove it from Hive.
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
import TextArea from '@hive/ui/components/ui/TextArea.vue'
import TextInput from '@hive/ui/components/ui/TextInput.vue'
import CommandField from './workspace/CommandField.vue'
import McpServerList from './workspace/McpServerList.vue'
import ScheduleEditor from './workspace/ScheduleEditor.vue'
import ScheduleList from './workspace/ScheduleList.vue'
import SkillPackageList from './workspace/SkillPackageList.vue'
import { TextField } from '../pipeline/fields'
import { useScheduleDraft } from '../composables/useScheduleDraft'
import { useAgentWorkspaces } from '../stores/useAgentWorkspaces'
import type { AgentWorkspace, WorkspaceEditRequest } from '../lib/agentWorkspacesClient'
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

const { root, editor, presets, openWorkspaceInEditor, revealWorkspace, setSchedulesAllowed, setLocalCommand } =
  useAgentWorkspaces()

const creating = computed(() => !props.workspace)
const external = computed(() => !!props.workspace?.external)

// The confirm strip names the folder in full, the one it deletes or, for an
// external workspace, the one it leaves alone: the directory name alone reads
// as a label in the app, not as a path on disk.
const deletedPath = computed(
  () =>
    props.workspace?.path ||
    (root.value ? `${root.value}/${props.workspace?.dir ?? ''}` : (props.workspace?.dir ?? '')),
)

const deleteDescription = computed(() => {
  const label = props.workspace?.name || props.workspace?.dir || ''
  if (external.value)
    return `Every live chat in ${label} closes and its chat history is removed. ${deletedPath.value} stays on disk as it is; Hive only stops listing it.`
  return `Every live chat in ${label} closes, its chat history is removed, and ${deletedPath.value} is deleted from disk with everything in it — AGENTS.md, docs, canvases, and anything else written there. This cannot be undone.`
})

// A manifest the loader could not read leaves every list on this form empty,
// and Save reconciles the file to what the form holds, so it would rewrite
// mcps:, skills: and schedules: to nothing. The Go side refuses such an update
// (KindInvalid); the form refuses it first, and says what to fix instead.
const manifestProblem = computed(() => (creating.value ? '' : (props.workspace?.problem ?? '')))

const dir = seedRef(() => props.workspace?.dir ?? '')
const name = seedRef(() => props.workspace?.name ?? '')
const command = seedRef(() => props.workspace?.command ?? '')
const context = seedRef(() => props.workspace?.context ?? '')

// Matches agentws.trimContext: the first line's indentation can be Markdown
// (a code block), so only blank leading lines and trailing whitespace go.
function trimContext(text: string): string {
  return text.replace(/^(?:[ \t]*\r?\n)+/, '').trimEnd()
}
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
    dir: dir.value.trim(),
    name: name.value.trim(),
    command: command.value.trim(),
    context: trimContext(context.value),
    mcps: [...selectedMCPs.value].sort(),
    skills: [...selectedSkills.value].sort(),
    schedules: schedules.edits(),
  })
}

const baseline = ref(formState())
const dirty = computed(() => formState() !== baseline.value)

// A watch, not an initializer: presets arrive with the area's overview, which
// can land after this sheet is mounted.
watch(
  presets,
  (rows) => {
    if (!creating.value || command.value || !rows.length) return
    command.value = rows[0].command
    // A default the form fills in for itself is not an edit the user has to be
    // asked about on the way out.
    baseline.value = formState()
  },
  { immediate: true },
)

const headerTitle = computed(() => {
  if (schedules.draft) return schedules.draft.key === null ? 'New schedule' : 'Edit schedule'
  if (creating.value) return 'New workspace'
  return external.value ? 'External workspace' : 'Edit workspace'
})

const headerSubtitle = computed(() => {
  const draft = schedules.draft
  if (draft)
    return schedules.draftId(draft) || `Starts a chat in ${name.value.trim() || 'this workspace'} on its own timetable`
  if (creating.value) return 'A directory an agent works in'
  return external.value ? props.workspace!.path : props.workspace!.dir
})

const actionError = ref('')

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

// The sheet holds a snapshot of the workspace, so the opt-in keeps its own
// copy and takes the answer from the returned view.
const schedulesAllowed = seedRef(() => props.workspace?.schedulesAllowed ?? true)
const allowingSchedules = ref(false)
const trustBusy = ref(false)
const trustError = ref<string | null>(null)

// The local command replaces the manifest's on this machine only, so people
// who share the repository can each launch their own agent.
const savedLocalCommand = seedRef(() => props.workspace?.localCommand ?? '')
const localCommand = seedRef(() => props.workspace?.localCommand ?? '')
const localCommandBusy = ref(false)
const localCommandError = ref<string | null>(null)
const localCommandChanged = computed(() => localCommand.value.trim() !== savedLocalCommand.value)

async function saveLocalCommand(command: string): Promise<void> {
  if (localCommandBusy.value) return
  localCommandBusy.value = true
  localCommandError.value = null
  try {
    const view = await setLocalCommand(props.workspace!.dir, command.trim())
    savedLocalCommand.value = view.localCommand
    localCommand.value = view.localCommand
  } catch (failure) {
    localCommandError.value = failure instanceof Error ? failure.message : 'The command did not change.'
  } finally {
    localCommandBusy.value = false
  }
}

async function changeSchedulesAllowed(allowed: boolean): Promise<void> {
  if (trustBusy.value) return
  trustBusy.value = true
  trustError.value = null
  try {
    const view = await setSchedulesAllowed(props.workspace!.dir, allowed)
    schedulesAllowed.value = view.schedulesAllowed
    allowingSchedules.value = false
  } catch (failure) {
    trustError.value = failure instanceof Error ? failure.message : 'The schedules setting did not change.'
  } finally {
    trustBusy.value = false
  }
}

function submit(): void {
  if (props.busy || confirming.value || schedules.draft || external.value || !valid.value) return
  emit('save', {
    dir: creating.value ? dir.value.trim() : props.workspace!.dir,
    name: name.value.trim(),
    command: command.value.trim(),
    context: trimContext(context.value),
    mcps: selectedMCPs.value,
    skills: selectedSkills.value,
    schedules: schedules.edits(),
  })
}

// Escape and the backdrop step back one surface: off the schedule page while
// one is open, and out of the sheet otherwise.
function cancel(): void {
  if (props.busy || confirming.value || discarding.value || allowingSchedules.value) return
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
    :close-on-escape="!confirming && !discarding && !allowingSchedules && !schedules.draft?.removing"
    :close-on-backdrop="!confirming && !discarding && !allowingSchedules"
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
      :class="{ 'pointer-events-none opacity-45': confirming || discarding || allowingSchedules }"
    >
      <!-- Above the open/reveal actions on purpose: the fix is in the file,
           and those two buttons are what reach it. -->
      <InlineError
        v-if="manifestProblem && !external"
        class="flex flex-col gap-1"
        testid="agent-workspace-editor-problem"
      >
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
            <template #icon><IconExternalLink class="size-3.5" /></template>Open in {{ editor.title }}
          </BaseButton>
          <BaseButton
            variant="secondary"
            size="xs"
            class="shrink-0"
            :disabled="busy"
            data-testid="agent-workspace-editor-reveal"
            @click="openOutside(revealWorkspace, 'The directory could not be opened.')"
          >
            <template #icon><IconFolderOpen class="size-3.5" /></template>Show in Finder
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

      <div v-if="external" class="flex flex-col gap-3 text-small" data-testid="agent-workspace-editor-external">
        <InlineError
          v-if="manifestProblem"
          variant="line"
          :message="manifestProblem"
          testid="agent-workspace-editor-external-problem"
        />
        <p class="leading-relaxed text-text-2">
          This workspace lives outside the workspace root and is managed there. Hive starts chats in it, but writes
          nothing into the directory: no MCP config, skills, or AGENTS files, and no edits to the manifest. Edit
          agent-workspace.yaml in the directory to change it.
        </p>
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5">
          <dt class="text-text-4">Name</dt>
          <dd class="text-text-1" data-testid="agent-workspace-editor-external-name">{{ workspace!.name }}</dd>
          <dt class="text-text-4">Command</dt>
          <dd class="font-mono break-all text-text-1" data-testid="agent-workspace-editor-external-command">
            {{ workspace!.manifestCommand }}
          </dd>
        </dl>
        <FormField
          v-slot="{ id }"
          label="Command on this machine"
          hint="Replaces the manifest's command for you only, for example to run a different agent. Hive keeps it on this machine and never writes it into the repository. Leave it empty to use the manifest's."
        >
          <TextInput
            :id="id"
            v-model="localCommand"
            :placeholder="workspace!.manifestCommand"
            autocapitalize="off"
            autocorrect="off"
            spellcheck="false"
            aria-label="Command on this machine"
            :disabled="localCommandBusy"
            data-testid="agent-workspace-editor-local-command"
            monospace
            @keydown.enter="localCommandChanged && saveLocalCommand(localCommand)"
          />
        </FormField>
        <div v-if="localCommandChanged || savedLocalCommand" class="flex items-center gap-2.5">
          <div class="flex-1" />
          <BaseButton
            v-if="savedLocalCommand"
            variant="secondary"
            size="sm"
            :disabled="localCommandBusy"
            data-testid="agent-workspace-editor-local-command-reset"
            @click="saveLocalCommand('')"
            >Use the manifest's</BaseButton
          >
          <BaseButton
            v-if="localCommandChanged"
            size="sm"
            :busy="localCommandBusy"
            data-testid="agent-workspace-editor-local-command-save"
            @click="saveLocalCommand(localCommand)"
            >Save command</BaseButton
          >
        </div>
        <InlineError
          v-if="localCommandError"
          variant="line"
          :message="localCommandError"
          testid="agent-workspace-editor-local-command-error"
        />
        <section
          v-if="workspace!.schedules.length > 0"
          class="flex flex-col gap-2 border-t border-border pt-3"
          data-testid="agent-workspace-editor-external-schedules"
        >
          <h3 class="text-xs font-medium tracking-wide text-text-3 uppercase">Schedules</h3>
          <ul class="flex flex-col gap-1">
            <li
              v-for="schedule in workspace!.schedules"
              :key="schedule.id"
              class="flex items-baseline justify-between gap-3"
              data-testid="agent-workspace-editor-external-schedule"
            >
              <span class="text-text-1">{{ schedule.name || schedule.id }}</span>
              <span class="font-mono text-xs text-text-3">{{ schedule.cron }}</span>
            </li>
          </ul>
          <div class="flex items-center gap-2.5">
            <template v-if="schedulesAllowed">
              <span class="text-text-2" data-testid="agent-workspace-editor-schedules-allowed"
                >Runs on this machine</span
              >
              <div class="flex-1" />
              <BaseButton
                variant="secondary"
                size="sm"
                :busy="trustBusy"
                data-testid="agent-workspace-editor-schedules-stop"
                @click="changeSchedulesAllowed(false)"
                >Stop</BaseButton
              >
            </template>
            <template v-else>
              <span class="text-text-3" data-testid="agent-workspace-editor-schedules-off">Off on this machine</span>
              <div class="flex-1" />
              <BaseButton
                variant="secondary"
                size="sm"
                :disabled="trustBusy || allowingSchedules"
                data-testid="agent-workspace-editor-schedules-allow"
                @click="allowingSchedules = true"
                >Allow on this machine…</BaseButton
              >
            </template>
          </div>
          <InlineError
            v-if="trustError && !allowingSchedules"
            variant="line"
            :message="trustError"
            testid="agent-workspace-editor-schedules-error"
          />
        </section>
      </div>

      <div v-if="!external" class="flex flex-col gap-3">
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

      <template v-if="!external">
        <CommandField v-model="command" :busy="busy" />
        <FormField
          v-slot="{ id }"
          label="Context"
          hint="Standing instructions for this workspace's agent: conventions, goals, links. Hive writes them to the end of the generated AGENTS.gen.md, which AGENTS.md imports."
        >
          <TextArea
            :id="id"
            v-model="context"
            :rows="5"
            placeholder="Optional"
            :disabled="busy"
            data-testid="agent-workspace-editor-context"
            class="leading-relaxed"
          />
        </FormField>
        <McpServerList v-model="selectedMCPs" :busy="busy" />
        <SkillPackageList v-model="selectedSkills" :busy="busy" />
        <ScheduleList v-model:cards="schedules.cards" :busy="busy" @open="schedules.open" @run="schedules.runNow" />

        <p v-if="!creating" class="border-t border-border pt-4 text-xs leading-relaxed text-text-4">
          Saving rewrites these fields in agent-workspace.yaml and re-syncs the workspace's generated files. Comments
          and anything else in the file stay as written — edit the file for those.
        </p>
      </template>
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
        :title="external ? 'Remove this workspace from Hive?' : 'Delete this workspace?'"
        :description="deleteDescription"
        :confirm-label="external ? 'Remove' : 'Delete'"
        :busy="busy"
        :error="error"
        testid="agent-workspace-editor-delete-confirm"
        @confirm="emit('delete', workspace!.dir)"
        @cancel="confirming = false"
      />
      <InlineConfirm
        v-else-if="allowingSchedules"
        class="-mx-4.5 -my-3.25"
        title="Run this workspace's schedules on this machine?"
        :description="`The agent-workspace.yaml in ${workspace!.path} can change, so anyone who can change it changes what runs here unattended. Hive stores this choice on this machine only.`"
        confirm-label="Allow"
        cancel-label="Cancel"
        :busy="trustBusy"
        :error="trustError"
        testid="agent-workspace-editor-schedules-confirm"
        @confirm="changeSchedulesAllowed(true)"
        @cancel="allowingSchedules = false"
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
          {{ external ? 'Remove from Hive' : 'Delete workspace' }}
        </button>
        <div class="flex-1" />
        <BaseButton
          variant="secondary"
          size="sm"
          :disabled="busy"
          data-testid="agent-workspace-editor-cancel"
          @click="cancel"
          >{{ external ? 'Close' : 'Cancel' }}</BaseButton
        >
        <BaseButton
          v-if="!external"
          size="sm"
          :busy="busy"
          :disabled="!valid"
          data-testid="agent-workspace-editor-save"
          @click="submit"
        >
          {{ creating ? 'Create workspace' : 'Save' }}
        </BaseButton>
      </div>
    </template>
  </DrawerSheet>
</template>
