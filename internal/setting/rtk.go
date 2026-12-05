// RTK availability lives here because the /settings Optimization panel owns the
// enable switch. The command rewrite itself lives in the shell tool.
package setting

import "os/exec"

// RTKBinary is the executable name of Rust Token Killer.
const RTKBinary = "rtk"

// RTKInstalled reports whether the rtk executable is on PATH.
func RTKInstalled() bool {
	_, err := exec.LookPath(RTKBinary)
	return err == nil
}
