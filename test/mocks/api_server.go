package mocks

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	dotenv "github.com/dotenvcloud/sdk-go"
)

const (
	apiPrefix         = "/api/v1/"
	segmentOrgs       = "organizations"
	segmentProjects   = "projects"
	segmentSecrets    = "secrets"
	segmentStore      = "store"
	segmentKey        = "encryption-key"
	levelProject      = "project"
	levelTarget       = "target"
	levelEnvironment  = "environment"
	formatEnv         = "env"
	fieldType         = "type"
	fieldID           = "id"
	fieldAttributes   = "attributes"
	fieldKey          = "key"
	fieldMessage      = "message"
	fieldULID         = "ulid"
	fieldName         = "name"
	fieldSlug         = "slug"
	invalidKeyMessage = "Invalid API key"
	contentTypeJSON   = "application/json"
	headerContentType = "Content-Type"
	headerAuthorize   = "Authorization"
	bearerPrefix      = "Bearer "
	defaultOrgID      = "org-1"
	defaultProjectID  = "proj-1"
)

// Default fixture values served by a new MockAPIServer.
const (
	DefaultOrgULID       = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	DefaultOrgName       = "Test Organization"
	DefaultOrgSlug       = "test-org"
	DefaultProjectSlug   = "test-project"
	DefaultProjectName   = "Test Project"
	DefaultEncryptionKey = "YTY0NzgyYjU4ZjU3MjM4YWQ3MjM0ZjgzYjM0ZmEzNGQ="
)

// MockAPIServer simulates the DotEnv API endpoints the CLI calls.
type MockAPIServer struct {
	*httptest.Server
	mu             sync.Mutex
	apiKey         string
	failStatus     int
	failBody       map[string]string
	organizations  []dotenv.Organization
	projects       map[string][]dotenv.Project
	levels         map[string]dotenv.SecretLevel
	encryptionKeys map[string]string
	calls          []APICall
}

// APICall records an API call
type APICall struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    []byte
}

// NewMockAPIServer creates a mock server. Projects are keyed by the
// organization identifier the client puts in the request path.
func NewMockAPIServer() *MockAPIServer {
	m := &MockAPIServer{
		organizations: []dotenv.Organization{{
			ID: defaultOrgID, ULID: DefaultOrgULID, Name: DefaultOrgName, Slug: DefaultOrgSlug,
			Status: "active", PlanName: "pro",
		}},
		projects: map[string][]dotenv.Project{
			DefaultOrgULID: {{
				ID: defaultProjectID, ULID: DefaultOrgULID, OrganizationID: defaultOrgID,
				Name: DefaultProjectName, Slug: DefaultProjectSlug, HasSecrets: true, SecretCount: 3,
			}},
		},
		levels:         map[string]dotenv.SecretLevel{},
		encryptionKeys: map[string]string{DefaultProjectSlug: DefaultEncryptionKey},
	}
	m.levels[DefaultProjectSlug] = plaintextLevel(map[string]string{
		"DATABASE_URL": "postgres://localhost/test",
		"API_KEY":      "test-api-key",
		"DEBUG":        "true",
	})

	m.Server = httptest.NewServer(http.HandlerFunc(m.handler))
	return m
}

func plaintextLevel(secrets map[string]string) dotenv.SecretLevel {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(secrets)) {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(secrets[k])
		b.WriteByte('\n')
	}
	return dotenv.SecretLevel{Content: b.String(), Source: levelProject}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (m *MockAPIServer) handler(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.recordCall(r)

	auth := r.Header.Get(headerAuthorize)
	if !strings.HasPrefix(auth, bearerPrefix) || (m.apiKey != "" && auth != bearerPrefix+m.apiKey) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{fieldMessage: invalidKeyMessage})
		return
	}
	if m.failStatus != 0 {
		writeJSON(w, m.failStatus, m.failBody)
		return
	}

	m.route(w, r)
}

