// Copyright 2026 Grafana Labs
// SPDX-License-Identifier: AGPL-3.0-only

package v0mimir1

import (
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/stretchr/testify/require"

	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestEmailImplicitTLS(t *testing.T) {
	for _, tc := range []struct {
		port     string
		override string
		want     bool
	}{
		{port: "465", want: true},
		{port: "465", override: "null", want: true},
		{port: "465", override: "true", want: true},
		{port: "465", override: "false", want: false},
		{port: "587", want: false},
		{port: "587", override: "null", want: false},
		{port: "587", override: "true", want: true},
		{port: "587", override: "false", want: false},
	} {
		t.Run(tc.port+"/"+tc.override, func(t *testing.T) {
			settings := fmt.Sprintf(`{"to":"to@example.com","from":"from@example.com","smarthost":"localhost:%s"`, tc.port)
			if tc.override != "" {
				settings += `,"force_implicit_tls":` + tc.override
			}
			cfg, err := NewConfig(json.RawMessage(settings+"}"), receiversTesting.DecryptForTesting(nil))
			require.NoError(t, err)
			e := New(&cfg, templates.ForTests(t).Template, log.NewNopLogger())
			require.Equal(t, tc.want, e.useImplicitTLS())

			encoded, err := receivers.PlainSecretsJSON.Marshal(cfg)
			require.NoError(t, err)
			var stored map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(encoded, &stored))
			if tc.override == "" || tc.override == "null" {
				require.NotContains(t, stored, "force_implicit_tls")
				return
			}
			require.Equal(t, json.RawMessage(tc.override), stored["force_implicit_tls"])
		})
	}
}

func TestEmailNativeFactorySettings(t *testing.T) {
	const required = `"to":"to@example.com","from":"from@example.com","smarthost":"localhost:465"`
	for _, tc := range []struct {
		name, extra, wantError string
	}{
		{name: "string TLS override", extra: `,"force_implicit_tls":"true"`, wantError: "cannot unmarshal string"},
		{name: "padded threading date", extra: `,"threading":{"enabled":true,"thread_by_date":" daily "}`, wantError: "threading.thread_by_date must be either 'none' or 'daily'"},
		{name: "multibyte threading date", extra: `,"threading":{"enabled":true,"thread_by_date":"日次"}`, wantError: "threading.thread_by_date must be either 'none' or 'daily'"},
		{name: "overlong threading date", extra: `,"threading":{"enabled":true,"thread_by_date":"daily-daily-daily-daily"}`, wantError: "threading.thread_by_date must be either 'none' or 'daily'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, err := Factory.NewNotifier(json.RawMessage("{"+required+tc.extra+"}"), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
				Template: templates.ForTests(t), Logger: log.NewNopLogger(),
			})
			require.ErrorContains(t, err, tc.wantError)
			require.Nil(t, n)
		})
	}

	t.Run("last duplicate TLS override wins", func(t *testing.T) {
		settings := json.RawMessage(`{` + required + `,"force_implicit_tls":true,"force_implicit_tls":false}`)
		n, err := Factory.NewNotifier(settings, receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
			Template: templates.ForTests(t), Logger: log.NewNopLogger(),
		})
		require.NoError(t, err)
		mailNotifier, ok := n.(*Email)
		require.True(t, ok)
		require.False(t, mailNotifier.useImplicitTLS())
	})
}

