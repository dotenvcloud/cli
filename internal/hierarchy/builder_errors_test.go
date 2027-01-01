package hierarchy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"
)

const (
	fieldSlug        = "slug"
	fieldTargetCount = "target_count"
)

func resourceList(typ string, attrs ...map[string]any) map[string]any {
	items := make([]any, 0, len(attrs))
	for _, a := range attrs {
		items = append(items, map[string]any{"type": typ, "attributes": a})
	}
	return map[string]any{"data": items}
}

func TestBuildKeepsNodesWhoseChildrenFailToLoad(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/o/projects":
			_ = json.NewEncoder(w).Encode(resourceList("projects",
				map[string]any{fieldSlug: "bad", fieldTargetCount: 1},
				map[string]any{fieldSlug: "ok", fieldTargetCount: 1}))
		case "/api/v1/o/ok/targets":
			_ = json.NewEncoder(w).Encode(resourceList("targets", map[string]any{fieldSlug: "t", "environment_count": 1}))
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"insufficient_permissions","message":"no"}`))
		}
	}))
	t.Cleanup(srv.Close)
	client := dotenv.NewClient(dotenv.WithBaseURL(srv.URL), dotenv.WithAPIKey("k"), dotenv.WithOrganization("o"))

	root, err := NewBuilder(client).Build(context.Background(), "o")
	require.NoError(t, err)
	require.Len(t, root.Children, 2)

	bad, ok := root.Children[0], root.Children[1]
	require.Equal(t, "bad", bad.Slug)
	require.Error(t, bad.ChildrenErr)
	require.Empty(t, bad.Children)

	require.NoError(t, ok.ChildrenErr)
	require.Len(t, ok.Children, 1)
	require.Error(t, ok.Children[0].ChildrenErr)
}
