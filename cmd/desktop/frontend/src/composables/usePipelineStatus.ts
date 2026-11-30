import { errorText } from '../lib/appError'
import { ref } from 'vue'
import { Pipeline } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/systemservice'
import type { PipelineInfo } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'

// usePipelineStatus reads which process runs the inbox pipeline: this app,
// the hive daemon (with this app as its client), or another process.
export function usePipelineStatus() {
  const pipeline = ref<PipelineInfo | null>(null)
  const error = ref('')

  async function refresh(): Promise<void> {
    error.value = ''
    try {
      pipeline.value = await Pipeline()
    } catch (err) {
      error.value = errorText(err, 'Could not read who runs the inbox pipeline.')
    }
  }

  return { pipeline, error, refresh }
}
