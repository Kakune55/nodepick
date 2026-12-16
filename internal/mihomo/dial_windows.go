package mihomo

import (
	"context"
	"github.com/tailscale/go-winio"
	"net"
	"strings"
)

const defaultIPC = "\\\\.\\pipe\\verge-mihomo"

func endpoint(pipe, _ string) string {
	if strings.HasPrefix(pipe, "\\\\.\\pipe\\") {
		return pipe
	}
	return ""
}
func dialIPC(ctx context.Context, path string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, path)
}
