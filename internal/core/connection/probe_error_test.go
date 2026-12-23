package connection

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProbeErrorRedactsDetails(t *testing.T) {
	for _, tt := range []struct {
		cause error
		want  string
	}{
		{context.DeadlineExceeded, "超时设置 7s"},
		{context.Canceled, "取消"},
		{&tls.CertificateVerificationError{Err: errors.New("private cert")}, "证书校验失败"},
		{&net.DNSError{Name: "private.host", Err: "no such host"}, "DNS"},
		{io.ErrUnexpectedEOF, "中断"},
		{&net.OpError{Op: "read", Err: errors.New("private endpoint")}, "中断"},
		{errors.New("private challenge"), "HTTPS 请求失败"},
	} {
		err := &url.Error{Op: "Get", URL: "https://private.host/?token=private", Err: tt.cause}
		got := probeError(err, 7*time.Second).Error()
		if !strings.Contains(got, tt.want) || strings.Contains(got, "private") {
			t.Errorf("unexpected diagnostic %q", got)
		}
	}
}
