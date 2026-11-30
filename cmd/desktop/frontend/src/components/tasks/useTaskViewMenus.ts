import { computed, ref, type Ref } from 'vue'
import IconLayers from '~icons/lucide/layers'
import IconList from '~icons/lucide/list'
import IconSave from '~icons/lucide/save'
import IconSettings from '~icons/lucide/settings-2'
import IconUndo from '~icons/lucide/undo-2'
import type { MenuEntry } from '@hive/ui/types/menu'
import type { TaskItem } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { TASK_STATUSES, type TaskStatus } from '../../lib/tasksPresentation'
import { ALL_TASKS_VIEW_ID, BUILT_IN_TASK_VIEWS, taskStatusLabel, type TaskCondition } from '../../lib/taskViews'
import { useTasks } from '../../stores/useTasks'
import { useTaskViews } from '../../stores/useTaskViews'

export type TaskViewMenus = ReturnType<typeof useTaskViewMenus>

function splitId(id: string): [string, string] {
  const at = id.indexOf(':')
  return at < 0 ? [id, ''] : [id.slice(0, at), id.slice(at + 1)]
}

/** The menus that drive the Tasks view's saved views: the view switcher, the filter dropdown, and each chip's editor. */
export function useTaskViewMenus(items: Ref<readonly TaskItem[]>) {
  const views = useTaskViews()
  const { repoKey, repoKeys, setRepoKey } = useTasks()

  // The repository is the list's scope, read from the backend per repo, so it
  // lives in the filter menu but is not a saved condition. A scoped repo with
  // no items (opened from a session whose repo has none yet) stays listed so
  // it can be seen and unchecked.
  const repoChoices = computed(() => {
    const keys = [...repoKeys.value]
    if (repoKey.value && !keys.includes(repoKey.value)) keys.push(repoKey.value)
    return keys
  })

  const knownTags = computed(() => {
    const tags = new Set<string>()
    for (const item of items.value) for (const tag of item.tags ?? []) tags.add(tag)
    return [...tags].sort((a, b) => a.localeCompare(b))
  })

  /** Whether the dialog that names a new view from the current filter is open. */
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
        checked: views.activeViewId.value === view.id,
        testid: BUILT_IN_TASK_VIEWS.includes(view) ? `tasks-view-option-${view.id}` : 'tasks-view-option',
      })),
    ]
    if (views.dirty.value) {
      entries.push({ kind: 'separator' }, { kind: 'label', text: 'This view' })
      if (!views.activeIsBuiltIn.value) {
        entries.push({
          kind: 'action',
          id: 'view-save',
          label: `Save changes to ${views.activeView.value?.name}`,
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
        { kind: 'action', id: 'view-reset', label: 'Reset to saved view', icon: IconUndo, testid: 'tasks-view-reset' },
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
    else if (id === 'view-reset') views.reset()
    else if (id === 'view-manage') managing.value = true
  }

  const filterEntries = computed<MenuEntry[]>(() => [
    { kind: 'label', text: 'Filter by' },
    {
      kind: 'submenu',
      id: 'repo',
      label: 'Repository',
      search: { label: 'Find a repository', testid: 'tasks-filter-repo-search' },
      testid: 'tasks-filter-repo',
      entries: [
        { kind: 'action', id: 'repo:', label: 'All repositories', checked: repoKey.value === '' },
        ...repoChoices.value.map<MenuEntry>((key) => ({
          kind: 'action',
          id: `repo:${key}`,
          label: key,
          checked: repoKey.value === key,
        })),
      ],
    },
    {
      kind: 'submenu',
      id: 'tag',
      label: 'Tag',
      search: { label: 'Filter tags' },
      testid: 'tasks-filter-tag',
      entries: knownTags.value.length
        ? knownTags.value.map<MenuEntry>((tag) => ({ kind: 'action', id: `tag:${tag}`, label: tag }))
        : [{ kind: 'action', id: 'noop', label: 'No tagged tasks', disabled: true }],
    },
    {
      kind: 'submenu',
      id: 'status',
      label: 'Status',
      testid: 'tasks-filter-status',
      entries: TASK_STATUSES.map<MenuEntry>((status) => ({
        kind: 'action',
        id: `status:${status}`,
        label: taskStatusLabel(status),
      })),
    },
    {
      kind: 'submenu',
      id: 'assignee',
      label: 'Assignee',
      testid: 'tasks-filter-assignee',
      entries: [
        { kind: 'action', id: 'assignee:assigned', label: 'Assigned to an agent' },
        { kind: 'action', id: 'assignee:unassigned', label: 'Unassigned' },
      ],
    },
    {
      kind: 'submenu',
      id: 'type',
      label: 'Type',
      testid: 'tasks-filter-type',
      entries: [
        { kind: 'action', id: 'type:epic', label: 'Epic' },
        { kind: 'action', id: 'type:task', label: 'Task' },
      ],
    },
    {
      kind: 'submenu',
      id: 'blocked',
      label: 'Blocked',
      testid: 'tasks-filter-blocked',
      entries: [
        { kind: 'action', id: 'blocked:yes', label: 'Blocked' },
        { kind: 'action', id: 'blocked:no', label: 'Not blocked' },
      ],
    },
  ])

  function onFilterSelect(id: string): void {
    const [field, value] = splitId(id)
    if (field === 'repo') setRepoKey(value)
    else if (field === 'tag') views.addCondition({ field: 'tag', op: 'any', values: [value] })
    else if (field === 'status') views.addCondition({ field: 'status', op: 'any', values: [value as TaskStatus] })
    else if (field === 'assignee')
      views.addCondition({ field: 'assignee', op: 'is', value: value as 'assigned' | 'unassigned' })
    else if (field === 'type') views.addCondition({ field: 'type', op: 'is', value: value as 'epic' | 'task' })
    else if (field === 'blocked') views.addCondition({ field: 'blocked', op: 'is', value: value as 'yes' | 'no' })
  }

  function chipEntries(condition: TaskCondition): MenuEntry[] {
    switch (condition.field) {
      case 'tag':
        return [
          { kind: 'action', id: 'op:any', label: 'Is any of', checked: condition.op === 'any' },
          { kind: 'action', id: 'op:all', label: 'Has all of', checked: condition.op === 'all' },
          { kind: 'action', id: 'op:none', label: 'Is none of', checked: condition.op === 'none' },
          { kind: 'separator' },
          // A tag typed into the search box may name no loaded task; it stays pickable so it can be unchecked.
          ...[...new Set([...knownTags.value, ...condition.values])].map<MenuEntry>((tag) => ({
            kind: 'action',
            id: `val:${tag}`,
            label: tag,
            checked: condition.values.includes(tag),
          })),
        ]
      case 'status':
        return [
          { kind: 'action', id: 'op:any', label: 'Is', checked: condition.op === 'any' },
          { kind: 'action', id: 'op:none', label: 'Is not', checked: condition.op === 'none' },
          { kind: 'separator' },
          ...TASK_STATUSES.map<MenuEntry>((status) => ({
            kind: 'action',
            id: `val:${status}`,
            label: taskStatusLabel(status),
            checked: condition.values.includes(status),
          })),
        ]
      case 'assignee':
        return [
          {
            kind: 'action',
            id: 'val:assigned',
            label: 'Assigned to an agent',
            checked: condition.value === 'assigned',
          },
          { kind: 'action', id: 'val:unassigned', label: 'Unassigned', checked: condition.value === 'unassigned' },
        ]
      case 'type':
        return [
          { kind: 'action', id: 'val:epic', label: 'Epic', checked: condition.value === 'epic' },
          { kind: 'action', id: 'val:task', label: 'Task', checked: condition.value === 'task' },
        ]
      case 'blocked':
        return [
          { kind: 'action', id: 'val:yes', label: 'Blocked', checked: condition.value === 'yes' },
          { kind: 'action', id: 'val:no', label: 'Not blocked', checked: condition.value === 'no' },
        ]
      default:
        return [{ kind: 'action', id: 'noop', label: 'Not supported in this version', disabled: true }]
    }
  }

  // The chip's menu stays open after a choice, so several values can be picked in one go.
  function onChipSelect(index: number, id: string): void {
    const condition = views.draft.value.conditions[index]
    const [kind, value] = splitId(id)
    if (kind === 'op') {
      views.updateCondition(index, { ...condition, op: value } as TaskCondition)
      return
    }
    switch (condition.field) {
      case 'tag': {
        const values = condition.values.includes(value)
          ? condition.values.filter((v) => v !== value)
          : [...condition.values, value]
        views.updateCondition(index, { ...condition, values })
        break
      }
      case 'status': {
        const status = value as TaskStatus
        const values = condition.values.includes(status)
          ? condition.values.filter((v) => v !== status)
          : [...condition.values, status]
        views.updateCondition(index, { ...condition, values })
        break
      }
      case 'assignee':
      case 'type':
      case 'blocked':
        views.updateCondition(index, { ...condition, value } as TaskCondition)
        break
    }
  }

  function onSaveAs(name: string): void {
    saving.value = false
    views.saveAs(name)
  }

  return {
    viewEntries,
    onViewSelect,
    filterEntries,
    onFilterSelect,
    chipEntries,
    onChipSelect,
    saving,
    managing,
    onSaveAs,
  }
}
