package paths

import (
	"testing"
)

const (
	caseNilPath           = "nil path"
	caseProjectOnly       = "project only"
	caseProjectAndTarget  = "project and target"
	caseFullPath          = "full path"
	caseEmptyPath         = "empty path"
	testProject           = "myproject"
	testProjectTargetPath = "myproject/production"
	testFullPath          = "myproject/production/web"
	testTarget            = "production"
	testEnvironment       = "web"
	testApp               = "app"
	testProd              = "prod"
	testStaging           = "staging"
	targetLiteral         = "target"
)

func TestParseResourcePath(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		want    *ResourcePath
		wantErr bool
	}{
		{
			name: caseProjectOnly,
			path: testProject,
			want: &ResourcePath{Project: testProject},
		},
		{
			name: caseProjectAndTarget,
			path: testProjectTargetPath,
			want: &ResourcePath{Project: testProject, Target: testTarget},
		},
		{
			name: caseFullPath,
			path: testFullPath,
			want: &ResourcePath{Project: testProject, Target: testTarget, Environment: testEnvironment},
		},
		{
			name: "with leading slash",
			path: "/myproject/production",
			want: &ResourcePath{Project: testProject, Target: testTarget},
		},
		{
			name: "with trailing slash",
			path: "myproject/production/",
			want: &ResourcePath{Project: testProject, Target: testTarget},
		},
		{
			name: "with spaces",
			path: " myproject/production ",
			want: &ResourcePath{Project: testProject, Target: testTarget},
		},
		{
			name:    caseEmptyPath,
			path:    "",
			wantErr: true,
		},
		{
			name:    "only slashes",
			path:    "///",
			wantErr: true,
		},
		{
			name:    "too many parts",
			path:    "a/b/c/d",
			wantErr: true,
		},
		{
			name: "leading slash path",
			path: "/target/env",
			want: &ResourcePath{Project: targetLiteral, Target: "env"},
		},
		{
			name:    "empty target",
			path:    "project//env",
			wantErr: true,
		},
		{
			name: "empty environment",
			path: "project/target/",
			want: &ResourcePath{Project: "project", Target: targetLiteral},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseResourcePath(tt.path)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseResourcePath() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !got.Equals(tt.want) {
				t.Errorf("ParseResourcePath() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFormatResourcePath(t *testing.T) {
	tests := []struct {
		name        string
		project     string
		target      string
		environment string
		want        string
	}{
		{
			name:    caseProjectOnly,
			project: testProject,
			want:    testProject,
		},
		{
			name:    caseProjectAndTarget,
			project: testProject,
			target:  testTarget,
			want:    testProjectTargetPath,
		},
		{
			name:        caseFullPath,
			project:     testProject,
			target:      testTarget,
			environment: testEnvironment,
			want:        testFullPath,
		},
		{
			name:        "empty components ignored",
			project:     testProject,
			target:      "",
			environment: testEnvironment,
			want:        "myproject/web",
		},
		{
			name: "all empty",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FormatResourcePath(tt.project, tt.target, tt.environment); got != tt.want {
				t.Errorf("FormatResourcePath() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResourcePath_Level(t *testing.T) {
	tests := []struct {
		name string
		rp   *ResourcePath
		want int
	}{
		{
			name: caseNilPath,
			rp:   nil,
			want: 0,
		},
		{
			name: caseEmptyPath,
			rp:   &ResourcePath{},
			want: 0,
		},
		{
			name: caseProjectOnly,
			rp:   &ResourcePath{Project: "p"},
			want: 1,
		},
		{
			name: caseProjectAndTarget,
			rp:   &ResourcePath{Project: "p", Target: "t"},
			want: 2,
		},
		{
			name: caseFullPath,
			rp:   &ResourcePath{Project: "p", Target: "t", Environment: "e"},
			want: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rp.Level(); got != tt.want {
				t.Errorf("ResourcePath.Level() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResourcePath_Parent(t *testing.T) {
	tests := []struct {
		name string
		rp   *ResourcePath
		want *ResourcePath
	}{
		{
			name: caseNilPath,
			rp:   nil,
			want: nil,
		},
		{
			name: caseProjectOnly,
			rp:   &ResourcePath{Project: "p"},
			want: nil,
		},
		{
			name: caseProjectAndTarget,
			rp:   &ResourcePath{Project: "p", Target: "t"},
			want: &ResourcePath{Project: "p"},
		},
		{
			name: caseFullPath,
			rp:   &ResourcePath{Project: "p", Target: "t", Environment: "e"},
			want: &ResourcePath{Project: "p", Target: "t"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.rp.Parent()
			if (got == nil) != (tt.want == nil) {
				t.Errorf("ResourcePath.Parent() = %v, want %v", got, tt.want)
				return
			}
			if got != nil && !got.Equals(tt.want) {
				t.Errorf("ResourcePath.Parent() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResourcePath_Contains(t *testing.T) {
	tests := []struct {
		name  string
		rp    *ResourcePath
		other *ResourcePath
		want  bool
	}{
		{
			name:  "nil paths",
			rp:    nil,
			other: nil,
			want:  false,
		},
		{
			name:  "full contains project",
			rp:    &ResourcePath{Project: "p", Target: "t", Environment: "e"},
			other: &ResourcePath{Project: "p"},
			want:  true,
		},
		{
			name:  "full contains project/target",
			rp:    &ResourcePath{Project: "p", Target: "t", Environment: "e"},
			other: &ResourcePath{Project: "p", Target: "t"},
			want:  true,
		},
		{
			name:  "full contains self",
			rp:    &ResourcePath{Project: "p", Target: "t", Environment: "e"},
			other: &ResourcePath{Project: "p", Target: "t", Environment: "e"},
			want:  true,
		},
		{
			name:  "project doesn't contain target",
			rp:    &ResourcePath{Project: "p"},
			other: &ResourcePath{Project: "p", Target: "t"},
			want:  false,
		},
		{
			name:  "different projects",
			rp:    &ResourcePath{Project: "p1", Target: "t", Environment: "e"},
			other: &ResourcePath{Project: "p2"},
			want:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rp.Contains(tt.other); got != tt.want {
				t.Errorf("ResourcePath.Contains() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResourcePath_MatchesPattern(t *testing.T) {
	tests := []struct {
		name    string
		rp      *ResourcePath
		pattern string
		want    bool
	}{
		{
			name:    caseNilPath,
			rp:      nil,
			pattern: "test",
			want:    false,
		},
		{
			name:    "empty pattern",
			rp:      &ResourcePath{Project: testProject},
			pattern: "",
			want:    false,
		},
		{
			name:    "exact match project",
			rp:      &ResourcePath{Project: testProject},
			pattern: testProject,
			want:    true,
		},
		{
			name:    "substring match",
			rp:      &ResourcePath{Project: testProject},
			pattern: "proj",
			want:    true,
		},
		{
			name:    "case insensitive",
			rp:      &ResourcePath{Project: "MyProject"},
			pattern: "myproj",
			want:    true,
		},
		{
			name:    "match in target",
			rp:      &ResourcePath{Project: testApp, Target: testTarget},
			pattern: testProd,
			want:    true,
		},
		{
			name:    "match in environment",
			rp:      &ResourcePath{Project: testApp, Target: testStaging, Environment: testEnvironment},
			pattern: testEnvironment,
			want:    true,
		},
		{
			name:    "match in full path",
			rp:      &ResourcePath{Project: testApp, Target: testProd, Environment: "api"},
			pattern: "prod/api",
			want:    true,
		},
		{
			name:    "no match",
			rp:      &ResourcePath{Project: testApp, Target: testStaging, Environment: testEnvironment},
			pattern: testTarget,
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rp.MatchesPattern(tt.pattern); got != tt.want {
				t.Errorf("ResourcePath.MatchesPattern() = %v, want %v", got, tt.want)
			}
		})
	}
}