func TestEmailAuthErrorsAndFallback(t *testing.T) {
	e := &Email{conf: &Config{}, logger: log.NewNopLogger()}
	auth, err := e.auth("CRAM-MD5")
	require.NoError(t, err)
	require.Nil(t, auth)

	e.conf.AuthUsername = "test"
	_, err = e.auth("")
	require.EqualError(t, err, "unknown auth mechanism: ")
	_, err = e.auth("SYNTHETIC-AUTH-MARKER OTHER")
	require.EqualError(t, err, "unknown auth mechanism: SYNTHETIC-AUTH-MARKER OTHER")
	_, err = e.auth("PLAIN LOGIN")
	require.EqualError(t, err, "missing password for PLAIN auth mechanism\nmissing password for LOGIN auth mechanism")
	_, err = e.auth("CRAM-MD5 SYNTHETIC-AUTH-MARKER PLAIN LOGIN")
	want := []string{
		"missing secret for CRAM-MD5 auth mechanism",
		"unknown auth mechanism",
		"missing password for PLAIN auth mechanism",
		"missing password for LOGIN auth mechanism",
	}
	require.EqualError(t, err, strings.Join(want, "\n"))
	causes, ok := err.(interface{ Unwrap() []error })
	require.True(t, ok)
	unwrapped := causes.Unwrap()
	require.Len(t, unwrapped, len(want))
	for i, msg := range want {
		require.EqualError(t, unwrapped[i], msg)
	}

	e.conf.AuthPassword = "synthetic-password"
	auth, err = e.auth("CRAM-MD5 SYNTHETIC-AUTH-MARKER LOGIN")
	require.NoError(t, err)
	require.IsType(t, &loginAuth{}, auth)
}

func TestEmailNotifyThreadingRequiresGroupKeyBeforeDial(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	settings := fmt.Sprintf(`{"to":"to@example.com","from":"from@example.com","smarthost":%q,"threading":{"enabled":true,"thread_by_date":"none"}}`, listener.Addr())
	n, err := Factory.NewNotifier(json.RawMessage(settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: templates.ForTests(t), Logger: log.NewNopLogger(),
	})
	require.NoError(t, err)

	accepted := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
		accepted <- err
	}()
	retry, notifyErr := n.Notify(t.Context())
	require.NoError(t, listener.Close())
	require.ErrorIs(t, <-accepted, net.ErrClosed, "no SMTP connection should be accepted")
	require.EqualError(t, notifyErr, "group key missing")
	require.False(t, retry)
}

func TestEmailNotifySMTP(t *testing.T) {
	certSource := httptest.NewTLSServer(nil)
	t.Cleanup(certSource.Close)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certSource.Certificate().Raw})
	tlsSettings, err := json.Marshal(map[string]string{"ca": string(ca)})
	require.NoError(t, err)
	for _, tc := range []struct {
		name              string
		settings          string
		mode              string
		response          string
		rejectDataCommand bool
		groupKey          string
		threadRootID      string
	}{
		{name: "minimal direct settings", response: "250 delivered"},
		{name: "rejected final DATA", response: "451 synthetic final marker"},
		{name: "rejected DATA command", response: "451 synthetic command marker", rejectDataCommand: true},
		{name: "implicit TLS", mode: "implicit", response: "250 delivered", settings: `,"force_implicit_tls":true,"require_tls":true,"tls_config":` + string(tlsSettings)},
		{name: "STARTTLS", mode: "starttls", response: "250 delivered", settings: `,"require_tls":true,"tls_config":` + string(tlsSettings)},
		{name: "thread without date", response: "250 delivered", settings: `,"threading":{"enabled":true,"thread_by_date":"none"}`, groupKey: "test-group-key", threadRootID: "<alert-e226460f856f9d19-@alertmanager>"},
		{name: "different group has a different thread", response: "250 delivered", settings: `,"threading":{"enabled":true,"thread_by_date":"none"}`, groupKey: "another-group-key", threadRootID: "<alert-add88dd3efa0eb58-@alertmanager>"},
		{name: "thread by date", response: "250 delivered", settings: `,"threading":{"enabled":true,"thread_by_date":"daily"}`, groupKey: "test-group-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			require.NoError(t, err)
			t.Cleanup(func() { _ = listener.Close() })
			require.NoError(t, listener.SetDeadline(time.Now().Add(5*time.Second)))
			settings := fmt.Sprintf(`{"to":"to@example.com","from":"from@example.com","smarthost":%q%s}`, listener.Addr(), tc.settings)
			n, err := Factory.NewNotifier(json.RawMessage(settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
				Template: templates.ForTests(t), Logger: log.NewNopLogger(),
			})
			require.NoError(t, err)
			require.False(t, n.SendResolved())

			type result struct {
				message string
				err     error
			}
			done := make(chan result, 1)
			go func() {
				message, err := serveSMTP(listener, certSource.TLS, tc.mode, tc.response, tc.rejectDataCommand)
				done <- result{message: message, err: err}
			}()
			ctx := t.Context()
			if tc.groupKey != "" {
				ctx = notify.WithGroupKey(ctx, tc.groupKey)
			}
			before := time.Now().Format("2006-01-02")
			retry, notifyErr := n.Notify(ctx)
			after := time.Now().Format("2006-01-02")
			got := <-done
			require.NoError(t, got.err)
			switch tc.name {
			case "rejected final DATA":
				require.True(t, retry)
				require.EqualError(t, notifyErr, "delivery failure: SMTP 451")
				var smtpErr *textproto.Error
				require.ErrorAs(t, notifyErr, &smtpErr)
				require.Equal(t, 451, smtpErr.Code)
				require.Equal(t, "synthetic final marker", smtpErr.Msg)
				return
			case "rejected DATA command":
				require.True(t, retry)
				require.EqualError(t, notifyErr, `send DATA command: 451 "synthetic command marker"`)
				return
			}
			require.NoError(t, notifyErr)
			require.False(t, retry)
			msg, err := mail.ReadMessage(strings.NewReader(got.message))
			require.NoError(t, err)
			require.Equal(t, "to@example.com", msg.Header.Get("To"))
			require.NotEmpty(t, msg.Header.Get("Message-Id"))
			refs := msg.Header.Get("References")
			require.Equal(t, refs, msg.Header.Get("In-Reply-To"))
			switch {
			case tc.threadRootID != "":
				require.Equal(t, tc.threadRootID, refs)
			case tc.name == "thread by date":
				require.Regexp(t, `^<alert-e226460f856f9d19-(`+before+`|`+after+`)@alertmanager>$`, refs)
			default:
				require.Empty(t, refs)
			}
		})
	}
}

