import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import MessagesView from './MessagesView.vue'

const mocks = vi.hoisted(() => ({ Browse: vi.fn() }))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/messagesservice', () => ({
  Browse: mocks.Browse,
}))

const messages = [
  {
    id: 'm2',
    topic: 'agent.bob.inbox',
    sender: 'alice',
    session_id: 'alice',
    payload: '<script>not HTML</script>',
    created_at: '2026-12-01T12:00:00.123456789Z',
  },
  {
    id: 'm1',
    topic: 'build.events',
    sender: 'hive-desktop',
    payload: 'build finished',
    created_at: '2026-12-01T11:00:00.987654321Z',
  },
]

describe('MessagesView', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    mocks.Browse.mockReset().mockResolvedValue({ messages, topics: ['agent.bob.inbox', 'build.events'], more: false })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows the queue and full payload as text without executing HTML', async () => {
    const wrapper = mount(MessagesView)
    await flushPromises()
    expect(wrapper.findAll('[data-testid="messages-row"]')).toHaveLength(2)
    expect(wrapper.get('[data-testid="messages-payload"]').text()).toBe('<script>not HTML</script>')
    expect(wrapper.find('[data-testid="messages-payload"] script').exists()).toBe(false)
    await wrapper.findAll('[data-testid="messages-row"]')[1].trigger('click')
    expect(wrapper.get('[data-testid="messages-payload"]').text()).toBe('build finished')
    wrapper.unmount()
  })

  it('searches retained history and filters by exact sender', async () => {
    const wrapper = mount(MessagesView)
    await flushPromises()
    await wrapper.get('[data-testid="messages-search"]').setValue('hello%')
    await wrapper.get('[data-testid="messages-sender"]').setValue('alice')
    await vi.advanceTimersByTimeAsync(250)
    await flushPromises()
    expect(mocks.Browse).toHaveBeenLastCalledWith(
      expect.objectContaining({ query: 'hello%', sender: 'alice', beforeId: '' }),
    )
    await wrapper.get('[data-testid="messages-clear"]').trigger('click')
    await vi.advanceTimersByTimeAsync(250)
    expect(mocks.Browse).toHaveBeenLastCalledWith(expect.objectContaining({ query: '', sender: '' }))
    wrapper.unmount()
  })

  it('shows directed communication and filters the queue from a node', async () => {
    const wrapper = mount(MessagesView)
    await flushPromises()
    await wrapper.get('[data-testid="messages-view-mode-graph"]').trigger('click')
    expect(wrapper.get('[data-testid="messages-view-mode-graph"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="messages-view-mode-queue"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.findAll('[data-testid="messages-graph-edge"]')).toHaveLength(2)
    const bob = wrapper.findAll('[data-testid="messages-graph-node"]').find((node) => node.text().includes('bob'))!
    await bob.trigger('click')
    await vi.advanceTimersByTimeAsync(250)
    expect(mocks.Browse).toHaveBeenLastCalledWith(expect.objectContaining({ participant: 'bob' }))
    expect(wrapper.find('[data-testid="messages-list"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('pages with the original nanosecond timestamp and pauses live refresh in history', async () => {
    mocks.Browse.mockResolvedValueOnce({ messages, topics: [], more: true }).mockResolvedValue({
      messages: [{ ...messages[0], id: 'older' }],
      topics: [],
      more: false,
    })
    const wrapper = mount(MessagesView)
    await flushPromises()
    await wrapper.get('[data-testid="messages-older"]').trigger('click')
    await flushPromises()
    expect(mocks.Browse).toHaveBeenLastCalledWith(
      expect.objectContaining({ beforeId: 'm1', beforeCreatedAt: messages[1].created_at }),
    )
    const calls = mocks.Browse.mock.calls.length
    await vi.advanceTimersByTimeAsync(6000)
    expect(mocks.Browse).toHaveBeenCalledTimes(calls)
    await wrapper.get('[data-testid="messages-newer"]').trigger('click')
    await flushPromises()
    expect(mocks.Browse).toHaveBeenLastCalledWith(expect.objectContaining({ beforeId: '', beforeCreatedAt: undefined }))
    wrapper.unmount()
  })

  it('supports pause, keyboard selection, and visible load errors', async () => {
    const wrapper = mount(MessagesView)
    await flushPromises()
    await wrapper.get('[data-testid="messages-list"]').trigger('keydown', { key: 'ArrowDown' })
    expect(wrapper.get('[data-testid="messages-payload"]').text()).toBe('build finished')
    await wrapper.get('[data-testid="messages-live"]').trigger('click')
    await vi.advanceTimersByTimeAsync(6000)
    expect(mocks.Browse).toHaveBeenCalledTimes(1)
    mocks.Browse.mockRejectedValueOnce(new Error('Database offline'))
    await wrapper.get('[data-testid="messages-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="messages-error"]').text()).toBe('Database offline')
    expect(wrapper.findAll('[data-testid="messages-row"]')).toHaveLength(2)
    wrapper.unmount()
  })

  it('explains an empty message bus', async () => {
    mocks.Browse.mockResolvedValue({ messages: [], topics: [], more: false })
    const wrapper = mount(MessagesView)
    await flushPromises()
    expect(wrapper.get('[data-testid="messages-empty"]').text()).toContain('No messages yet')
    wrapper.unmount()
  })
})
