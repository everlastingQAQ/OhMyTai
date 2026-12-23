package bg

import (
	"os"

	"ohmytai/desktop/internal/appid"
)

// RunIconHelper runs the short-lived --icon-helper subprocess mode. It reads
// bounded requests on stdin, invokes the session-scoped artwork reader on
// demand, writes bounded JSON responses on stdout, and exits on idle timeout
// or parent disconnect. It never touches settings, the database, or the icons/
// cache directory.
func RunIconHelper() int {
	return appid.ServeIconHelper(os.Stdin, os.Stdout, appid.DefaultHelperIdle, nil)
}
