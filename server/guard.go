// Guard keeps Kensen private to local browser access.
package server

import (
	"net/http"

	"github.com/ShashankRaoCoding/kumo"
)

// Guard refuses requests whose Host is a domain name (DNS rebinding) and
// cross-site requests that change things. It is kumo.Guard, which Start
// already applies to every request, so it only needs calling by hand when
// a handler is served outside kumo's Server.
func Guard(next http.Handler) http.Handler {
	return kumo.Guard(next)
}
