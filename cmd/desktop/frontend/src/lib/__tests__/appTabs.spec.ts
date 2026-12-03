import { describe, expect, it } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '../../router'
import {
  globalTabLocation,
  instanceNumber,
  isGlobalTabId,
  modeOfTab,
  nextViewInstance,
  tabOfRoute,
  tabStripDensity,
  viewOfTab,
  VIEW_TABS,
} from '../appTabs'

describe('tabOfRoute', () => {
  it.each([
    ['/feed', 'inbox'],
    ['/flows/p1', 'inbox'],
    ['/profiles/p1/settings', 'inbox'],
    ['/terminal/s1', 'code'],
    ['/workspaces/hive', 'chats'],
    ['/drive', 'drive'],
    ['/tasks', 'tasks'],
    ['/messages', 'messages'],
    ['/tasks/1', 'tasks'],
    ['/tasks/3', 'tasks:3'],
    ['/drive/2', 'drive:2'],
    ['/settings/applets', 'settings'],
    ['/applets/pomodoro', 'applet:pomodoro'],
  ])('puts %s under the %s tab', (path, tab) => {
    const route = createAppRouter(createMemoryHistory()).resolve(path)
    expect(tabOfRoute(route.name, route.params)).toBe(tab)
  })

  // Each default location has to come back to the tab it opens, or adding a tab would
  // land the user on a page the strip does not select.
  it('opens every global tab on a route that selects it', () => {
    const router = createAppRouter(createMemoryHistory())
    for (const id of [...VIEW_TABS, 'applet:clock' as const, 'tasks:2' as const, 'drive:7' as const]) {
      const route = router.resolve(globalTabLocation(id))
      expect(tabOfRoute(route.name, route.params)).toBe(id)
    }
  })
})

describe('isGlobalTabId', () => {
  it('accepts the built-in pages and applets, and nothing pinned or empty', () => {
    expect(isGlobalTabId('drive')).toBe(true)
    expect(isGlobalTabId('applet:clock')).toBe(true)
    expect(isGlobalTabId('applet:')).toBe(false)
    expect(isGlobalTabId('inbox')).toBe(false)
    expect(isGlobalTabId(3)).toBe(false)
  })

  it('accepts a second or later copy of Drive or Tasks, and no other copy', () => {
    expect(isGlobalTabId('tasks:2')).toBe(true)
    expect(isGlobalTabId('drive:12')).toBe(true)
    expect(isGlobalTabId('tasks:1')).toBe(false)
    expect(isGlobalTabId('tasks:02')).toBe(false)
    expect(isGlobalTabId('tasks:x')).toBe(false)
    expect(isGlobalTabId('runs:2')).toBe(false)
    expect(isGlobalTabId('settings:2')).toBe(false)
  })
})

describe('tabStripDensity', () => {
  const space = { pinnedLabeledWidth: 230, globalCount: 4, globalSelected: true }

  it('shows every label when the strip is unmeasured or roomy', () => {
    expect(tabStripDensity({ ...space, width: 0 })).toEqual({ globalLabels: true, pinnedLabels: true })
    expect(tabStripDensity({ ...space, width: 1200 })).toEqual({ globalLabels: true, pinnedLabels: true })
  })

  it('drops the global labels first, then the pinned ones', () => {
    // 230 pinned + 32 add + 17 separator leaves 321 for four tabs: under 4 × 84 + gaps.
    expect(tabStripDensity({ ...space, width: 600 })).toEqual({ globalLabels: false, pinnedLabels: true })
    expect(tabStripDensity({ ...space, width: 400 })).toEqual({ globalLabels: false, pinnedLabels: false })
  })

  it('keeps labels with no global tabs at any width that fits the pinned ones', () => {
    expect(tabStripDensity({ ...space, globalCount: 0, globalSelected: false, width: 300 })).toEqual({
      globalLabels: true,
      pinnedLabels: true,
    })
  })
})

describe('view instances', () => {
  it('reads the page and copy number a tab shows', () => {
    expect(viewOfTab('tasks:3')).toBe('tasks')
    expect(viewOfTab('drive')).toBe('drive')
    expect(viewOfTab('applet:clock')).toBeNull()
    expect(instanceNumber('tasks')).toBe(1)
    expect(instanceNumber('tasks:3')).toBe(3)
    expect(modeOfTab('drive:2')).toBe('drive')
  })

  it('gives a new copy the lowest number not open, starting with the bare id', () => {
    expect(nextViewInstance('tasks', [])).toBe('tasks')
    expect(nextViewInstance('tasks', ['drive', 'tasks'])).toBe('tasks:2')
    expect(nextViewInstance('tasks', ['tasks', 'tasks:3'])).toBe('tasks:2')
    expect(nextViewInstance('tasks', ['tasks:2'])).toBe('tasks')
  })
})
