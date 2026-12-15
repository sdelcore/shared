// Package buildinfo identifies tagged and local builds without release-time flags.
package buildinfo

import "runtime/debug"

func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	version := "dev"
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision := setting.Value
			if len(revision) > 12 {
				revision = revision[:12]
			}
			version += "+" + revision
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if modified {
		version += ".dirty"
	}
	return version
}
