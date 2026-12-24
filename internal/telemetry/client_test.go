package telemetry

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	dotenv "github.com/dotenvcloud/sdk-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recorder struct {
	mu     sync.Mutex
	events []dotenv.TelemetryRequest
	paths  []string
}

func (r *recorder) received() []dotenv.TelemetryRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]dotenv.TelemetryRequest(nil), r.events...)
}

func newTestClient(t *testing.T) (*Client, *recorder) {
	t.Helper()
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var ev dotenv.TelemetryRequest
		_ = json.NewDecoder(req.Body).Decode(&ev)
		rec.mu.Lock()
		rec.events = append(rec.events, ev)
		rec.paths = append(rec.paths, req.Method+" "+req.URL.Path)
		rec.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	sdk := dotenv.NewClient(dotenv.WithBaseURL(srv.URL), dotenv.WithAPIKey("test-key"))
	return NewClient(sdk, "anon-1"), rec
}

func outsideCI(t *testing.T) {
	t.Helper()
	ciVars := []string{"CI", "CONTINUOUS_INTEGRATION", "GITHUB_ACTIONS", "GITLAB_CI", "CIRCLECI", "TRAVIS", "JENKINS_URL", "BUILDKITE"}
	for _, v := range ciVars {
		t.Setenv(v, "")
	}
	t.Setenv("DOTENV_CLI_TELEMETRY_CI", "")
}

func TestDisabledClientSendsNothing(t *testing.T) {
	outsideCI(t)
	client, rec := newTestClient(t)

	client.TrackCommand("dotenv pull", time.Second, true)
	require.NoError(t, client.Close())

	assert.Empty(t, rec.received())
}

func TestEnabledClientSendsTheCommandOnClose(t *testing.T) {
	outsideCI(t)
	client, rec := newTestClient(t)
	client.SetEnabled(true)

	client.TrackCommand("dotenv pull", 1500*time.Millisecond, true)
	require.NoError(t, client.Close())

	events := rec.received()
	require.Len(t, events, 1)
	assert.Equal(t, "dotenv pull", events[0].Command)
	assert.Equal(t, int64(1500), events[0].Duration)
	assert.True(t, events[0].Success)
	assert.Equal(t, "anon-1", events[0].AnonymousID)
	assert.Equal(t, []string{"POST /api/v1/cli/telemetry"}, rec.paths)
}

func TestCIRunsSendNothingUnlessOptedIn(t *testing.T) {
	outsideCI(t)
	t.Setenv("GITHUB_ACTIONS", "true")
	client, rec := newTestClient(t)
	client.SetEnabled(true)

	client.TrackCommand("dotenv pull", time.Second, true)
	require.NoError(t, client.Close())

	assert.Empty(t, rec.received())
}

func TestCIRunsSendWhenOptedIn(t *testing.T) {
	outsideCI(t)
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("DOTENV_CLI_TELEMETRY_CI", "1")
	client, rec := newTestClient(t)
	client.SetEnabled(true)

	client.TrackCommand("dotenv pull", time.Second, true)
	require.NoError(t, client.Close())

	assert.Len(t, rec.received(), 1)
}

func TestTrackErrorSendsOnlyTheErrorType(t *testing.T) {
	outsideCI(t)
	client, rec := newTestClient(t)
	client.SetEnabled(true)

	client.TrackError("dotenv pull", errors.New("token sk_live_123 rejected"))
	require.NoError(t, client.Close())

	events := rec.received()
	require.Len(t, events, 1)
	assert.Equal(t, "*errors.errorString", events[0].ErrorType)
	raw, err := json.Marshal(events[0])
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "sk_live_123")
}