func (m *MockAPIServer) recordCall(r *http.Request) {
	call := APICall{
		Method:  r.Method,
		Path:    r.URL.Path,
		Headers: make(map[string]string),
	}
	for k, v := range r.Header {
		call.Headers[k] = strings.Join(v, ", ")
	}
	if r.Body != nil {
		body, _ := io.ReadAll(r.Body)
		call.Body = body
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	m.calls = append(m.calls, call)
}

func (m *MockAPIServer) route(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, apiPrefix), "/")
	if parts[0] == segmentOrgs && len(parts) == 1 && r.Method == http.MethodGet {
		m.handleListOrganizations(w)
		return
	}
	if r.Method == http.MethodPost && slices.Equal(parts[1:], []string{segmentSecrets, segmentStore}) {
		m.handleStoreSecrets(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	m.routeGet(w, r, parts[0], parts[1:])
}

func (m *MockAPIServer) routeGet(w http.ResponseWriter, r *http.Request, org string, rest []string) {
	last := rest[len(rest)-1]
	switch {
	case slices.Equal(rest, []string{segmentProjects}):
		m.handleListProjects(w, r, org)
	case len(rest) == 1:
		m.handleGetProject(w, r, org, rest[0])
	case len(rest) == 2 && last == segmentKey:
		m.handleGetEncryptionKey(w, r, rest[0])
	case len(rest) <= 4 && last == segmentSecrets:
		m.handleGetSecrets(w, rest[:len(rest)-1])
	default:
		http.NotFound(w, r)
	}
}

func (m *MockAPIServer) handleListOrganizations(w http.ResponseWriter) {
	data := make([]any, 0, len(m.organizations))
	for i := range m.organizations {
		org := &m.organizations[i]
		data = append(data, map[string]any{
			fieldType: segmentOrgs,
			fieldID:   org.ID,
			fieldAttributes: map[string]any{
				fieldULID:   org.ULID,
				fieldName:   org.Name,
				fieldSlug:   org.Slug,
				"status":    org.Status,
				"plan_name": org.PlanName,
			},
		})
	}
	writeJSON(w, http.StatusOK, dotenv.JSONAPIResponse{Data: data})
}

func projectResource(p *dotenv.Project) map[string]any {
	return map[string]any{
		fieldType: segmentProjects,
		fieldID:   p.ID,
		fieldAttributes: map[string]any{
			fieldULID:         p.ULID,
			"organization_id": p.OrganizationID,
			fieldName:         p.Name,
			fieldSlug:         p.Slug,
			"description":     p.Description,
			"has_secrets":     p.HasSecrets,
			"secret_count":    p.SecretCount,
		},
	}
}

func (m *MockAPIServer) handleListProjects(w http.ResponseWriter, r *http.Request, org string) {
	projects, ok := m.projects[org]
	if !ok {
		http.NotFound(w, r)
		return
	}
	data := make([]any, 0, len(projects))
	for i := range projects {
		data = append(data, projectResource(&projects[i]))
	}
	writeJSON(w, http.StatusOK, dotenv.JSONAPIResponse{Data: data})
}

func (m *MockAPIServer) handleGetProject(w http.ResponseWriter, r *http.Request, org, slug string) {
	for i := range m.projects[org] {
		if p := &m.projects[org][i]; p.Slug == slug {
			writeJSON(w, http.StatusOK, dotenv.JSONAPIResponse{Data: projectResource(p)})
			return
		}
	}
	http.NotFound(w, r)
}

func (m *MockAPIServer) handleGetSecrets(w http.ResponseWriter, path []string) {
	var resp dotenv.SecretsHierarchyResponse
	resp.Data.Type = segmentSecrets
	resp.Data.Attributes.Format = formatEnv
	resp.Data.Attributes.Levels = map[string]dotenv.SecretLevel{}
	for i, name := range []string{levelProject, levelTarget, levelEnvironment}[:len(path)] {
		if level, ok := m.levels[strings.Join(path[:i+1], "/")]; ok {
			resp.Data.Attributes.Levels[name] = level
			resp.Data.Attributes.Encrypted = resp.Data.Attributes.Encrypted || level.Encrypted
		}
	}
	resp.Meta.Hierarchy.Project = path[0]
	if len(path) > 1 {
		resp.Meta.Hierarchy.Target = &path[1]
	}
	if len(path) > 2 {
		resp.Meta.Hierarchy.Environment = &path[2]
	}
	writeJSON(w, http.StatusOK, resp)
}

func (m *MockAPIServer) handleStoreSecrets(w http.ResponseWriter, r *http.Request) {
	var req dotenv.StoreSecretsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{fieldMessage: err.Error()})
		return
	}
	segments := []string{req.Project}
	for _, seg := range []string{req.Target, req.Environment} {
		if seg != "" {
			segments = append(segments, seg)
		}
	}
	path := strings.Join(segments, "/")
	m.levels[path] = dotenv.SecretLevel{Encrypted: true, Content: req.Content, Source: path}
	writeJSON(w, http.StatusOK, map[string]string{fieldMessage: "Secrets stored"})
}

func (m *MockAPIServer) handleGetEncryptionKey(w http.ResponseWriter, r *http.Request, project string) {
	key, ok := m.encryptionKeys[project]
	if !ok {
		http.NotFound(w, r)
		return
	}

	content, _ := json.Marshal(map[string]any{
		fieldKey: map[string]any{
			"managed": "server",
			fieldKey:  key,
			"version": 1,
		},
	})
	writeJSON(w, http.StatusOK, dotenv.JSONAPIResponse{
		Data: map[string]any{
			fieldType: "encryption_keys",
			fieldID:   "key-123",
			fieldAttributes: map[string]any{
				"content": string(content),
				"format":  "json",
			},
		},
	})
}

// RequireAPIKey makes the server reject any bearer token other than key with 401.
func (m *MockAPIServer) RequireAPIKey(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.apiKey = key
}

// ForbidRequests makes the server answer every authenticated request with 403,
// as it does for a key without the route's permission.
func (m *MockAPIServer) ForbidRequests() {
	m.FailRequests(http.StatusForbidden, map[string]string{
		"error": "insufficient_permissions", fieldMessage: "Insufficient permissions", "required_permission": "project:read",
	})
}

// FailRequests makes the server answer every authenticated request with status and body.
func (m *MockAPIServer) FailRequests(status int, body map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failStatus = status
	m.failBody = body
}

// SetOrganizations replaces the organizations served by the list endpoint.
func (m *MockAPIServer) SetOrganizations(orgs []dotenv.Organization) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.organizations = orgs
}

// SetProjects sets the projects listed for an organization identifier.
func (m *MockAPIServer) SetProjects(org string, projects []dotenv.Project) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.projects[org] = projects
}

// SetSecrets sets plaintext project-level secrets for a project.
func (m *MockAPIServer) SetSecrets(projectSlug string, secrets map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.levels[projectSlug] = plaintextLevel(secrets)
}

// GetCalls returns a copy of the recorded calls.
func (m *MockAPIServer) GetCalls() []APICall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]APICall{}, m.calls...)
}

// Reset clears the recorded calls.
func (m *MockAPIServer) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = []APICall{}
}
