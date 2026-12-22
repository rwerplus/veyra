package singbox

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"veyra/internal/storage"
)

// VerifyLANListener checks the actual private-address SOCKS5 authentication
// before reporting shared access active. No CONNECT command is sent, so no
// destination socket or external network request is created.
func VerifyLANListener(ctx context.Context, s storage.GlobalSettings) error {
	if !s.AllowLAN {
		return nil
	}
	if err := storage.ValidateLAN(s); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	address := net.JoinHostPort(s.LANListenAddr, strconv.Itoa(s.LANPort))
	probe := func(offer byte, password string, expected byte) bool {
		c, e := (&net.Dialer{}).DialContext(ctx, "tcp", address)
		if e != nil {
			return false
		}
		defer c.Close()
		deadline, _ := ctx.Deadline()
		_ = c.SetDeadline(deadline)
		if _, e = c.Write([]byte{5, 1, offer}); e != nil {
			return false
		}
		response := make([]byte, 2)
		if _, e = io.ReadFull(c, response); e != nil || response[0] != 5 {
			return false
		}
		if offer == 0 {
			return response[1] == 255
		}
		if response[1] != 2 {
			return false
		}
		b := append([]byte{1, byte(len(s.LANUsername))}, []byte(s.LANUsername)...)
		b = append(b, byte(len(password)))
		b = append(b, []byte(password)...)
		if _, e = c.Write(b); e != nil {
			return false
		}
		if _, e = io.ReadFull(c, response); e != nil || response[0] != 1 {
			return false
		}
		return response[1] == expected
	}
	// Incorrect password is intentionally unrelated to the actual secret.
	if !probe(0, "", 255) || !probe(2, "wrong-auth-probe", 1) || !probe(2, s.LANPassword, 0) {
		return errors.New("局域网认证监听回读失败，未启用共享，请检查私网地址与端口")
	}
	return nil
}
