import { computed, ref, type Ref } from 'vue'
import IconLayers from '~icons/lucide/layers'
import IconList from '~icons/lucide/list'
import IconSave from '~icons/lucide/save'
import IconSettings from '~icons/lucide/settings-2'
import IconUndo from '~icons/lucide/undo-2'
import type { MenuEntry } from '@hive/ui/types/menu'
import type { TaskItem } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { TASK_STATUSES } from '../../lib/tasksPresentation'
import {
  ALL_TASKS_VIEW_ID,
  isBuiltInTaskView,
  queryHasValue,
  taskStatusLabel,
  type TaskFilterField,
} from '../../lib/taskViews'
import { useTasks } from '../../stores/useTasks'
import { useTaskViews } from '../../stores/useTaskViews'

export type TaskViewMenus = ReturnType<typeof useTaskViewMenus>

const FIELDS: readonly TaskFilterField[] = ['repo', 'tag', 'status', 'assignee', 'type', 'blocked']

function splitId(id: string): [TaskFilterField | null, string] {
  const at = id.indexOf(':')
  const field = id.slice(0, at) as TaskFilterField
  return at < 0 || !FIELDS.includes(field) ? [null, ''] : [field, id.slice(at + 1)]
}

/** The view switcher's menu and the Filter menu. Both read and write the search box's query. */
export function useTaskViewMenus(items: Ref<readonly TaskItem[]>) {
  const views = useTaskViews()
  const { repoKey, repoKeys } = useTasks()

  const knownTags = computed(() => {
    const tags = new Map<string, string>()
    for (const item of items.value) for (const tag of item.tags ?? []) tags.set(tag.toLowerCase(), tag)
    return [...tags.values()].sort((a, b) => a.localeCompare(b))
  })

  // A scoped repository with no items (opened from a session whose repo has
  // none yet) stays listed so it can be seen and unchecked.
  const repoChoices = computed(() => {
    const keys = [...repoKeys.value]
    if (repoKey.value && !keys.includes(repoKey.value)) keys.push(repoKey.value)
    return keys
  })

  /** Whether the dialog that names a new view from the query is open. */
  const saving = ref(false)

  /** Whether the drawer that renames, reorders, and deletes saved views is open. */
  const managing = ref(false)

  const viewEntries = computed<MenuEntry[]>(() => {
    const entries: MenuEntry[] = [
      { kind: 'label', text: 'Views' },
      ...views.allViews.value.map<MenuEntry>((view) => ({
        kind: 'action',
        id: `view:${view.id}`,
        label: view.name,
        icon: view.id === ALL_TASKS_VIEW_ID ? IconList : IconLayers,
        checked: views.activeView.value?.id === view.id,
        testid: isBuiltInTaskView(view.id) ? `tasks-view-option-${view.id}` : 'tasks-view-option',
      })),
    ]
    if (views.edited.value) {
      const basis = views.basisView.value
      entries.push({ kind: 'separator' }, { kind: 'label', text: 'This search' })
      if (basis && !isBuiltInTaskView(basis.id)) {
        entries.push({
          kind: 'action',
          id: 'view-save',
          label: `Save to ${basis.name}`,
          icon: IconSave,
          testid: 'tasks-view-save',
        })
      }
      entries.push(
        {
          kind: 'action',
          id: 'view-save-new',
          label: 'Save as new view…',
          icon: IconSave,
          testid: 'tasks-view-save-new',
        },
        {
          kind: 'action',
          id: 'view-reset',
          label: basis ? `Revert to ${basis.name}` : 'Clear search',
          icon: IconUndo,
          testid: 'tasks-view-reset',
        },
      )
    }
    if (views.views.value.length) {
      entries.push(
        { kind: 'separator' },
        { kind: 'action', id: 'view-manage', label: 'Manage views…', icon: IconSettings, testid: 'tasks-view-manage' },
      )
    }
    return entries
  })

  function onViewSelect(id: string): void {
    if (id.startsWith('view:')) views.select(id.slice('view:'.length))
    else if (id === 'view-save') views.save()
    else if (id === 'view-save-new') saving.value = true
    else if (id === 'view-reset') views.revert()
    else if (id === 'view-manage') managing.value = true
  }

  function option(field: TaskFilterField, value: string, label: string): MenuEntry {
    return {
      kind: 'action',
      id: `${field}:${value}`,
      label,
      checked: queryHasValue(views.parsed.value, field, value),
    }
  }

  const filterEntries = computed<MenuEntry[]>(() => [
    { kind: 'label', text: 'Filter by' },
    {
      kind: 'submenu',
      id: 'repo',
      label: 'Repository',
      search: { label: 'Find a repository', testid: 'tasks-filter-repo-search' },
      testid: 'tasks-filter-repo',
      panelTestid: 'tasks-filter-repo-panel',
      entries: [option('repo', '', 'All repositories'), ...repoChoices.value.map((key) => option('repo', key, key))],
    },
    {
      kind: 'submenu',
      id: 'tag',
      label: 'Tag',
      search: { label: 'Filter tags' },
      testid: 'tasks-filter-tag',
      entries: knownTags.value.length
        ? knownTags.value.map((tag) => option('tag', tag, tag))
        : [{ kind: 'action', id: 'noop', label: 'No tagged tasks', disabled: true }],
    },
    {
      kind: 'submenu',
      id: 'status',
      label: 'Status',
      testid: 'tasks-filter-status',
      entries: TASK_STATUSES.map((status) => option('status', status, taskStatusLabel(status))),
    },
    {
      kind: 'submenu',
      id: 'assignee',
      label: 'Assignee',
      testid: 'tasks-filter-assignee',
      entries: [option('assignee', 'assigned', 'Assigned to an agent'), option('assignee', 'unassigned', 'Unassigned')],
    },
    {
      kind: 'submenu',
      id: 'type',
      label: 'Type',
      testid: 'tasks-filter-type',
      entries: [option('type', 'epic', 'Epic'), option('type', 'task', 'Task')],
    },
    {
      kind: 'submenu',
      id: 'blocked',
      label: 'Blocked',
      testid: 'tasks-filter-blocked',
      entries: [option('blocked', 'yes', 'Blocked'), option('blocked', 'no', 'Not blocked')],
    },
  ])

  function onFilterSelect(id: string): void {
    const [field, value] = splitId(id)
    if (field) views.toggle(field, value)
  }

  function onSaveAs(name: string): void {
    saving.value = false
    views.saveAs(name)
  }

  return { viewEntries, onViewSelect, filterEntries, onFilterSelect, saving, managing, onSaveAs }
}
