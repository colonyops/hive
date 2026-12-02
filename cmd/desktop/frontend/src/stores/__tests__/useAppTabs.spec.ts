import { describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { useAppTabs } from '../useAppTabs'

describe('useAppTabs', () => {
  it('adds a tab once and keeps the order it was added in', () => {
    const tabs = useAppTabs()
    tabs.add('drive')
    tabs.add('applet:clock')
    tabs.add('drive')
    expect(tabs.tabs.value).toEqual(['drive', 'applet:clock'])
  })

  it('persists the strip and drops what it cannot render', () => {
    localStorage.setItem('hive.titlebar.tabs', JSON.stringify(['tasks', 'inbox', 'bogus', 'tasks', 'applet:x']))
    expect(useAppTabs().tabs.value).toEqual(['tasks', 'applet:x'])
  })

  it('moves a tab before another, or to the end', () => {
    const tabs = useAppTabs()
    tabs.add('drive')
    tabs.add('tasks')
    tabs.add('settings')
    tabs.move('settings', 'drive')
    expect(tabs.tabs.value).toEqual(['settings', 'drive', 'tasks'])
    tabs.move('settings', null)
    expect(tabs.tabs.value).toEqual(['drive', 'tasks', 'settings'])
  })

  it('returns to the last tab visited that is still in the strip', () => {
    const tabs = useAppTabs()
    tabs.add('drive')
    tabs.add('tasks')
    tabs.visited('code')
    tabs.visited('drive')
    tabs.visited('tasks')
    tabs.remove('drive')
    expect(tabs.previous('tasks')).toBe('code')
    expect(tabs.previous('code')).toBe('tasks')
  })

  it('keeps copies of a page in the strip across a relaunch', () => {
    localStorage.setItem('hive.titlebar.tabs', JSON.stringify(['tasks', 'tasks:2', 'drive:3', 'runs:2']))
    expect(useAppTabs().tabs.value).toEqual(['tasks', 'tasks:2', 'drive:3'])
  })

  it('finds the copy of a page visited last, or the first open one', () => {
    const tabs = useAppTabs()
    expect(tabs.latest('tasks')).toBeNull()
    tabs.add('tasks')
    tabs.add('tasks:2')
    expect(tabs.latest('tasks')).toBe('tasks')
    tabs.visited('tasks:2')
    tabs.visited('drive')
    expect(tabs.latest('tasks')).toBe('tasks:2')
    tabs.remove('tasks:2')
    expect(tabs.latest('tasks')).toBe('tasks')
  })

  it('names a Drive or Tasks tab, and a blank name goes back to the default', async () => {
    const tabs = useAppTabs()
    tabs.add('tasks:2')
    tabs.add('runs')
    tabs.rename('tasks:2', '  Release triage ')
    tabs.rename('runs', 'Mine')
    expect(tabs.names.value).toEqual({ 'tasks:2': 'Release triage' })
    await nextTick()
    expect(JSON.parse(localStorage.getItem('hive.titlebar.names') ?? '{}')).toEqual({ 'tasks:2': 'Release triage' })

    tabs.rename('tasks:2', '  ')
    expect(tabs.names.value).toEqual({})
  })

  it('drops a name with its tab, and ignores one for a tab not in the strip', () => {
    localStorage.setItem('hive.titlebar.tabs', JSON.stringify(['drive:2']))
    localStorage.setItem('hive.titlebar.names', JSON.stringify({ 'drive:2': 'Specs', 'tasks:3': 'Old', settings: 'X' }))
    const tabs = useAppTabs()
    expect(tabs.names.value).toEqual({ 'drive:2': 'Specs' })

    tabs.remove('drive:2')
    tabs.add('drive:2')
    expect(tabs.names.value).toEqual({})
  })

  it('falls back to Inbox with nothing visited', () => {
    expect(useAppTabs().previous('tasks')).toBe('inbox')
  })
})
