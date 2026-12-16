//go:build !windows

package mihomo

import (
	"context"
	"net"
	"path/filepath"
)

const defaultIPC = "/tmp/verge/verge-mihomo.sock"

func endpoint(_, socket string) string {
	if filepath.IsAbs(socket) {
		return socket
	}
	return ""
}
func dialIPC(ctx context.Context, path string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", path)
}
