//go:build !unix

package desktopendpoint

// processAlive cannot tell on this platform, so a desktop that wrote no
// pipeline field counts as running: the daemon then leaves the pipeline alone.
func processAlive(int) bool { return true }
