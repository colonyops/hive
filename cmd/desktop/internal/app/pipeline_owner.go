package app

// OwnsPipeline reports whether this process polls sources, runs flows and
// dispatches actions (ADR the-pipeline-has-one-owner-per-data-directory).
func (a *App) OwnsPipeline() bool { return a.ownership.Owns() }

// PipelineOwnerPID returns the pid of the process that owns the pipeline, or 0
// when another process owns it and its pid is unknown.
func (a *App) PipelineOwnerPID() int { return a.ownership.OwnerPID() }

// pipelineRefusal is empty in the owner, and otherwise says who owns the
// pipeline, for the errors a reader returns.
func (a *App) pipelineRefusal() string { return a.ownership.Refusal() }

// pipelineOwnerOf calls refusal, a service's view of pipelineRefusal. A nil
// refusal means this process owns the pipeline.
func pipelineOwnerOf(refusal func() string) string {
	if refusal == nil {
		return ""
	}
	return refusal()
}