func TestDeliveryErrorWithoutSMTPCode(t *testing.T) {
	cause := errors.New("synthetic transport marker")
	err := &deliveryError{cause: cause}
	require.EqualError(t, err, "delivery failure")
	require.ErrorIs(t, err, cause)
}

// serveSMTP requires QUIT right after the DATA rejection or delivery response.
// A second write of the DATA terminator fails this check.
func serveSMTP(listener net.Listener, tlsConfig *tls.Config, mode, response string, rejectDataCommand bool) (string, error) {
	conn, err := listener.Accept()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return "", err
	}
	if mode == "implicit" {
		conn = tls.Server(conn, tlsConfig)
	}
	c := textproto.NewConn(conn)
	expect := func(prefix string) error {
		line, err := c.ReadLine()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, prefix) {
			return fmt.Errorf("expected %q, got %q", prefix, line)
		}
		return nil
	}
	exchange := func(line, command string) error {
		if err := c.PrintfLine("%s", line); err != nil {
			return err
		}
		return expect(command)
	}
	if err := exchange("220 localhost SMTP", "EHLO "); err != nil {
		return "", err
	}
	if mode == "starttls" {
		if err := exchange("250-localhost\r\n250 STARTTLS", "STARTTLS"); err != nil {
			return "", err
		}
		if err := c.PrintfLine("220 start TLS"); err != nil {
			return "", err
		}
		c = textproto.NewConn(tls.Server(conn, tlsConfig))
		if err := expect("EHLO "); err != nil {
			return "", err
		}
	}
	for _, step := range [][2]string{
		{"250 localhost", "MAIL FROM:<from@example.com>"},
		{"250 sender accepted", "RCPT TO:<to@example.com>"},
		{"250 recipient accepted", "DATA"},
	} {
		if err := exchange(step[0], step[1]); err != nil {
			return "", err
		}
	}
	if rejectDataCommand {
		if err := exchange(response, "QUIT"); err != nil {
			return "", err
		}
		return "", c.PrintfLine("221 bye")
	}
	if err := c.PrintfLine("354 end with dot"); err != nil {
		return "", err
	}
	message, err := c.ReadDotBytes()
	if err != nil {
		return "", err
	}
	if err := exchange(response, "QUIT"); err != nil {
		return "", err
	}
	return string(message), c.PrintfLine("221 bye")
}
