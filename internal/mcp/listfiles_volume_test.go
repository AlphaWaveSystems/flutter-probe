package mcp

import "testing"

// volumesDiffer decides, from two volume names, whether a link target is on another volume than the working directory. The names are what filepath.VolumeName
// answers on Windows; the table is plain strings so it runs on every system (the real function returns "" on Linux and macOS).
func TestVolumesDiffer(t *testing.T) {
	for _, c := range []struct {
		name         string
		target, root string
		want         bool
	}{
		{"the same drive", `C:`, `C:`, false},
		{"the same drive in another case", `c:`, `C:`, false},
		{"another drive", `D:`, `C:`, true},
		{"a UNC share when the root is on a drive", `\\host\share`, `C:`, true},
		{"the same UNC share", `\\host\share`, `\\host\share`, false},
		{"the same UNC share in another case", `\\HOST\Share`, `\\host\share`, false},
		{"another share on the same host", `\\host\other`, `\\host\share`, true},
		{"another host", `\\evil\share`, `\\host\share`, true},
		{"an extended path of the same drive (VolumeName keeps the prefix)", `\\?\C:`, `C:`, true},
		{"an extended UNC path", `\\?\UNC\host\share`, `C:`, true},
		{"a device path", `\\.\C:`, `C:`, true},
		{"a device path to a pipe", `\\.\pipe`, `C:`, true},
		{"both without a volume (Linux, macOS)", ``, ``, false},
		{"a target with a volume when the root has none", `C:`, ``, true},
		{"a target without one when the root has a drive", ``, `C:`, true},
	} {
		if got := volumesDiffer(c.target, c.root); got != c.want {
			t.Errorf("%s: volumesDiffer(%q, %q) = %v, want %v", c.name, c.target, c.root, got, c.want)
		}
	}
}
