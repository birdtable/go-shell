//go:build !windows

package shell

// LocalSystem is the System this process runs on: SystemWindows on Windows and SystemUnix on every other.
func LocalSystem() System { return SystemUnix }
