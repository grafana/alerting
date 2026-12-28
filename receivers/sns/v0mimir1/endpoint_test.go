package v0mimir1

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/sns"
	"github.com/stretchr/testify/require"
)

// TestCreateSNSClient_APIUrlNotUsedForCredentials checks that the configured
// API URL is used for SNS requests only, and that credential providers do not
// send their requests to it.
func TestCreateSNSClient_APIUrlNotUsedForCredentials(t *testing.T) {
	var (
		mtx     sync.Mutex
		actions []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mtx.Lock()
		actions = append(actions, r.PostForm.Get("Action"))
		mtx.Unlock()
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)

	serverURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	otherHosts := blockOtherHosts(t, serverURL.Host)
	setWebIdentityEnv(t)

	n := &Notifier{
		conf: &Config{
			APIUrl:   server.URL,
			Sigv4:    SigV4Config{Region: "us-east-1"},
			TopicARN: "arn:aws:sns:us-east-1:123456789012:test",
		},
		client: http.DefaultClient,
	}
	client, err := n.createSNSClient(func(s string) string { return s })
	require.NoError(t, err)
	require.Equal(t, server.URL, client.Endpoint)

	_, err = client.Publish(&sns.PublishInput{
		TopicArn: aws.String(n.conf.TopicARN),
		Message:  aws.String("test"),
	})
	require.Error(t, err)

	mtx.Lock()
	defer mtx.Unlock()
	for _, action := range actions {
		require.NotContains(t, []string{"AssumeRoleWithWebIdentity", "AssumeRole", "GetCallerIdentity"}, action,
			"credential request was sent to the SNS API URL")
	}
	require.NotEmpty(t, otherHosts(), "expected the credential provider to call STS")
}

// blockOtherHosts makes the default HTTP transport refuse requests to any host
// other than allowedHost, so the test never reaches the network. It returns a
// function listing the refused hosts.
func blockOtherHosts(t *testing.T, allowedHost string) func() []string {
	t.Helper()
	var (
		mtx   sync.Mutex
		hosts []string
	)
	orig := http.DefaultTransport
	http.DefaultTransport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == allowedHost {
			return orig.RoundTrip(r)
		}
		mtx.Lock()
		hosts = append(hosts, r.URL.Host)
		mtx.Unlock()
		return nil, errors.New("request blocked by test")
	})
	t.Cleanup(func() { http.DefaultTransport = orig })
	return func() []string {
		mtx.Lock()
		defer mtx.Unlock()
		return append([]string(nil), hosts...)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// setWebIdentityEnv configures the default credential chain to use web identity
// credentials only.
func setWebIdentityEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	require.NoError(t, os.WriteFile(tokenFile, []byte("test-token"), 0o600))

	for _, k := range os.Environ() {
		name, _, _ := strings.Cut(k, "=")
		if strings.HasPrefix(name, "AWS_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_WEB_IDENTITY_TOKEN_FILE", tokenFile)
	t.Setenv("AWS_ROLE_ARN", "arn:aws:iam::123456789012:role/test")
	t.Setenv("AWS_ROLE_SESSION_NAME", "test")
}
