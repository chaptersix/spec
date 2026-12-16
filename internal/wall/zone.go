package wall

import (
	"io/fs"
	"strings"
)

// PortableName excludes host-specific aliases and alternate timezone trees.
// The caller still checks availability against its installed zone database.
func PortableName(name string) bool {
	if !fs.ValidPath(name) || name == "." || name == "Local" || name == "posixrules" {
		return false
	}
	return !(strings.ContainsAny(name, "\\:") || strings.Contains(name, "..") ||
		strings.HasPrefix(name, "right/") || strings.HasPrefix(name, "posix/"))
}
