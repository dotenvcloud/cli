package client_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	dotenv "github.com/dotenvcloud/sdk-go"
	"github.com/stretchr/testify/assert"

	"github.com/dotenvcloud/cli/internal/build"
	"github.com/dotenvcloud/cli/internal/client"
)

func TestClientsIdentifyTheCLIAndItsVersion(t *testing.T) {
	prev := build.GetInfo()
	build.SetInfo(build.Info{Version: "1.2.3"})
	t.Cleanup(func() { build.SetInfo(prev) })

	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	c := client.NewFactory(srv.URL).NewClient(client.Options{APIKey: "test-api-key"})
	_, _ = c.Telemetry.Send(context.Background(), dotenv.TelemetryRequest{}) //nolint:bodyclose // the SDK closes it

	assert.Equal(t, "dotenv-cli/1.2.3", got)
}
