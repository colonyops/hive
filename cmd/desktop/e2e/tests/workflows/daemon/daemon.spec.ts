// The daemon server's hive config turns experimental.daemon on. The app
// spawns a hive daemon from its own binary at start, the daemon takes the
// pipeline lock, and the app runs as its client: it reads the shared store
// and gets its change signals from the daemon's Watch stream.
import { expect, tag, test } from '../../../fixtures/test.js'

test.describe('pipeline in the hive daemon', { tag: [tag.feed, tag.settings, tag.critical] }, () => {
  test.use({ server: 'daemon' })

  test('the daemon runs the pipeline and the app shows its inbox', async ({ page }) => {
    await page.goto('/#/settings/hive')
    await expect(page.getByTestId('pipeline-runner')).toHaveText(/^The hive daemon \(pid \d+\)$/)
    // e2e starts the daemon by spawning it, not through a service unit.
    await expect(page.getByTestId('pipeline-daemon-install')).toBeVisible()

    await page.goto('/')
    await expect(page.getByTestId('feed-item').first()).toBeVisible()
  })
})
