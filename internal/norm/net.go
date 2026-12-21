package norm

import (
	"net"
	"strings"
)

// IsLoopbackHost reports whether host names the local machine: localhost or
// any loopback IP address (127.0.0.0/8, ::1).
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
