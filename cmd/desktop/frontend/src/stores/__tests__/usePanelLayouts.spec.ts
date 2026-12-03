import { nextTick } from 'vue'
import { beforeEach, describe, expect, it } from 'vitest'
import { openTab, panelBoxes, panelsOf, resizeSplit, splitBoxes, splitPanel } from '../../lib/panelLayout'
import { resetStores } from '../defineStore'
import { useChatPanelLayouts, usePanelLayouts } from '../usePanelLayouts'

const STORAGE_KEY = 'hive.code.panel-layouts'
const docs = { id: 'docs', kind: 'docs' }
const diff = { id: 'diff', kind: 'diff' }

describe('usePanelLayouts', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('keeps each key to its own tabs and splits', () => {
    const layouts = usePanelLayouts()
    layouts.apply('a', (layout) => splitPanel(layout, 'p0', 'row'))
    layouts.apply('b', (layout) => openTab(layout, docs))

    expect(panelsOf(layouts.layoutOf('a'))).toHaveLength(2)
    expect(panelsOf(layouts.layoutOf('b'))).toHaveLength(1)
    expect(panelsOf(layouts.layoutOf('b'))[0].activeTab).toBe('docs')
  })

  it('brings tabs, nested splits and sizes back after the app restarts', async () => {
    const layouts = usePanelLayouts()
    layouts.apply('a', (layout) => {
      const one = splitPanel(openTab(layout, diff), 'p0', 'row')
      const two = splitPanel(one, panelsOf(one)[1].id, 'column')
      return resizeSplit(two, splitBoxes(two)[0].split.id, 0.3)
    })
    const before = layouts.layoutOf('a')
    await nextTick()

    resetStores()

    const after = usePanelLayouts().layoutOf('a')
    expect(after).toEqual(before)
    expect([...panelBoxes(after).values()][0].width).toBe(0.3)
  })

  it('forgets a key completely', async () => {
    const layouts = usePanelLayouts()
    layouts.apply('a', (layout) => openTab(layout, diff))
    layouts.forget('a')
    await nextTick()

    expect(panelsOf(layouts.layoutOf('a'))[0].tabs).toEqual([])
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')).toEqual({})
  })

  it('forgets every key the rule says is gone, and keeps the rest', () => {
    const layouts = usePanelLayouts()
    layouts.apply('a', (layout) => openTab(layout, diff))
    layouts.apply('b', (layout) => openTab(layout, docs))
    layouts.retain((key) => key === 'b')

    expect(panelsOf(layouts.layoutOf('a'))[0].tabs).toEqual([])
    expect(panelsOf(layouts.layoutOf('b'))[0].tabs).toHaveLength(1)
  })

  it('writes nothing when a rule changes nothing', async () => {
    usePanelLayouts().apply('a', (layout) => layout)
    await nextTick()

    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')).toEqual({})
  })

  it('starts over from a stored layout that breaks the rules', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ a: { panels: [] } }))

    expect(panelsOf(usePanelLayouts().layoutOf('a'))).toHaveLength(1)
  })

  it('keeps Chats layouts out of the Code map, whatever the ids', async () => {
    usePanelLayouts().apply('7', (layout) => openTab(layout, diff))
    useChatPanelLayouts().apply('7', (layout) => openTab(layout, docs))
    await nextTick()

    expect(panelsOf(usePanelLayouts().layoutOf('7'))[0].activeTab).toBe('diff')
    expect(panelsOf(useChatPanelLayouts().layoutOf('7'))[0].activeTab).toBe('docs')

    usePanelLayouts().retain(() => false)
    expect(panelsOf(useChatPanelLayouts().layoutOf('7'))[0].tabs).toHaveLength(1)
    expect(JSON.parse(localStorage.getItem('hive.chats.panel-layouts') ?? '{}')).toHaveProperty('7')
  })

  describe('a chat Code shows under its tmux slug', () => {
    it('reads and writes the chat layout Chats holds', async () => {
      usePanelLayouts().link(new Map([['agentws-x', 'chat-1']]))
      useChatPanelLayouts().apply('chat-1', (layout) => openTab(layout, docs))
      usePanelLayouts().apply('agentws-x', (layout) => openTab(layout, diff))
      await nextTick()

      const tabs = (key: string) => panelsOf(useChatPanelLayouts().layoutOf(key))[0].tabs.map((tab) => tab.id)
      expect(tabs('chat-1')).toEqual(['docs', 'diff'])
      expect(panelsOf(usePanelLayouts().layoutOf('agentws-x'))[0].tabs.map((tab) => tab.id)).toEqual(['docs', 'diff'])
      expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')).not.toHaveProperty('agentws-x')
    })

    it('moves a layout Code held before the link, unless Chats has one', () => {
      usePanelLayouts().apply('agentws-a', (layout) => openTab(layout, diff))
      usePanelLayouts().apply('agentws-b', (layout) => openTab(layout, diff))
      useChatPanelLayouts().apply('chat-b', (layout) => openTab(layout, docs))

      usePanelLayouts().link(
        new Map([
          ['agentws-a', 'chat-a'],
          ['agentws-b', 'chat-b'],
        ]),
      )

      expect(panelsOf(useChatPanelLayouts().layoutOf('chat-a'))[0].activeTab).toBe('diff')
      expect(panelsOf(useChatPanelLayouts().layoutOf('chat-b'))[0].activeTab).toBe('docs')
      expect(usePanelLayouts().has('agentws-a')).toBe(false)
      expect(usePanelLayouts().has('agentws-b')).toBe(false)
    })

    it('leaves the chat layout alone when Code forgets the slug', () => {
      usePanelLayouts().link(new Map([['agentws-x', 'chat-1']]))
      usePanelLayouts().apply('agentws-x', (layout) => openTab(layout, docs))

      usePanelLayouts().forget('agentws-x')

      expect(panelsOf(useChatPanelLayouts().layoutOf('chat-1'))[0].activeTab).toBe('docs')
    })
  })

  it('tracks the key on screen, apart from the Chats store', () => {
    usePanelLayouts().markOnScreen('a')

    expect(usePanelLayouts().onScreen.value).toBe('a')
    expect(useChatPanelLayouts().onScreen.value).toBe('')

    usePanelLayouts().markOnScreen('')
    expect(usePanelLayouts().onScreen.value).toBe('')
  })

  it('exposes every stored layout for a reader that watches them', async () => {
    const layouts = usePanelLayouts()
    layouts.apply('a', (layout) => openTab(layout, docs))
    layouts.apply('b', (layout) => splitPanel(layout, 'p0', 'row'))
    await nextTick()

    expect(Object.keys(layouts.layouts.value)).toEqual(['a', 'b'])
    expect(panelsOf(layouts.layouts.value.b)).toHaveLength(2)
  })
})
