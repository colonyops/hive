import {
  SetTaskViews as PersistTaskViews,
  TaskViews as GetTaskViews,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice'
import type { TaskView as WireTaskView } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import type { SavedTaskView } from '../lib/taskViews'
import { defineStore } from './defineStore'
import { usePersistedSetting } from './usePersistedSetting'

function fromWire(views: WireTaskView[] | null): SavedTaskView[] {
  return (views ?? []).map((view) => ({ id: view.id, name: view.name, query: view.query ?? '' }))
}

/** The saved task views, which every Tasks tab shares. */
export const useSavedTaskViews = defineStore('savedTaskViews', () =>
  usePersistedSetting<SavedTaskView[]>({
    initial: [],
    read: async () => fromWire(await GetTaskViews()),
    write: (next) => PersistTaskViews(next.map((view) => ({ ...view }))),
    label: 'the task views',
  }),
)
