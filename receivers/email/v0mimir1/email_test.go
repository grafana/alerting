package v0mimir1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"syscall"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/stretchr/testify/require"

	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestNotifyWithIPv6Smarthost(t *testing.T) {
	listener, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback})
	if errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EADDRNOTAVAIL) {
		t.Skipf("IPv6 loopback is not available: %v", err)
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	deadline := time.Now().Add(5 * time.Second)
	require.NoError(t, listener.SetDeadline(deadline))

	settings := fmt.Appendf(nil, `{"to":"to@example.com","from":"from@example.com","smarthost":%q}`, listener.Addr().String())
	logger := log.NewNopLogger()
	cfg, err := templates.NewConfig("", "http://localhost", "", templates.Limits{})
	require.NoError(t, err)
	factory, err := templates.NewFactory(nil, cfg, logger)
	require.NoError(t, err)
	tmpl, err := factory.GetTemplate(templates.MimirKind)
	require.NoError(t, err)
	n, err := Factory.NewNotifier(json.RawMessage(settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: tmpl,
		Logger:   logger,
	})
	require.NoError(t, err)

	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() {
		_, err := n.Notify(ctx)
		done <- err
		_ = listener.Close()
	}()
	conn, err := listener.AcceptTCP()
	if err != nil {
		select {
		case notifyErr := <-done:
			require.NoError(t, notifyErr)
		case <-ctx.Done():
		}
		require.NoError(t, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(deadline))
	smtp := textproto.NewConn(conn)
	require.NoError(t, smtp.PrintfLine("220 test SMTP"))
	for _, exchange := range []struct{ command, reply string }{
		{"EHLO ", "250 test"},
		{"MAIL FROM:<from@example.com>", "250 OK"},
		{"RCPT TO:<to@example.com>", "250 OK"},
		{"DATA", "354 End with a dot"},
	} {
		line, err := smtp.ReadLine()
		require.NoError(t, err)
		require.Contains(t, line, exchange.command)
		require.NoError(t, smtp.PrintfLine("%s", exchange.reply))
	}
	body, err := smtp.ReadDotBytes()
	require.NoError(t, err)
	require.Contains(t, string(body), "To: to@example.com")
	require.NoError(t, smtp.PrintfLine("250 accepted"))
	line, err := smtp.ReadLine()
	require.NoError(t, err)
	require.Equal(t, "QUIT", line)
	require.NoError(t, smtp.PrintfLine("221 closing"))
	require.NoError(t, <-done)
}
