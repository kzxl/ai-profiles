package platform

import (
	"fmt"
	"path/filepath"
	"strings"
)

// IsBatch reports whether exe is a .cmd/.bat script (e.g. an npm shim), which
// Windows runs through cmd.exe with its own argument parsing.
func IsBatch(exe string) bool {
	ext := strings.ToLower(filepath.Ext(exe))
	return ext == ".cmd" || ext == ".bat"
}

// CheckBatchArgs refuses arguments that cmd.exe would interpret when exe is a
// batch script, so paths or model names can never inject commands.
func CheckBatchArgs(exe string, args []string) error {
	if !IsBatch(exe) {
		return nil
	}
	for _, a := range args {
		if i := strings.IndexAny(a, "&|<>^%!\"\r\n`"); i >= 0 {
			return fmt.Errorf("argument %q contains %q, which is unsafe for %s (a batch shim); use a path without special characters",
				a, a[i:i+1], filepath.Base(exe))
		}
	}
	return nil
}
