package cli

import "runtime/debug"

// version is set by release builds, with -ldflags "-X jumper/internal/cli.version=1.2.3".
var version string

// currentVersion falls back to what Go records when it builds from a git checkout.
func currentVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(unknown)"
}
